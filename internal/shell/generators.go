package shell

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"
)

// CodeGenerator is an interface for shell-specific completion code generation
// Implementations generate shell code for bash, zsh, etc.
type CodeGenerator interface {
	// GenerateCompletionFunction generates shell-specific completion code for aliases.
	// aliasCommands maps alias name -> underlying command (empty string for functions).
	GenerateCompletionFunction(aliasCommands map[string]string) []string
	// Name returns the shell name (bash, zsh, etc.)
	Name() string
}

// registrationGenerator generates completion code for shells whose per-alias
// registration is a plain __dirvana_register_completion call (bash and zsh);
// only the embedded template differs between them.
type registrationGenerator struct {
	shell    string
	template string
}

// Name returns the shell name
func (g *registrationGenerator) Name() string {
	return g.shell
}

// GenerateCompletionFunction emits the shell template followed by one
// registration line per alias
func (g *registrationGenerator) GenerateCompletionFunction(aliasCommands map[string]string) []string {
	lines := strings.Split(g.template, "\n")
	for _, alias := range sortedKeys(aliasCommands) {
		lines = append(lines, fmt.Sprintf("__dirvana_register_completion %s %s", alias, aliasCommands[alias]))
	}
	return lines
}

// FishCodeGenerator generates fish-specific shell completion code
type FishCodeGenerator struct{}

// Name returns the shell name for fish
func (f *FishCodeGenerator) Name() string {
	return Fish
}

// GenerateCompletionFunction generates fish-specific completion functions
func (f *FishCodeGenerator) GenerateCompletionFunction(aliasCommands map[string]string) []string {
	var lines []string
	lines = append(lines, strings.Split(fishFunctionTemplate, "\n")...)
	for _, alias := range sortedKeys(aliasCommands) {
		cmd := aliasCommands[alias]
		// Wrapping gives the alias all that fish knows about its command. A
		// command wrapped in an alias of its own name has that already.
		if cmd != "" && cmd != alias {
			lines = append(lines, fmt.Sprintf("complete -c %s -w %s", alias, cmd))
		}
		// The condition asks dirvana, once: with an answer, it is offered and
		// file names are not; without one, fish goes on as for any command.
		ask := strings.TrimRight("__dirvana_fish_answers "+cmd, " ")
		// Fish keeps every rule it is given: one per load would pile up
		lines = append(lines, fmt.Sprintf(`complete -c %[1]s | string match -q "*'%[2]s'*"; `+
			`or complete -c %[1]s -f -n '%[2]s' -a '$__dirvana_fish_answer'`, alias, ask))
	}
	return lines
}

// NewCompletionGenerator creates appropriate shell code generator for the given shell type.
// Anything else gets bash, the shell Detect falls back to and the syntax the
// rest of the generated code then uses: one script holding the completion
// code of every shell is valid in none of them.
func NewCompletionGenerator(shell string) CodeGenerator {
	switch shell {
	case Zsh:
		return &registrationGenerator{shell: Zsh, template: zshFunctionTemplate}
	case Fish:
		return &FishCodeGenerator{}
	default:
		return &registrationGenerator{shell: Bash, template: bashTemplate}
	}
}

// GenerateHookCode generates shell hook code from embedded templates
func GenerateHookCode(shell, binaryPath string) (string, error) {
	var tmpl string
	switch shell {
	case Bash:
		tmpl = bashHookTemplate
	case Zsh:
		tmpl = zshHookTemplate
	case Fish:
		tmpl = fishHookTemplate
	default:
		tmpl = bashHookTemplate // Default to bash
	}

	// Parse template
	t, err := template.New("hook").Parse(tmpl)
	if err != nil {
		return "", fmt.Errorf("failed to parse hook template: %w", err)
	}

	// Execute template with binary path
	var buf bytes.Buffer
	data := struct {
		BinaryPath string
	}{
		BinaryPath: CommandWord(shell, binaryPath),
	}
	if err := t.Execute(&buf, data); err != nil {
		return "", fmt.Errorf("failed to execute hook template: %w", err)
	}

	return buf.String(), nil
}
