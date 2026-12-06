package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/NikitaCOEUR/dirvana/internal/shell"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runExportedCode evals each piece of generated code in a real shell, one
// after the other as the hook does on successive cd, then runs check there.
// The shell runs under the strictest options a user may have, with dirvana
// replaced by a stub and the given environment on top of the test's.
func runExportedCode(t *testing.T, sh string, env map[string]string, codes []string, check string) string {
	t.Helper()
	bin, err := exec.LookPath(sh)
	if err != nil {
		t.Skipf("%s is not installed", sh)
	}

	dir := t.TempDir()
	var script strings.Builder
	var args []string
	switch sh {
	case shell.Bash:
		args = []string{"--norc", "--noprofile"}
		script.WriteString("set -u\nshopt -s expand_aliases\ndirvana() { echo \"dirvana $*\"; }\n")
	case shell.Zsh:
		args = []string{"-f"}
		script.WriteString("autoload -Uz compinit && compinit -u -D\nsetopt no_unset\ndirvana() { echo \"dirvana $*\"; }\n")
	case shell.Fish:
		args = []string{"--no-config"}
		script.WriteString("function dirvana; echo dirvana $argv; end\n")
	}
	for i, code := range codes {
		path := filepath.Join(dir, "code"+strconv.Itoa(i))
		require.NoError(t, os.WriteFile(path, []byte(code), 0o600))
		if sh == shell.Fish {
			script.WriteString("source '" + path + "'\n")
		} else {
			script.WriteString("eval \"$(cat '" + path + "')\"\n")
		}
	}
	script.WriteString(check + "\n")
	scriptPath := filepath.Join(dir, "script")
	require.NoError(t, os.WriteFile(scriptPath, []byte(script.String()), 0o600))

	var out, errOut bytes.Buffer
	cmd := exec.Command(bin, append(args, scriptPath)...)
	cmd.Dir = dir
	// The shell keeps its own state (fish writes config.fish and
	// fish_variables) under these: never the real user's
	cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+t.TempDir(), "XDG_DATA_HOME="+t.TempDir())
	for name, value := range env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	require.NoError(t, cmd.Run(), "stdout:\n%s\nstderr:\n%s", out.String(), errOut.String())
	assert.Empty(t, errOut.String())
	return out.String()
}

// posixCheck prints what a bash or zsh session holds, one name=value per line
const posixCheck = `for name in ll greet; do type "$name" >/dev/null 2>&1 && echo "$name=defined" || echo "$name=absent"; done
printf 'EDITOR=%s\n' "$EDITOR"
printf 'PROJECT_VAR=%s\n' "${PROJECT_VAR-<unset>}"
printf 'STATE=%s\n' "${DIRVANA_STATE-<unset>}"`

// fishCheck is posixCheck for fish
const fishCheck = `for name in ll greet; if type -q $name; echo "$name=defined"; else; echo "$name=absent"; end; end
printf 'EDITOR=%s\n' "$EDITOR"
set -q PROJECT_VAR; and printf 'PROJECT_VAR=%s\n' "$PROJECT_VAR"; or echo 'PROJECT_VAR=<unset>'
set -q DIRVANA_STATE; and printf 'STATE=%s\n' "$DIRVANA_STATE"; or echo 'STATE=<unset>'`

// parseCheck reads what posixCheck or fishCheck printed
func parseCheck(out string) map[string]string {
	values := make(map[string]string)
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		name, value, _ := strings.Cut(line, "=")
		values[name] = value
	}
	return values
}

// TestExport_LeavingAProjectRestoresTheShell runs what export generates in
// real shells: entering a project and leaving it gives the shell back as it
// was, the user's own value of a variable the project overrode included.
func TestExport_LeavingAProjectRestoresTheShell(t *testing.T) {
	const userEditor = `it's a \ "tricky" value`

	for _, sh := range []string{shell.Bash, shell.Zsh, shell.Fish} {
		t.Run(sh, func(t *testing.T) {
			check := posixCheck
			if sh == shell.Fish {
				check = fishCheck
			}
			env := newTestEnv(t)
			env.writeConfig(t, "aliases:\n  ll: ls -la\nfunctions:\n  greet: echo hello\nenv:\n  EDITOR: project-editor\n  PROJECT_VAR: project\n")
			env.allow(t)
			project, err := os.Getwd()
			require.NoError(t, err)

			// The shell the hook runs export from, before the project
			t.Setenv("DIRVANA_SHELL", sh)
			t.Setenv("EDITOR", userEditor)
			t.Setenv(shell.StateVar, "")
			t.Setenv("PROJECT_VAR", "")
			require.NoError(t, os.Unsetenv("PROJECT_VAR"))
			require.NoError(t, os.Unsetenv(shell.StateVar))
			userEnv := map[string]string{"EDITOR": userEditor}

			enter := captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
			inside := parseCheck(runExportedCode(t, sh, userEnv, []string{enter}, check))
			assert.Equal(t, "defined", inside["ll"])
			assert.Equal(t, "defined", inside["greet"])
			assert.Equal(t, "project-editor", inside["EDITOR"])
			assert.Equal(t, "project", inside["PROJECT_VAR"])
			require.NotEqual(t, "<unset>", inside["STATE"])

			// The next export sees the environment the project left
			t.Setenv(shell.StateVar, inside["STATE"])
			t.Setenv("EDITOR", inside["EDITOR"])
			t.Setenv("PROJECT_VAR", inside["PROJECT_VAR"])
			chdir(t, env.Root)
			leave := captureStdout(t, func() { require.NoError(t, Export(env.exportParams(project))) })

			// Back to the environment from before the project
			require.NoError(t, os.Unsetenv(shell.StateVar))
			require.NoError(t, os.Unsetenv("PROJECT_VAR"))
			after := parseCheck(runExportedCode(t, sh, userEnv, []string{enter, leave}, check))
			state, err := shell.ParseState(after["STATE"])
			require.NoError(t, err)
			assert.True(t, state.Recorded() && state.Empty(), "an empty state is left, not none")
			delete(after, "STATE")
			assert.Equal(t, map[string]string{
				"ll":          "absent",
				"greet":       "absent",
				"EDITOR":      userEditor,
				"PROJECT_VAR": "<unset>",
			}, after)
		})
	}
}
