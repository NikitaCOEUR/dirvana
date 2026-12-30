// Package shell generates shell code from Dirvana configuration.
package shell

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/NikitaCOEUR/dirvana/internal/config"
)

// Generator generates shell code from configuration
type Generator struct {
	Shell string // Target shell: "bash", "zsh", "fish"; anything else is written for bash
	// Binary is the dirvana the generated code calls back, "dirvana" when
	// empty. Export sets it to itself: the binary the hook runs, which works
	// off $PATH and reads the cache it writes.
	Binary string
	// SelfReferencing holds the variables defined from their own value; what
	// they are given is recorded for the next export (see ResetSelfReferences)
	SelfReferencing map[string]bool
}

// NewGenerator creates a new shell code generator
func NewGenerator() *Generator {
	return &Generator{}
}

// WithShell sets the target shell
func (g *Generator) WithShell(shell string) *Generator {
	g.Shell = shell
	return g
}

// WithBinary sets the dirvana the generated code calls back
func (g *Generator) WithBinary(path string) *Generator {
	g.Binary = path
	return g
}

// WithSelfReferencing sets the variables defined from their own value
func (g *Generator) WithSelfReferencing(names map[string]bool) *Generator {
	g.SelfReferencing = names
	return g
}

// recordGiven returns the line recording the value a self-referencing
// variable was just given, none for the others
func (g *Generator) recordGiven(name string) []string {
	if !g.SelfReferencing[name] {
		return nil
	}
	if g.Shell == Fish {
		return []string{fmt.Sprintf("set -gx %s%s \"$%s\"", givenPrefix, name, name)}
	}
	return []string{fmt.Sprintf("export %s%s=\"$%s\"", givenPrefix, name, name)}
}

// binary returns the dirvana to call, as one command word of the target shell
func (g *Generator) binary() string {
	if g.Binary == "" {
		return "dirvana"
	}
	return CommandWord(g.Shell, g.Binary)
}

// quote makes s a single shell word that the given shell reads back
// verbatim. Inside single quotes, bash and zsh treat every character
// literally, so a quote has to be closed, escaped and reopened. Fish instead
// gives \\ and \' their escape meaning there, and a lone trailing backslash
// would leave the quote open.
func quote(shell, s string) string {
	if shell == Fish {
		return "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(s) + "'"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// sortedKeys returns sorted keys from a map for deterministic output
func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}

// generateAliases generates shell-specific alias/function wrappers and returns
// the generated lines along with a map of alias->underlying command for completion registration.
// completionMap is the source of truth for completion commands (core.Context.CompletionMap).
func (g *Generator) generateAliases(aliases map[string]config.AliasConfig, completionMap map[string]string) ([]string, map[string]string) {
	var parts []string
	aliasCommands := make(map[string]string)
	keys := sortedKeys(aliases)

	// For zsh and fish, we need to use functions instead of aliases for completion to work
	// For bash, aliases work fine
	useShellFunctions := (g.Shell == Zsh || g.Shell == Fish)

	if useShellFunctions {
		parts = append(parts, "\n# Aliases (using dirvana exec wrapper as functions)")
		for _, key := range keys {
			if g.Shell == Fish {
				// Fish uses a different function syntax
				parts = append(parts, fmt.Sprintf("function %s; %s exec %s $argv; end", key, g.binary(), key))
			} else {
				// No complete -r here: zsh has no such builtin, so the call
				// only went through command_not_found_handler, which
				// distributions hook to a slow package lookup
				parts = append(parts, aliasProofFunction(key, fmt.Sprintf("%s exec %s \"$@\"", g.binary(), key)))
			}
			if cmd, ok := completionMap[key]; ok {
				aliasCommands[key] = baseCommand(cmd)
			}
		}
	} else {
		parts = append(parts, "\n# Aliases (using dirvana exec wrapper)")
		for _, key := range keys {
			// Clean up any existing completion before defining alias
			// This prevents completion conflicts when reusing alias names
			parts = append(parts, fmt.Sprintf("complete -r %s 2>/dev/null || true", key))
			parts = append(parts, fmt.Sprintf("alias %s=%s", key, quote(g.Shell, g.binary()+" exec "+key)))
			if cmd, ok := completionMap[key]; ok {
				aliasCommands[key] = baseCommand(cmd)
			}
		}
	}

	return parts, aliasCommands
}

// aliasProofFunction defines a bash or zsh function that replaces any alias of
// the same name, which the user's own configuration often has (gst from
// oh-my-zsh, ll from most distributions). Written as name(), the definition
// would have its name alias-expanded and fail to parse - in zsh, taking the
// whole eval down with it. The name that follows the function keyword is not
// subject to alias expansion; unalias makes the function the one that runs.
func aliasProofFunction(name, body string) string {
	return fmt.Sprintf("unalias %s 2>/dev/null || true\nfunction %s {\n%s\n}", name, name, body)
}

// baseCommand returns the command whose native completion an alias can
// borrow: the first word of cmd ("git status" -> "git"), or "" when that word
// is not a plain command name - a subshell, a quoted path with a space, a
// variable. Nothing native exists for those, and the name is written
// unquoted into the generated code, where such a word broke the syntax of
// everything that followed. "" leaves completion to dirvana alone.
func baseCommand(cmd string) string {
	fields := strings.Fields(cmd)
	if len(fields) == 0 || !isCommandName(fields[0]) {
		return ""
	}
	return fields[0]
}

// UnquoteWord reverses quote: a word wrapped in single quotes gives back the
// string quote was given. Anything else is returned as is.
func UnquoteWord(shell, word string) string {
	if len(word) < 2 || word[0] != '\'' || word[len(word)-1] != '\'' {
		return word
	}
	inner := word[1 : len(word)-1]
	if shell == Fish {
		return strings.NewReplacer(`\\`, `\`, `\'`, "'").Replace(inner)
	}
	return strings.ReplaceAll(inner, `'\''`, "'")
}

// CommandWord makes path one command word of the given shell, leaving the
// usual unquoted install paths as they read.
func CommandWord(shell, path string) string {
	if isCommandName(path) {
		return path
	}
	return quote(shell, path)
}

// isCommandName reports whether s is made only of characters that bash, zsh
// and fish all read literally, and cannot be taken for an option
func isCommandName(s string) bool {
	if s == "" || s[0] == '-' {
		return false
	}
	for _, r := range s {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !isAlnum && !strings.ContainsRune("_./+-", r) {
			return false
		}
	}
	return true
}

// functions returns the code defining the functions of the config.
//
// Each definition is a string given to eval, so that a body with a syntax
// error costs that function alone: written out, it is a syntax error of the
// whole generated code, and every later definition is lost with it. The body
// goes in as written, since indenting it would change its multi-line strings
// and hide the end of its here-documents.
func (g *Generator) functions(functions map[string]string) []string {
	const notLoaded = "echo 'dirvana: function '%s' not loaded: syntax error' >&2"
	var parts, names, codes []string
	for _, name := range sortedKeys(functions) {
		body := functions[name]
		failed := fmt.Sprintf(notLoaded, name)
		if g.Shell == Fish {
			parts = append(parts, "eval "+quote(Fish, fmt.Sprintf("function %s\n%s\nend", name, body))+"; or "+failed)
			continue
		}
		code := quote(g.Shell, aliasProofFunction(name, body))
		if g.Shell != Zsh && strings.ContainsAny(body, "(`") {
			names, codes = append(names, name), append(codes, code)
			continue
		}
		parts = append(parts, "eval "+code+" || "+failed)
	}
	if len(names) == 0 {
		return parts
	}

	// Bash gives up on everything it is evaluating, not just on the
	// innermost eval, for an error inside $(...): these are tried in a
	// subshell first. All at once, since a subshell costs more than the
	// definitions, and one by one only to find which one is wrong.
	return append(parts,
		"__dirvana_names=("+strings.Join(names, " ")+")",
		"__dirvana_codes=("+strings.Join(codes, "\n")+")",
		`if (for __dirvana_i in "${!__dirvana_codes[@]}"; do eval "${__dirvana_codes[__dirvana_i]}" || exit 1; done) 2>/dev/null; then
for __dirvana_i in "${!__dirvana_codes[@]}"; do eval "${__dirvana_codes[__dirvana_i]}"; done
else
for __dirvana_i in "${!__dirvana_codes[@]}"; do
(eval "${__dirvana_codes[__dirvana_i]}") && eval "${__dirvana_codes[__dirvana_i]}" || `+fmt.Sprintf(notLoaded, `"${__dirvana_names[__dirvana_i]}"`)+`
done
fi
unset __dirvana_names __dirvana_codes __dirvana_i`)
}

// shellEnv returns the code setting variables from the output of commands. A
// command with a syntax error leaves its variable alone, and the rest of the
// code unharmed (see functions).
func (g *Generator) shellEnv(shellEnv map[string]string) []string {
	var parts []string
	for _, name := range sortedKeys(shellEnv) {
		failed := fmt.Sprintf("echo 'dirvana: variable %s not set: syntax error in its command' >&2", name)
		given := strings.Join(g.recordGiven(name), "\n")
		if g.Shell == Fish {
			// A bare substitution splits the output into a list, one
			// element per line; string collect keeps it one value like
			// "$(...)" does. begin/end makes it collect every statement
			// of the command (a && b), on lines of their own so a
			// trailing comment cannot swallow the end. The final true tells
			// a command that failed from one that could not be read.
			code := fmt.Sprintf("set -gx %s (begin\n%s\nend | string collect)\n%s\ntrue", name, shellEnv[name], given)
			parts = append(parts, "eval "+quote(Fish, code)+"; or "+failed)
			continue
		}
		// As a function, the command is read whole before any of it runs.
		// It then runs in a subshell of its own: whatever status it ends
		// with, even through exit, its output is the value.
		code := quote(g.Shell, "__dirvana_sh() {\n"+shellEnv[name]+"\n}")
		parts = append(parts, fmt.Sprintf("if __dirvana_value=\"$(eval %s || exit 1; (__dirvana_sh) || :)\"; then", code),
			fmt.Sprintf("export %s=\"$__dirvana_value\"", name))
		if given != "" {
			parts = append(parts, given)
		}
		parts = append(parts, "else "+failed, "fi", "unset __dirvana_value")
	}
	return parts
}

// GenerateShellEnv creates the code setting only these variables again
func (g *Generator) GenerateShellEnv(shellEnv map[string]string) string {
	return strings.Join(g.shellEnv(shellEnv), "\n") + "\n"
}

// Generate creates shell code for aliases, functions, and environment variables.
// Aliases are thin wrappers around dirvana exec.
// completionMap maps alias names to their completion commands (core.Context.CompletionMap).
// staticEnv contains simple string values, shellEnv contains shell commands to execute.
func (g *Generator) Generate(aliases map[string]config.AliasConfig, functions, staticEnv, shellEnv, completionMap map[string]string) string {
	var parts []string

	parts = append(parts, "# Generated by Dirvana - Do not edit manually")
	parts = append(parts, "# Using wrapper architecture for better performance")

	// Collect alias->underlying command mapping for completion registration
	aliasCommands := make(map[string]string)

	// Generate simple alias/function wrappers
	if len(aliases) > 0 {
		aliasParts, cmds := g.generateAliases(aliases, completionMap)
		parts = append(parts, aliasParts...)
		maps.Copy(aliasCommands, cmds)
	}

	// Generate real shell functions
	// Functions contain actual shell code and must be defined directly (not via dirvana exec)
	if len(functions) > 0 {
		parts = append(parts, "\n# Functions")
		parts = append(parts, g.functions(functions)...)
		for key := range functions {
			// Functions have no underlying command
			aliasCommands[key] = ""
		}
	}

	// Generate static environment variables
	if len(staticEnv) > 0 {
		parts = append(parts, "\n# Environment Variables")
		for _, key := range sortedKeys(staticEnv) {
			parts = append(parts, exportLine(g.Shell, key, staticEnv[key]))
			parts = append(parts, g.recordGiven(key)...)
		}
	}

	// Generate dynamic environment variables (shell commands that get executed)
	if len(shellEnv) > 0 {
		parts = append(parts, "\n# Dynamic Environment Variables")
		parts = append(parts, g.shellEnv(shellEnv)...)
	}

	// Generate smart completion function for bash, zsh, and fish
	if len(aliasCommands) > 0 {
		parts = append(parts, "\n# Completions (via dirvana completion)")
		// The completion functions are fixed text: they find the dirvana to
		// call here, and fall back to $PATH when sourced on their own
		if g.Binary != "" {
			if g.Shell == Fish {
				parts = append(parts, "set -g __dirvana_bin "+quote(Fish, g.Binary))
			} else {
				parts = append(parts, "__dirvana_bin="+quote(g.Shell, g.Binary))
			}
		}
		completionGen := NewCompletionGenerator(g.Shell)
		parts = append(parts, completionGen.GenerateCompletionFunction(aliasCommands)...)
	}

	return strings.Join(parts, "\n") + "\n"
}
