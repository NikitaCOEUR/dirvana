package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/NikitaCOEUR/dirvana/internal/completion"
	"github.com/NikitaCOEUR/dirvana/internal/core"
	"github.com/NikitaCOEUR/dirvana/internal/logger"
	"github.com/NikitaCOEUR/dirvana/internal/shell"
	"github.com/NikitaCOEUR/dirvana/internal/trace"
)

// CompletionParams contains parameters for the Completion command
type CompletionParams struct {
	CachePath string
	AuthPath  string
	LogLevel  string
	Words     []string // Words in the command line (COMP_WORDS)
	CWord     int      // Index of word being completed (COMP_CWORD)
	// Directive has a last line tell the shell what to do with the
	// suggestions. Functions loaded before an update do not ask for it.
	Directive bool
}

// directive is the last line of the suggestions for a shell, in the way of
// Cobra: a colon and the sum of 2, for no space after a suggestion, and 4, for
// no file names when there is none
func directive(noSpace, noFiles bool) string {
	sum := 0
	if noSpace {
		sum += completion.ShellCompDirectiveNoSpace
	}
	if noFiles {
		sum += completion.ShellCompDirectiveNoFileComp
	}
	return fmt.Sprintf(":%d", sum)
}

// resolveCompletionCommand looks up the actual command for an alias and its completion override
func resolveCompletionCommand(aliasName, currentDir, cachePath, authPath string, log *logger.Logger) (command, completionCmd string, err error) {
	ctx := context.Background()

	// Get the merged context from the full hierarchy (cached)
	var dctx *core.Context
	trace.WithRegion(ctx, "core.Load", func() {
		engine := core.NewEngine(cachePath, authPath)
		// Nothing can be told in the middle of a TAB
		engine.LeaveChanged = true
		dctx, err = engine.Load(currentDir)
	})
	if err != nil {
		return "", "", err
	}

	if dctx.Empty() {
		return "", "", fmt.Errorf("no dirvana context")
	}

	// Look up the actual command for this alias
	command, found := dctx.CommandMap()[aliasName]
	if !found {
		return "", "", fmt.Errorf("not a dirvana-managed alias")
	}

	// The completion override, or the command itself when there is none.
	// Functions are never in the map, nor are aliases with completion: false.
	completionCmd, found = dctx.CompletionMap()[aliasName]
	if !found && !strings.HasPrefix(command, core.FunctionPrefix) {
		return "", "", fmt.Errorf("completion disabled")
	}

	log.Debug().
		Str("alias", aliasName).
		Str("command", command).
		Str("completion_cmd", completionCmd).
		Msg("Resolving completion command")

	return command, completionCmd, nil
}

// prepareCompletionArgs prepares the arguments for completion based on shell state
func prepareCompletionArgs(params CompletionParams, log *logger.Logger) []string {
	args := params.Words[1:] // Remove the alias name (first word)

	// Cobra/kubectl and other tools expect at least one argument for completion
	if len(args) == 0 {
		args = append(args, "")
		log.Debug().Msg("Added empty arg for initial completion")
		return args
	}

	// If COMP_CWORD points beyond existing words, we're completing a new empty word
	if params.CWord >= len(params.Words) && args[len(args)-1] != "" {
		args = append(args, "")
		log.Debug().Int("cword", params.CWord).Int("words_len", len(params.Words)).Msg("Added empty word for completion beyond last word")
	}

	return args
}

// readTyped gives the words the text they stand for, and returns the one being
// completed as it is typed
func readTyped(params CompletionParams) (CompletionParams, shell.Typed) {
	target := detectTargetShell()
	params.Words = slices.Clone(params.Words)
	var current shell.Typed
	for i, word := range params.Words {
		typed := shell.ParseTyped(target, word)
		// Fish has read the words before the current one already
		if target != shell.Fish || i == params.CWord {
			params.Words[i] = typed.Text
		}
		if i == params.CWord {
			current = typed
		}
	}
	return params, current
}

// getCurrentWord returns the word currently being completed
func getCurrentWord(params CompletionParams) string {
	if params.CWord > 0 && params.CWord < len(params.Words) {
		return params.Words[params.CWord]
	}
	return ""
}

// Completion generates shell completions for dirvana-managed aliases
// This is called by the shell completion function with the current command line state
func Completion(params CompletionParams) error {
	ctx := context.Background()
	defer trace.Region(ctx, "cli.Completion")()

	log := logger.New(params.LogLevel, os.Stderr)

	// Validate input
	if len(params.Words) == 0 {
		return nil
	}

	// First word is the alias being executed
	aliasName := params.Words[0]

	log.Debug().
		Str("alias", aliasName).
		Int("words_count", len(params.Words)).
		Int("cword", params.CWord).
		Str("words", fmt.Sprintf("%q", params.Words)).
		Msg("Received completion request")

	// Get current directory
	currentDir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get current directory: %w", err)
	}

	// Resolve the command and completion command for this alias
	command, completionCmd, err := resolveCompletionCommand(aliasName, currentDir, params.CachePath, params.AuthPath, log)
	if err != nil {
		// Failed to resolve or not a dirvana alias
		return nil
	}

	// For functions, we don't have smart completions
	if strings.HasPrefix(command, core.FunctionPrefix) {
		return nil
	}

	// Find the command the arguments go to
	env, cmdParts := shell.ParseCommand(completionCmd)
	if len(cmdParts) == 0 {
		return nil
	}
	// The tool answers for what it will run on: another KUBECONFIG has other
	// pods. Those that can run code only do when the alias itself runs.
	for _, assignment := range env {
		name, value, _ := strings.Cut(assignment, "=")
		if !slices.Contains(shell.RunsCode, name) {
			_ = os.Setenv(name, value)
		}
	}

	baseCmd := cmdParts[0]

	// Create completion engine and verify command exists
	cacheDir := filepath.Dir(params.CachePath)
	engine := completion.NewEngine(cacheDir)

	if !engine.HasCachedDetection(baseCmd) {
		var lookPathErr error
		trace.WithRegion(ctx, "exec.LookPath", func() {
			_, lookPathErr = exec.LookPath(baseCmd)
		})
		if lookPathErr != nil {
			log.Debug().Str("cmd", baseCmd).Msg("Command not found, no completion")
			return nil
		}
	} else {
		log.Debug().Str("cmd", baseCmd).Msg("Skipping LookPath (detection cache hit)")
	}

	params, typed := readTyped(params)

	// Prepare completion arguments. The alias stands for its whole command,
	// so the words it carries come first: "dc" for "docker compose" completes
	// compose's subcommands, not docker's.
	args := slices.Concat(cmdParts[1:], prepareCompletionArgs(params, log))
	currentWord := getCurrentWord(params)

	log.Debug().
		Str("base_cmd", baseCmd).
		Str("current_word", currentWord).
		Int("args_count", len(args)).
		Msg("Starting completion")

	// Get suggestions from the completion engine
	var result *completion.Result
	trace.WithRegion(ctx, "engine.Complete", func() {
		result, err = engine.Complete(baseCmd, args)
	})
	if err != nil {
		log.Debug().Err(err).Msg("Completion failed")
		return nil
	}

	log.Debug().
		Int("suggestions_count", len(result.Suggestions)).
		Str("source", result.Source).
		Msg("Got completions")

	// Filter suggestions, keeping the order the completer gave them
	filtered := engine.Filter(result.Suggestions, currentWord)

	log.Debug().
		Int("filtered_count", len(filtered)).
		Str("prefix", currentWord).
		Msg("Filtered completions")

	// Output suggestions
	noSpace := len(filtered) > 0
	for _, suggestion := range filtered {
		suggestion.Value = typed.Reply(detectTargetShell(), suggestion.Value)
		if suggestion.Description != "" {
			fmt.Printf("%s\t%s\n", suggestion.Value, suggestion.Description)
		} else {
			fmt.Println(suggestion.Value)
		}
		noSpace = noSpace && suggestion.NoSpace
	}
	if params.Directive {
		fmt.Println(directive(noSpace, result.NoFiles))
	}

	return nil
}
