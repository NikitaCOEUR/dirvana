package shell

import (
	"testing"

	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/stretchr/testify/assert"
)

// A user alias of the same name must not break loading: oh-my-zsh defines
// gst, most distributions define ll. The generated definitions replace them.
func TestGenerated_ReplacesUserAliases(t *testing.T) {
	aliases := map[string]config.AliasConfig{"gst": {Command: "git status"}}
	functions := map[string]string{"ll": "echo dirvana-ll"}
	userAliases := map[string]string{
		Bash: "alias gst='echo user-gst'\nalias ll='echo user-ll'",
		Zsh:  "alias gst='echo user-gst'\nalias ll='echo user-ll'",
		Fish: "alias gst 'echo user-gst'\nalias ll 'echo user-ll'",
	}

	for _, sh := range []string{Bash, Zsh, Fish} {
		t.Run(sh, func(t *testing.T) {
			code := NewGenerator().WithShell(sh).Generate(aliases, functions, nil, nil, testCompletionMap(aliases))
			stdout, stderr := runGenerated(t, sh, userAliases[sh], code, "gst x\nll")
			assert.Empty(t, stderr)
			assert.Equal(t, "dirvana exec gst x\ndirvana-ll\n", stdout)
		})
	}
}
