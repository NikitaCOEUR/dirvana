package cli

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/NikitaCOEUR/dirvana/internal/condition"
	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/NikitaCOEUR/dirvana/internal/core"
	"github.com/NikitaCOEUR/dirvana/internal/logger"
	"github.com/NikitaCOEUR/dirvana/internal/shell"
)

// ExecParams contains parameters for the Exec command
type ExecParams struct {
	CachePath string
	AuthPath  string
	LogLevel  string
	Alias     string
	Args      []string
}

// Exec resolves and executes an alias or function defined by Dirvana
func Exec(params ExecParams) error {
	log := logger.New(params.LogLevel, os.Stderr)

	// Get current directory
	currentDir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get current directory: %w", err)
	}

	// Get the merged context from the full hierarchy (cached)
	engine := core.NewEngine(params.CachePath, params.AuthPath)
	dctx, err := engine.Load(currentDir)
	if err != nil {
		return fmt.Errorf("failed to load configuration: %w", err)
	}
	if engine.Changed {
		// Such as by a git pull, with no cd since
		if comps, err := initializeComponents(params.CachePath, params.AuthPath); err == nil {
			tellChanges(core.AuthorizedConfigDirs(currentDir, comps.auth, comps.config), comps.auth, comps.config, log)
		}
	}

	if dctx.Empty() {
		return fmt.Errorf("no dirvana context found for alias '%s'", params.Alias)
	}

	// Resolve the command to execute
	command, isFunction, err := resolveCommand(params, dctx.Aliases, dctx.Functions, currentDir, log)
	if err != nil {
		return err
	}

	if command == "" {
		return fmt.Errorf("empty command for alias '%s'", params.Alias)
	}

	if isFunction {
		command = functionScript(params.Alias, command, dctx)
	}
	if err := countDepth(params.Alias); err != nil {
		return err
	}

	// Execute the command via shell
	return executeCommand(params, command, isFunction, log)
}

// execve is a seam over syscall.Exec: the real call replaces the current
// process, which would silently kill the test binary (remaining tests AND
// the coverage flush) the moment a test reaches it
var execve = syscall.Exec

// functionScript returns the script running a function of the config: inside
// a function, where return and local work, next to the other names of the
// config its body uses, since the shell running it has none of the user's.
func functionScript(name, body string, dctx *core.Context) string {
	gen := shell.NewGenerator().WithShell(shell.Detect("auto")).WithBinary(shell.BinaryPath())
	var others []string
	for _, other := range slices.Sorted(maps.Keys(dctx.CommandMap())) {
		// "if test -f x" means the test of the shell, whatever the config
		// calls so for the user to type
		if other != name && !shell.IsBuiltin(other) && strings.Contains(body, other) {
			others = append(others, other)
		}
	}
	return strings.Join(append(gen.Wrappers(others), gen.CallFunction(name, body)), "\n")
}

// depthVar counts how many definitions of a config are running inside one
// another
const (
	depthVar = "DIRVANA_DEPTH"
	maxDepth = 50
)

// countDepth stops a function that calls itself without end, each time in one
// more process
func countDepth(name string) error {
	depth, _ := strconv.Atoi(os.Getenv(depthVar))
	if depth >= maxDepth {
		return fmt.Errorf("'%s' calls itself without end: use 'command NAME' to run the program of that name", name)
	}
	return os.Setenv(depthVar, strconv.Itoa(depth+1))
}

// resolveCommand resolves an alias or function and handles conditions/completion.
// isFunction reports a function body, which reads the arguments as its own
// positional parameters instead of having them appended.
func resolveCommand(params ExecParams, aliases map[string]config.AliasConfig, functions map[string]string, currentDir string, log *logger.Logger) (command string, isFunction bool, err error) {
	// Check if alias exists
	aliasConf, foundAlias := aliases[params.Alias]
	functionBody, foundFunction := functions[params.Alias]

	if !foundAlias && !foundFunction {
		return "", false, fmt.Errorf("alias '%s' not found in dirvana context", params.Alias)
	}

	if foundAlias {
		command, err = resolveAliasCommand(params, aliasConf, currentDir, log)
		return command, false, err
	}

	log.Debug().Str("function", params.Alias).Msg("Resolving function")
	return functionBody, true, nil
}

// resolveAliasCommand handles alias resolution with conditions and completion.
//
// A when: guards the command: when it does not hold - or cannot be told to
// hold - the main command must not run, so without an else: this is an
// error that says which condition failed.
func resolveAliasCommand(params ExecParams, aliasConf config.AliasConfig, currentDir string, log *logger.Logger) (string, error) {
	command := aliasConf.Command

	if aliasConf.When != nil {
		log.Debug().Str("alias", params.Alias).Msg("Evaluating conditions")

		cond, err := condition.Parse(aliasConf.When)
		if err != nil {
			return "", fmt.Errorf("invalid condition for alias '%s': %w", params.Alias, err)
		}

		// No Env snapshot: the conditions read the process environment
		// whenever a variable is not in Env
		ok, msg, err := cond.Evaluate(condition.Context{WorkingDir: currentDir})
		switch {
		case err != nil:
			return "", fmt.Errorf("failed to evaluate condition for alias '%s': %w", params.Alias, err)
		case ok:
			log.Debug().Str("alias", params.Alias).Msg("Conditions met")
		case aliasConf.Else != "":
			log.Debug().
				Str("alias", params.Alias).
				Str("reason", msg).
				Msg("Condition not met, using fallback command")
			command = aliasConf.Else
		default:
			return "", fmt.Errorf("condition not met for alias '%s':\n%s", params.Alias, msg)
		}
	}

	// Check if this is a completion call
	if len(params.Args) > 0 && (params.Args[0] == "__complete" || params.Args[0] == "completion") {
		if aliasConf.Completion != "" {
			command = aliasConf.Completion
			log.Debug().Str("alias", params.Alias).Str("completion_command", command).Msg("Using completion command for __complete or completion")
		}
	}

	log.Debug().Str("alias", params.Alias).Str("command", command).Msg("Resolving alias")
	return command, nil
}

// executeCommand executes the resolved command via shell
func executeCommand(params ExecParams, command string, isFunction bool, log *logger.Logger) error {
	// Detect shell type
	shellType := shell.Detect("auto")

	// Map shell type to executable name
	shellExec := shell.Executable(shellType)

	// Find shell executable path
	execPath, err := exec.LookPath(shellExec)
	if err != nil {
		return fmt.Errorf("shell not found: %s: %w", shellExec, err)
	}

	// Build argv for shell execution
	buildArgs := shell.BuildArgs
	if isFunction {
		buildArgs = shell.BuildScriptArgs
	}
	argv := buildArgs(shellExec, shellType, command, params.Args)

	log.Debug().
		Str("shell", shellExec).
		Str("argv", fmt.Sprintf("%q", argv)).
		Msg("Executing command via shell")

	// Execute the command via shell (replace current process)
	// This allows shell variable expansion, pipes, redirections, etc.
	err = execve(execPath, argv, os.Environ())

	// If we reach here, syscall.Exec failed (extremely rare)
	if errors.Is(err, syscall.E2BIG) {
		return errors.New("failed to execute command: it is too long with its arguments, move it to a script")
	}
	return fmt.Errorf("failed to execute command: %w", err)
}
