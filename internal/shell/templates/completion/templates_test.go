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

// bashCompletionFramework is where distributions install bash-completion
const bashCompletionFramework = "/usr/share/bash-completion/bash_completion"

// bashComplete calls the completion function the way bash does for a line
// whose words readline split as given, and returns COMPREPLY. Under set -u,
// as the user's shell may be.
func bashComplete(t *testing.T, words []string, suggestions ...string) []string {
	t.Helper()
	bash := requireShell(t, "bash")
	if _, err := os.Stat(bashCompletionFramework); err != nil {
		t.Skip("bash-completion is not installed")
	}

	script := `
set -u
source "$FRAMEWORK"
source bash.tmpl
dirvana() { printf '%s\n' "$DIRVANA_FAKE_SUGGESTIONS"; }
read -ra COMP_WORDS <<< "$WORDS"
COMP_CWORD=$(( ${#COMP_WORDS[@]} - 1 ))
COMP_LINE="$LINE"
COMP_POINT=${#COMP_LINE}
__dirvana_complete
printf '%s\n' "${COMPREPLY[@]}"
`
	cmd := exec.CommandContext(t.Context(), bash, "--norc", "--noprofile", "-c", script)
	cmd.Env = append(os.Environ(),
		"FRAMEWORK="+bashCompletionFramework,
		// Set by an interactive bash, which this is standing in for
		"COLUMNS=80",
		"WORDS="+strings.Join(words, " "),
		"LINE="+strings.Join(words, ""),
		"DIRVANA_FAKE_SUGGESTIONS="+strings.Join(suggestions, "\n"),
	)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "bash failed:\n%s", out)

	return strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
}

func TestBash_ColonInCurrentWordIsNotInsertedTwice(t *testing.T) {
	// readline splits "k foo:ba" at the colon (it is in COMP_WORDBREAKS) and
	// replaces only "ba" with what COMPREPLY holds, so the reply must not
	// repeat "foo:" or the line becomes "k foo:foo:bar"
	assert.Equal(t, []string{"bar"}, bashComplete(t, []string{"k", "foo", ":", "ba"}, "foo:bar"))
	assert.Equal(t, []string{"bar  (first)", "baz  (second)"},
		bashComplete(t, []string{"k", "foo", ":", "ba"}, "foo:bar\tfirst", "foo:baz\tsecond"))
}

// TestZsh_RegisterWithoutCompinit is the session of someone who never ran
// compinit: _comps does not exist, and under no_unset subscripting it
// printed "parameter not set" for every alias dirvana registered.
func TestZsh_RegisterWithoutCompinit(t *testing.T) {
	zsh := requireShell(t, "zsh")

	script := "setopt no_unset; source zsh_function.tmpl; __dirvana_register_completion k kubectl; print done"
	out, err := exec.CommandContext(t.Context(), zsh, "-f", "-c", script).CombinedOutput()
	require.NoError(t, err)
	assert.Equal(t, "done\n", string(out))
}

// COLUMNS only exists in a shell that tracks the window size: bash 3.2
// (macOS) does not by default, and the description layout aborted the
// whole completion under set -u
func TestBash_CompletesWithoutColumns(t *testing.T) {
	bash := requireShell(t, "bash")
	script := `set -u
unset COLUMNS
source bash.tmpl
dirvana() { printf 'get\tGet things\ndescribe\tDescribe things\n'; }
COMP_WORDS=(k "")
COMP_CWORD=1
__dirvana_complete k "" k
printf '%s\n' "${COMPREPLY[@]}"`
	out, err := exec.CommandContext(t.Context(), bash, "--norc", "--noprofile", "-c", script).CombinedOutput()
	require.NoError(t, err, string(out))
	assert.Contains(t, string(out), "get")
	assert.Contains(t, string(out), "describe")
}

func TestBash_FlagValueIsNotInsertedTwice(t *testing.T) {
	// readline splits at = too: only the value is replaced
	assert.Equal(t, []string{"json"}, bashComplete(t, []string{"k", "--output", "=", "js"}, "--output=json"))
	assert.Equal(t, []string{"json", "jsonpath"},
		bashComplete(t, []string{"k", "--output", "=", "js"}, "--output=json", "--output=jsonpath"))
	// Without suggestions, the value is completed as a file name
	assert.Equal(t, []string{"zsh_function.tmpl"}, bashComplete(t, []string{"k", "--file", "=", "zsh_f"}))
}

func TestZsh_FlagValueIsCompletedInPlace(t *testing.T) {
	assert.Equal(t, "--output=json", zshComplete(t, "k --output=js", "--output=json"))
}
