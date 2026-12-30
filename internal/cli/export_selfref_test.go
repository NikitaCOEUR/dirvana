package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NikitaCOEUR/dirvana/internal/shell"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestExport_SelfReferencingEnvDoesNotGrow moves around a project whose
// variables extend their own value. Export runs in this process with the
// environment the real shell had after the previous code, as under the hook.
func TestExport_SelfReferencingEnvDoesNotGrow(t *testing.T) {
	names := []string{"MYPATH", "TPL", "PLAIN", "DIRVANA_GIVEN_MYPATH", "DIRVANA_GIVEN_TPL", "DIRVANA_GIVEN_PLAIN", shell.StateVar}

	for _, sh := range []string{shell.Bash, shell.Zsh, shell.Fish} {
		t.Run(sh, func(t *testing.T) {
			bin, err := exec.LookPath(sh)
			if err != nil {
				t.Skipf("%s is not installed", sh)
			}
			env := newTestEnv(t)
			env.writeConfig(t, "env:\n  MYPATH:\n    sh: echo \"/proj:$MYPATH\"\n  TPL: '/x:{{ env \"TPL\" }}'\n  PLAIN: value\n")
			env.allow(t)
			project, err := os.Getwd()
			require.NoError(t, err)
			params := env.exportParams("")
			authMgr, err := initializeComponents(params.CachePath, params.AuthPath)
			require.NoError(t, err)
			require.NoError(t, authMgr.auth.ApproveShellCommands(project, map[string]string{"MYPATH": `echo "/proj:$MYPATH"`}))
			sub := filepath.Join(project, "sub")
			require.NoError(t, os.Mkdir(sub, 0o755))

			t.Setenv("DIRVANA_SHELL", sh)
			for _, name := range names {
				t.Setenv(name, "")
				require.NoError(t, os.Unsetenv(name))
			}
			require.NoError(t, os.Setenv("MYPATH", "/user"))

			// cd runs export in dir and gives this process what the shell
			// then exports; between is what the user types afterwards
			cd := func(dir, between string) {
				t.Helper()
				chdir(t, dir)
				before := os.Environ()
				code := captureStdout(t, func() { require.NoError(t, Export(params)) })
				args := []string{"--no-config", "-c"}
				if sh != shell.Fish {
					args = []string{"-c"}
				}
				cmd := exec.Command(bin, append(args, code+"\n"+between+"\nenv")...)
				cmd.Env = append(before, "XDG_CONFIG_HOME="+t.TempDir(), "XDG_DATA_HOME="+t.TempDir())
				out, err := cmd.Output()
				require.NoError(t, err)
				for _, name := range names {
					require.NoError(t, os.Unsetenv(name))
				}
				for _, line := range strings.Split(string(out), "\n") {
					for _, name := range names {
						if value, ok := strings.CutPrefix(line, name+"="); ok {
							require.NoError(t, os.Setenv(name, value))
						}
					}
				}
			}

			for i, dir := range []string{project, sub, project, sub} {
				cd(dir, "")
				assert.Equal(t, "/proj:/user", os.Getenv("MYPATH"), "cd %d", i)
				assert.Equal(t, "/x:", os.Getenv("TPL"), "cd %d", i)
			}
			_, recorded := os.LookupEnv("DIRVANA_GIVEN_PLAIN")
			assert.False(t, recorded, "only self-referencing variables are recorded")

			// What the user changed since is not undone
			set := "export MYPATH=/venv:$MYPATH"
			if sh == shell.Fish {
				set = `set -gx MYPATH "/venv:$MYPATH"`
			}
			cd(project, set)
			cd(sub, "")
			for i, dir := range []string{project, sub, project} {
				assert.Equal(t, "/proj:/venv:/user", os.Getenv("MYPATH"), "cd %d", i)
				cd(dir, "")
			}

			// Nor when leaving: only what dirvana added goes
			cd(env.Root, "")
			assert.Equal(t, "/venv:/user", os.Getenv("MYPATH"))
			for _, name := range []string{"TPL", "PLAIN", "DIRVANA_GIVEN_MYPATH", "DIRVANA_GIVEN_TPL"} {
				_, set := os.LookupEnv(name)
				assert.False(t, set, fmt.Sprintf("%s is gone", name))
			}
		})
	}
}
