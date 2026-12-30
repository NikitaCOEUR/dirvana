package completion

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

	paths := []string{
		filepath.Join("/usr/share/bash-completion/completions", tool),
		filepath.Join("/usr/local/share/bash-completion/completions", tool),
		filepath.Join("/etc/bash_completion.d", tool),
		// Homebrew on macOS
		filepath.Join("/usr/local/etc/bash_completion.d", tool),
		filepath.Join("/opt/homebrew/etc/bash_completion.d", tool),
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
func (s *ScriptCompleter) Supports(_ context.Context, tool string, _ []string) bool {
	// Check if script already exists
	if s.findCompletionScript(tool) != "" {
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
	// Ensure script is available (find locally or download from registry)
	scriptPath, err := s.ensureScriptAvailable(tool)
	if err != nil {
		return nil, err
	}

	// Build bash completion script
	bashScript := s.buildBashCompletionScript(scriptPath, tool, args)

	// Execute the bash script
	output, err := s.executeBashScript(ctx, bashScript, tool)
	if err != nil {
		return nil, err
	}

	suggestions := parseScriptOutput(output)
	sortSuggestions(suggestions)
	return suggestions, nil
}

// ensureScriptAvailable finds or downloads the completion script for a tool
func (s *ScriptCompleter) ensureScriptAvailable(tool string) (string, error) {
	scriptPath := s.findCompletionScript(tool)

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
	// Build the command line as bash would see it
	// COMP_WORDS is an array: (tool arg1 arg2 ...)
	// COMP_CWORD is the index of the word being completed
	compWords := append([]string{tool}, args...)
	compCword := len(compWords) - 1

	// Create a bash script that:
	// 1. Sources the completion script
	// 2. Calls the completion function
	// 3. Outputs COMPREPLY
	// No set -e: completion functions are written for an interactive shell,
	// where a failing test inside them is routine (bash-completion's own
	// word splitting ends on one), and errexit would abort them midway.
	return fmt.Sprintf(`
# Source bash_completion framework if available
if [ -f /usr/share/bash-completion/bash_completion ]; then
    source /usr/share/bash-completion/bash_completion
elif [ -f /etc/bash_completion ]; then
    source /etc/bash_completion
fi

# Source the tool's completion script
source %[1]s 2>/dev/null || exit 1

# Set up completion variables
COMP_WORDS=(%[2]s)
COMP_CWORD=%[3]d
COMP_LINE=%[4]s
COMP_POINT=${#COMP_LINE}

# Many completion scripts expect lowercase variables
words=("${COMP_WORDS[@]}")
cword=$COMP_CWORD
cur="${COMP_WORDS[COMP_CWORD]}"
prev="${COMP_WORDS[COMP_CWORD-1]}"

# The function the script registered for the tool is the one bash would
# call; its name often has nothing to do with the tool's (git registers
# __git_wrap__git_main). Scripts that only define a function fall back to
# the conventional names.
tool=%[5]s
func=
if [[ $(complete -p -- "$tool" 2>/dev/null) =~ -F\ ([^ ]+) ]]; then
    func=${BASH_REMATCH[1]}
else
    for candidate in "__${tool}_main" "_${tool}" "__${tool}"; do
        if declare -F "$candidate" >/dev/null; then
            func=$candidate
            break
        fi
    done
fi
[ -n "$func" ] || exit 1

# Called the way bash calls a -F function: bash-completion's functions
# (_make, _ssh...) read the command, current and previous words from $1-$3
"$func" "${COMP_WORDS[0]}" "$cur" "$prev"

# Output completions (one per line)
for completion in "${COMPREPLY[@]}"; do
    printf '%%s\n' "$completion"
done
`,
		shellQuote(scriptPath),
		strings.Join(escapeShellWords(compWords), " "),
		compCword,
		shellQuote(strings.Join(compWords, " ")),
		shellQuote(tool),
	)
}

// userBash returns the bash found without the PATH of the project, which could
// have one of its own there
func userBash() string {
	for _, dir := range filepath.SplitList(shell.UserEnv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if path, err := exec.LookPath(filepath.Join(dir, "bash")); err == nil {
			return path
		}
	}
	return "bash"
}

// executeBashScript executes the bash completion script with timeout
func (s *ScriptCompleter) executeBashScript(ctx context.Context, bashScript, tool string) ([]byte, error) {
	// Debug: uncomment to see the generated script
	// fmt.Fprintf(os.Stderr, "=== Bash script for %s ===\n%s\n===\n", tool, bashScript)

	output, err := execWithTimeoutAndEnv(ctx, os.Environ(), userBash(), "-c", bashScript)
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
