package shell

import (
	"bytes"
	"fmt"
	"strings"
	"text/template"
)

// CompletionGenerator generates the completion code of a shell. Only the
// embedded template differs between them.
type CompletionGenerator struct {
	shell    string
	template string
}

// NewCompletionGenerator returns the generator for the given shell. Anything
// else gets bash, the shell Detect falls back to and the syntax the rest of
// the generated code then uses: one script holding the completion code of
// every shell is valid in none of them.
func NewCompletionGenerator(shell string) *CompletionGenerator {
	switch shell {
	case Zsh:
		return &CompletionGenerator{shell: Zsh, template: zshFunctionTemplate}
	case Fish:
		return &CompletionGenerator{shell: Fish, template: fishFunctionTemplate}
	default:
		return &CompletionGenerator{shell: Bash, template: bashTemplate}
	}
}

// Name returns the shell name
func (g *CompletionGenerator) Name() string {
	return g.shell
}

// GenerateCompletionFunction emits the shell template followed by one
// registration line per command, naming the aliases that run it, with the
// arguments they give it: gco=checkout.
// aliasCommands maps alias name -> underlying command (empty string for
// functions). without are the aliases that must have no completion.
func (g *CompletionGenerator) GenerateCompletionFunction(aliasCommands map[string]string, without ...string) []string {
	aliases := make(map[string][]string)
	for _, alias := range sortedKeys(aliasCommands) {
		tool, args, _ := strings.Cut(aliasCommands[alias], " ")
		switch {
		case g.shell == Bash:
			tool = "" // which has no use for it
		case args != "":
			alias += "=" + quote(g.shell, args)
		}
		aliases[tool] = append(aliases[tool], alias)
	}
	lines := strings.Split(g.template, "\n")
	for _, cmd := range sortedKeys(aliases) {
		lines = append(lines, "__dirvana_register_completion "+quote(g.shell, cmd)+" "+strings.Join(aliases[cmd], " "))
	}
	if len(without) > 0 && g.shell == Bash {
		lines = append(lines, "__dirvana_no_completion "+strings.Join(without, " "))
	}
	return lines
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
