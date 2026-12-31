package completion

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/NikitaCOEUR/dirvana/internal/shell"
)

// ScriptCompleter handles tools that use standard bash completion scripts
// This is used by git, docker, systemctl, and many other Unix tools
// These tools have completion scripts in /usr/share/bash-completion/completions/
// or /etc/bash_completion.d/, or can be auto-downloaded from the registry
type ScriptCompleter struct {
	cacheDir string
	registry *Registry
}

// NewScriptCompleter creates a new script-based completer
func NewScriptCompleter(cacheDir string) *ScriptCompleter {
	return &ScriptCompleter{
		cacheDir: cacheDir,
		registry: NewRegistry(cacheDir),
	}
}

// completionScriptPaths returns possible locations for bash completion scripts
func (s *ScriptCompleter) completionScriptPaths(tool string) []string {
	// Scripts are filed under a command name. Joined as is, a path such as
	// ../../../../bin/deploy would leave these directories, and the file it
	// reaches would be sourced.
	if strings.ContainsRune(tool, filepath.Separator) {
		return nil
	}

	var paths []string
	for _, dir := range scriptDirs() {
		// Those bash-completion has for a command, then what tools name theirs
		for _, name := range []string{tool, tool + ".bash", tool + ".sh", tool + "-completion.bash"} {
			paths = append(paths, filepath.Join(dir, name))
		}
	}

	// Add dirvana cache location (bash scripts only)
	// Note: We only use bash scripts as they work for all shells (bash, zsh, fish)
	if s.cacheDir != "" {
		paths = append(paths,
			GetCompletionScriptPath(s.cacheDir, tool, "bash"),
		)
	}

	return paths
}

// scriptDirs are the directories completion scripts are installed in, those
// of the user first. A project must not bring its own: the variables are read
// as they are without it.
func scriptDirs() []string {
	var dirs []string
	add := func(dir, below string) {
		if filepath.IsAbs(dir) {
			dirs = append(dirs, filepath.Join(dir, below))
		}
	}
	const completions = "bash-completion/completions"
	add(shell.UserEnv("BASH_COMPLETION_USER_DIR"), "completions")
	add(shell.UserEnv("XDG_DATA_HOME"), completions)
	add(shell.UserEnv("HOME"), ".local/share/"+completions)
	shared := shell.UserEnv("XDG_DATA_DIRS")
	for _, dir := range filepath.SplitList(shared) {
		add(dir, completions)
	}
	return append(dirs,
		"/usr/share/bash-completion/completions",
		"/usr/local/share/bash-completion/completions",
		"/etc/bash_completion.d",
		// Homebrew: macOS with an Intel processor, then Apple's, then Linux
		"/usr/local/etc/bash_completion.d",
		"/opt/homebrew/share/bash-completion/completions",
		"/opt/homebrew/etc/bash_completion.d",
		"/home/linuxbrew/.linuxbrew/share/bash-completion/completions",
		"/home/linuxbrew/.linuxbrew/etc/bash_completion.d",
		"/run/current-system/sw/share/bash-completion/completions",
	)
}

// findCompletionScript finds the bash completion script for a tool
func (s *ScriptCompleter) findCompletionScript(tool string) string {
	for _, path := range s.completionScriptPaths(tool) {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

// Supports checks if the tool has a bash completion script available
// or can have one auto-installed
func (s *ScriptCompleter) Supports(ctx context.Context, tool string, _ []string) bool {
	// Check if script already exists, or if the tool gives one
	if s.findCompletionScript(tool) != "" || ownScript(ctx, s.cacheDir, tool) != "" {
		return true
	}

	// Check if we can download from registry
	if s.cacheDir != "" {
		registry, err := s.registry.Load()
		if err == nil {
			if _, ok := registry.Tools[tool]; ok {
				return true
			}
		}
	}

	return false
}

// Complete uses bash completion scripts to get suggestions
// It sources the completion script and calls the completion function
func (s *ScriptCompleter) Complete(ctx context.Context, tool string, args []string) ([]Suggestion, error) {
	got, err := s.answer(ctx, tool, args)
	return got.suggestions, err
}

func (s *ScriptCompleter) answer(ctx context.Context, tool string, args []string) (answer, error) {
	// Ensure script is available (find locally or download from registry)
	scriptPath, err := s.ensureScriptAvailable(ctx, tool)
	if err != nil {
		return answer{}, err
	}

	// Build bash completion script
	bashScript := s.buildBashCompletionScript(scriptPath, tool, args)

	// Execute the bash script
	output, err := s.executeBashScript(ctx, bashScript, tool)
	if err != nil {
		return answer{}, err
	}

	got := readScriptOutput(output)
	if len(args) > 0 {
		wholeWords(got.suggestions, args[len(args)-1])
	}
	sortSuggestions(got.suggestions)
	return got, nil
}

// optionsMark starts the line that ends the output of a script, with the
// options its function set. No suggestion has this character.
const optionsMark = "\x1f"

// readScriptOutput reads the suggestions of a script and the options they come
// with, which bash applies to them
func readScriptOutput(output []byte) answer {
	text, line, _ := strings.Cut(string(output), optionsMark)
	options := strings.Fields(line)
	noSpace, fileNames := slices.Contains(options, "nospace"), slices.Contains(options, "filenames")

	var got answer
	seen := make(map[string]bool) // poetry gives add for each of its forms
	for candidate := range strings.Lines(text) {
		candidate = strings.TrimRight(candidate, "\r\n")
		for _, s := range parseScriptOutput([]byte(candidate)) {
			// Where bash adds no space, scripts end with one what is complete
			s.NoSpace = noSpace && !strings.HasSuffix(candidate, " ")
			if fileNames && !strings.HasSuffix(s.Value, "/") {
				if info, err := os.Stat(expandHome(s.Value)); err == nil && info.IsDir() {
					s.Value += "/"
				}
			}
			if !seen[s.Value] {
				seen[s.Value] = true
				got.suggestions = append(got.suggestions, s)
			}
		}
	}
	// A function that finds nothing leaves it at that, unless it was
	// registered to have bash look for files
	got.noFiles = line != "" && !slices.ContainsFunc(options, func(option string) bool {
		return option == "default" || option == "bashdefault" || option == "filenames"
	})
	return got
}

// wholeWords makes the suggestions replace the whole word being completed.
// Bash takes test:unit for three words, and --out=json too: the functions
// then only answer with the last one.
func wholeWords(suggestions []Suggestion, word string) {
	kept := word[:strings.LastIndexAny(word, wordBreaks)+1]
	if kept == "" || strings.HasPrefix(word, "-") && !strings.Contains(kept, "=") {
		return
	}
	for _, s := range suggestions {
		if strings.HasPrefix(s.Value, kept) {
			return // the function put them together itself
		}
	}
	for i := range suggestions {
		if strings.HasPrefix(suggestions[i].Value, word[len(kept):]) {
			suggestions[i].Value = kept + suggestions[i].Value
		}
	}
}

// wordBreaks are the characters bash makes words of their own, in a command
// line it completes
const wordBreaks = "=:@"

// splitWords splits the words of a command line as bash does before it calls
// a completion function
func splitWords(words []string) []string {
	var split []string
	for _, word := range words {
		start := 0
		for i := 1; i < len(word); i++ {
			before, here := strings.IndexByte(wordBreaks, word[i-1]) >= 0, strings.IndexByte(wordBreaks, word[i]) >= 0
			if before != here {
				split = append(split, word[start:i])
				start = i
			}
		}
		split = append(split, word[start:])
	}
	return split
}

// ensureScriptAvailable finds or downloads the completion script for a tool
func (s *ScriptCompleter) ensureScriptAvailable(ctx context.Context, tool string) (string, error) {
	scriptPath := s.findCompletionScript(tool)

	if scriptPath == "" {
		scriptPath = ownScript(ctx, s.cacheDir, tool)
	}

	// If no script found, try to download from registry
	if scriptPath == "" && s.cacheDir != "" {
		registry, err := s.registry.Load()
		if err == nil {
			// Try to download for bash (default)
			if err := s.registry.DownloadScript(tool, "bash", registry); err == nil {
				// Retry finding the script
				scriptPath = s.findCompletionScript(tool)
			}
		}

		if scriptPath == "" {
			return "", fmt.Errorf("no completion script found for %s", tool)
		}
	}

	return scriptPath, nil
}

// buildBashCompletionScript generates the bash script that will run the completion
func (s *ScriptCompleter) buildBashCompletionScript(scriptPath, tool string, args []string) string {
	line := append([]string{tool}, args...)
	// COMP_WORDS and COMP_CWORD have the words as bash splits them. The word
	// being completed is empty after a separator, though not in COMP_WORDS.
	compWords := append([]string{tool}, splitWords(args)...)
	compCword := len(compWords) - 1
	cur, prev := compWords[compCword], ""
	if compCword > 0 {
		prev = compWords[compCword-1]
		if cur != "" && strings.Trim(cur, wordBreaks) == "" {
			cur = ""
		}
	}

	// No set -e: completion functions are written for an interactive shell,
	// where a failing test inside them is routine (bash-completion's own
	// word splitting ends on one), and errexit would abort them midway.
	return fmt.Sprintf(`
# What the function asks of bash for its answer. The real one only works in a
# completion started by a key.
__dirvana_options=" "
compopt() {
    while [ $# -gt 0 ]; do
        case "$1" in
            -o) __dirvana_options+="$2 "; shift ;;
            +o) __dirvana_options="${__dirvana_options// $2 / }"; shift ;;
        esac
        shift
    done
}

# Source bash_completion framework if available
for framework in /usr/share/bash-completion/bash_completion /etc/bash_completion \
    /opt/homebrew/etc/profile.d/bash_completion.sh /usr/local/etc/profile.d/bash_completion.sh; do
    if [ -f "$framework" ]; then
        source "$framework"
        break
    fi
done

# Source the tool's completion script
source %[1]s 2>/dev/null || [ -n "$(complete -p -- %[5]s 2>/dev/null)" ] || declare -F "_"%[5]s >/dev/null || exit 1

# Set up completion variables
COMP_WORDS=(%[2]s)
COMP_CWORD=%[3]d
COMP_LINE=%[4]s
COMP_POINT=${#COMP_LINE}
COMP_TYPE=9
COMP_KEY=9

# Many completion scripts expect lowercase variables
words=("${COMP_WORDS[@]}")
cword=$COMP_CWORD
cur=%[6]s
prev=%[7]s

# The function the script registered for the tool is the one bash would
# call; its name often has nothing to do with the tool's (git registers
# __git_wrap__git_main). Scripts that only define a function fall back to
# the conventional names.
tool=%[5]s
func= command=
spec=$(complete -p -- "$tool" 2>/dev/null)
if [[ $spec =~ -F\ ([^ ]+) ]]; then
    func=${BASH_REMATCH[1]}
elif [[ $spec =~ -C\ \'?([^\ \']+) ]]; then
    command=${BASH_REMATCH[1]}
else
    for candidate in "__${tool}_main" "_${tool}" "__${tool}"; do
        if declare -F "$candidate" >/dev/null; then
            func=$candidate
            # Nothing says how it is meant to be registered
            __dirvana_options+="default "
            break
        fi
    done
fi
[ -n "$func$command" ] || exit 1
rest=$spec
while [[ $rest =~ -o\ ([a-z]+)(.*) ]]; do
    __dirvana_options+="${BASH_REMATCH[1]} "
    rest=${BASH_REMATCH[2]}
done

# Cobra's own function lays the descriptions out, unless it is asked for
# suggestions to put on the line one after the other
[[ $func == __start_* ]] && COMP_TYPE=37

if [ -n "$command" ]; then
    export COMP_LINE COMP_POINT COMP_TYPE COMP_KEY
    "$command" "$tool" "$cur" "$prev"
    __dirvana_options+="default "
else
    # Called the way bash calls a -F function: bash-completion's functions
    # (_make, _ssh...) read the command, current and previous words from $1-$3
    "$func" "$tool" "$cur" "$prev"
    # Output completions (one per line)
    for completion in "${COMPREPLY[@]}"; do
        printf '%%s\n' "$completion"
    done
fi
printf '\037%%s' "$__dirvana_options"
`,
		shellQuote(scriptPath),
		strings.Join(escapeShellWords(compWords), " "),
		compCword,
		shellQuote(strings.Join(line, " ")),
		shellQuote(tool),
		shellQuote(cur),
		shellQuote(prev),
	)
}

// userBash returns the bash found without the PATH of the project, which could
// have one of its own there
func userBash() string {
	if path, ok := lookUserPath("bash"); ok {
		return path
	}
	return "bash"
}

// executeBashScript executes the bash completion script with timeout
func (s *ScriptCompleter) executeBashScript(ctx context.Context, bashScript, tool string) ([]byte, error) {
	// Debug: uncomment to see the generated script
	// fmt.Fprintf(os.Stderr, "=== Bash script for %s ===\n%s\n===\n", tool, bashScript)

	// The functions run programs, sed and the tool for a start: those of the
	// user, not what a project puts in front of them in PATH
	env := append(os.Environ(), "PATH="+shell.UserEnv("PATH"))
	output, err := execWithTimeoutAndEnv(ctx, env, userBash(), "-c", bashScript)
	if err != nil {
		return nil, fmt.Errorf("completion script failed for %s: %w", tool, err)
	}

	return output, nil
}

// shellQuote makes s a single bash word that is never expanded: everything
// interpolated into the generated script goes through it
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

// escapeShellWords escapes words for use in bash arrays
func escapeShellWords(words []string) []string {
	escaped := make([]string, len(words))
	for i, word := range words {
		escaped[i] = shellQuote(word)
	}
	return escaped
}

// parseScriptOutput parses the output from bash completion scripts
// Format: one suggestion per line, may include descriptions separated by tab or space
func parseScriptOutput(output []byte) []Suggestion {
	// Use common parser with description support
	return parseCompletionOutput(output, true)
}
