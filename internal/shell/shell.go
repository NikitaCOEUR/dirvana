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
	// they are given is recorded for the next export (see ResetEnv)
	SelfReferencing map[string]bool
	// ShPrefixes holds what goes in front of the output of commands
	ShPrefixes map[string]string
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

// WithShPrefixes sets what goes in front of the output of commands
func (g *Generator) WithShPrefixes(prefixes map[string]string) *Generator {
	g.ShPrefixes = prefixes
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

// tellReadOnly returns the line saying that a variable is skipped (see
// unlessReadOnly), which the other shells do by themselves
func (g *Generator) tellReadOnly(name string) []string {
	if g.Shell != Zsh {
		return nil
	}
	return []string{fmt.Sprintf("[[ ${(t)%[1]s-} != *readonly* ]] || echo 'dirvana: variable %[1]s not set: it is read-only' >&2", name)}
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

// definable returns the names the shell lets one define, sorted
func definable[V any](shell string, m map[string]V) []string {
	return slices.DeleteFunc(sortedKeys(m), func(name string) bool { return Refuses(shell, name) })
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
	keys := definable(g.Shell, aliases)

	// For zsh and fish, we need to use functions instead of aliases for completion to work
	// For bash, aliases work fine
	useShellFunctions := (g.Shell == Zsh || g.Shell == Fish)

	if useShellFunctions {
		parts = append(parts, "\n# Aliases (using dirvana exec wrapper as functions)")
		parts = append(parts, g.Wrappers(keys)...)
		for _, key := range keys {
			if cmd, ok := completionMap[key]; ok {
				aliasCommands[key] = baseCommand(cmd)
			}
		}
	} else {
		parts = append(parts, "\n# Aliases (using dirvana exec wrapper)")
		if len(keys) > 0 {
			// Clean up any existing completion before defining alias
			// This prevents completion conflicts when reusing alias names
			parts = append(parts, fmt.Sprintf("complete -r %s 2>/dev/null || true", strings.Join(keys, " ")))
		}
		for _, key := range keys {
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
	return fmt.Sprintf("%s\nfunction %s {\n%s\n}", unalias(name), name, body)
}

// unalias removes these bash or zsh aliases, those that exist. All at once:
// each redirection opens a file.
func unalias(names ...string) string {
	return fmt.Sprintf("unalias %s 2>/dev/null || true", strings.Join(names, " "))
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

// CallFunction returns the script defining a function and calling it with the
// arguments of the script
func (g *Generator) CallFunction(name, body string) string {
	if g.Shell == Fish {
		return fmt.Sprintf("function %s\n%s\nend\n%s $argv", name, body, name)
	}
	return aliasProofFunction(name, body) + "\n" + name + " \"$@\""
}

// Wrappers returns the code defining each name as a function that has dirvana
// run what the config calls so, in a process of its own: no text of a config
// is ever code in the user's shell. The aliases go first, as in
// aliasProofFunction.
func (g *Generator) Wrappers(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	var parts []string
	if g.Shell != Fish {
		parts = append(parts, unalias(names...))
	}
	bin := g.binary()
	if g.Shell == Zsh {
		// Zsh takes 0.1 ms to read each function, and more in a long config,
		// but defines any number of names at once. $0 is not always the name:
		// see the function_argzero option. The first element is [0] or [1],
		// see ksh_arrays, but always at :0:1.
		return append(parts, fmt.Sprintf("function %s { %s exec \"${funcstack[@]:0:1}\" \"$@\"; }", strings.Join(names, " "), bin))
	}
	for _, name := range names {
		if g.Shell == Fish {
			parts = append(parts, fmt.Sprintf("function %s; %s exec %s $argv; end", name, bin, name))
		} else {
			parts = append(parts, fmt.Sprintf("function %s { %s exec %s \"$@\"; }", name, bin, name))
		}
	}
	return parts
}

// shellEnv returns the code setting variables from the output of commands.
//
// Each command is a string given to eval, so that a syntax error costs its
// variable alone, which keeps the value it had: written out, it would be a
// syntax error of the whole generated code.
func (g *Generator) shellEnv(shellEnv map[string]string) []string {
	var parts []string
	for _, name := range sortedKeys(shellEnv) {
		failed := fmt.Sprintf("echo 'dirvana: variable %s not set: syntax error in its command' >&2", name)
		// Exported, it would keep every program from starting, see MaxValue
		tooLong := fmt.Sprintf("echo 'dirvana: variable %s left out: no program starts with a value that long' >&2", name)
		given := strings.Join(g.recordGiven(name), "\n")
		if g.Shell == Fish {
			// A bare substitution splits the output into a list, one
			// element per line; string collect keeps it one value like
			// "$(...)" does. begin/end makes it collect every statement
			// of the command (a && b), on lines of their own so a
			// trailing comment cannot swallow the end. The final true tells
			// a command that failed from one that could not be read.
			code := fmt.Sprintf("set -l __dirvana_value (begin\n%s\nend | string collect --allow-empty)\n", shellEnv[name]) +
				fmt.Sprintf("if test (string length -- \"$__dirvana_value\") -gt %d; and test (printf %%s \"$__dirvana_value\" | command wc -c) -gt %d\n%s\n", MaxValue/4, MaxValue, tooLong) +
				fmt.Sprintf("else\nset -gx %s %s\"$__dirvana_value\"\n%s\nend\ntrue", name, g.shPrefix(name), given)
			parts = append(parts, "eval "+quote(Fish, code)+"; or "+failed)
			continue
		}
		// As a function, the command is read whole before any of it runs.
		// It then runs in a subshell of its own: whatever status it ends
		// with, even through exit, its output is the value. With glob_subst,
		// zsh expands an unquoted one that starts with = or ~.
		quotes := ""
		if g.Shell == Zsh {
			parts = append(parts, "typeset -g __dirvana_value")
			quotes = `"`
		}
		code := quote(g.Shell, "__dirvana_sh() {\n"+shellEnv[name]+"\n}")
		parts = append(parts, fmt.Sprintf("if __dirvana_value=%[2]s$(eval %[1]s || exit 1; (__dirvana_sh) || :)%[2]s; then", code, quotes),
			// Shells count characters, of 4 bytes at most: only a value that
			// may be too long is worth a subshell to count its bytes
			fmt.Sprintf("if [[ ${#__dirvana_value} -gt %d && $(LC_ALL=C; echo ${#__dirvana_value}) -gt %d ]]; then", MaxValue/4, MaxValue),
			tooLong, "else",
			fmt.Sprintf("%sexport %s=%s\"$__dirvana_value\"", unlessReadOnly(g.Shell, name), name, g.shPrefix(name)))
		parts = append(parts, g.tellReadOnly(name)...)
		if given != "" {
			parts = append(parts, given)
		}
		parts = append(parts, "fi", "else "+failed, "fi", "unset __dirvana_value")
	}
	return parts
}

func (g *Generator) shPrefix(name string) string {
	if prefix := g.ShPrefixes[name]; prefix != "" {
		return quote(g.Shell, prefix)
	}
	return ""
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

	if len(functions) > 0 {
		parts = append(parts, "\n# Functions")
		names := definable(g.Shell, functions)
		parts = append(parts, g.Wrappers(names)...)
		for _, key := range names {
			// Functions have no underlying command
			aliasCommands[key] = ""
		}
	}

	// Generate static environment variables
	if len(staticEnv) > 0 {
		parts = append(parts, "\n# Environment Variables")
		for _, key := range sortedKeys(staticEnv) {
			parts = append(parts, g.tellReadOnly(key)...)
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
			switch g.Shell {
			case Fish:
				parts = append(parts, "set -g __dirvana_bin "+quote(Fish, g.Binary))
			case Zsh:
				// This runs inside a function, where warn_create_global
				// complains of a plain assignment
				parts = append(parts, "typeset -g __dirvana_bin="+quote(Zsh, g.Binary))
			default:
				parts = append(parts, "__dirvana_bin="+quote(g.Shell, g.Binary))
			}
		}
		completionGen := NewCompletionGenerator(g.Shell)
		parts = append(parts, completionGen.GenerateCompletionFunction(aliasCommands)...)
	}

	return strings.Join(parts, "\n") + "\n"
}
