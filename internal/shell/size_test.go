package shell

import (
	"fmt"
	"strings"
	"testing"

	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/stretchr/testify/assert"
)

// What entering a project costs grows with the code the shell reads and the
// state it hands to every program. A time would depend on the machine: the
// size does not, and one definition written apart for each name shows in it.
func TestGenerated_SizeWithManyAliases(t *testing.T) {
	const count = 300
	aliases := make(map[string]config.AliasConfig, count)
	var names []string
	for i := range count {
		name := fmt.Sprintf("alias-%03d", i)
		names = append(names, name)
		aliases[name] = config.AliasConfig{Command: fmt.Sprintf("some-command --number %d", i)}
	}

	// About a third above what it was when written, in bytes for each alias
	for sh, limit := range map[string]int{Bash: 125, Zsh: 55, Fish: 130} {
		code := NewGenerator().WithShell(sh).WithBinary("/usr/local/bin/dirvana").
			Generate(aliases, nil, nil, nil, testCompletionMap(aliases))
		assert.Less(t, len(code), limit*count, sh)
		t.Logf("%s: %d bytes, %d for each alias", sh, len(code), len(code)/count)

		if sh == Zsh {
			// Zsh takes 0.1 ms or more for each statement defining functions
			var statements []string
			for _, line := range strings.Split(code, "\n") {
				if strings.HasPrefix(line, "function ") && strings.Contains(line, " exec ") {
					statements = append(statements, line)
				}
			}
			if assert.Len(t, statements, 1) {
				assert.Contains(t, statements[0], strings.Join(names, " "))
			}
		}
	}

	state := NextState(State{}, names, nil, nil).Value()
	assert.Less(t, len(state), 6500)
}
