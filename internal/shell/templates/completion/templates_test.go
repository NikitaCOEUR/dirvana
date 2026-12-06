// Package completion_test runs the completion templates in the shells they
// are written for: what these files produce is only ever interpreted by bash,
// zsh or fish, never by Go.
package completion_test

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// requireShell skips the test when the shell it needs is not installed
func requireShell(t *testing.T, name string) string {
	t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s is not installed", name)
	}
	return path
}

// zshDriver types a line into an interactive zsh, presses TAB once, then
// Enter, and prints what the command received. Only a real line editor
// shows what a completion inserts: _describe and compadd cannot run outside
// of one. "dirvana" is replaced by a function answering what the test
// wants, so only the template is exercised.
const zshDriver = `
zmodload zsh/zpty || exit 2
zpty z zsh -f -i
zpty -w z 'PS1="> "; setopt no_unset; autoload -Uz compinit; compinit -u -D'
zpty -w z "source $TEMPLATE"
zpty -w z 'dirvana() { print -r -- "$DIRVANA_FAKE_SUGGESTIONS"; }'
# Split so that the echo of this definition cannot pass for its output
zpty -w z 'k() { print -r -- "AR""GS:[$*]"; }'
zpty -w z 'compdef __dirvana_complete_zsh k'
zpty -w -n z "$TYPED"$'\t'
sleep 0.3
zpty -w -n z $'\r'
zpty -r -m z out '*ARGS:\[*\]*'
print -r -- "$out"
zpty -d z
`

var argsLine = regexp.MustCompile(`ARGS:\[([^\]]*)\]`)

// zshComplete returns the command line zsh runs after completing typed
func zshComplete(t *testing.T, typed string, suggestions ...string) string {
	t.Helper()
	zsh := requireShell(t, "zsh")

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, zsh, "-f", "-c", zshDriver)
	cmd.Env = append(os.Environ(),
		"TEMPLATE=zsh_function.tmpl",
		"TYPED="+typed,
		"DIRVANA_FAKE_SUGGESTIONS="+strings.Join(suggestions, "\n"),
	)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "zsh driver failed:\n%s", out)

	m := argsLine.FindAllStringSubmatch(string(out), -1)
	require.NotEmpty(t, m, "the command never ran:\n%s", out)
	return m[len(m)-1][1]
}

func TestZsh_ColonInValueIsNotADescription(t *testing.T) {
	// _describe takes everything after the first colon as the description,
	// so nginx:latest was offered as "nginx" and "nginx:l" matched nothing
	suggestions := []string{"nginx:latest\tImage tag", "nginx:alpine"}

	assert.Equal(t, "nginx:latest", zshComplete(t, "k nginx:l", suggestions...))
	assert.Equal(t, "nginx:", zshComplete(t, "k ngi", suggestions...))
}
