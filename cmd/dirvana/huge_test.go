package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// What a shell exports is given to every program it starts, within a limit:
// past it, no command runs any more, not even the one that would unload.
func TestSession_HugeConfigurationLeavesAUsableShell(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "dirvana")
	out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput()
	require.NoError(t, err, string(out))

	var config strings.Builder
	config.WriteString("aliases:\n")
	for i := range 2000 {
		fmt.Fprintf(&config, "  a-long-alias-name-%d: echo alias %d\n", i, i)
	}
	config.WriteString("functions:\n")
	for i := range 2000 {
		fmt.Fprintf(&config, "  a_long_function_name_%d: echo function %d\n", i, i)
	}
	config.WriteString("env:\n  SHORT: here\n  LONG: " + strings.Repeat("x", 200_000) + "\n")

	for sh, steps := range hookSteps {
		t.Run(sh, func(t *testing.T) {
			t.Parallel()
			shell, err := exec.LookPath(sh)
			if err != nil {
				t.Skipf("%s is not installed", sh)
			}
			root, err := filepath.EvalSymlinks(t.TempDir())
			require.NoError(t, err)
			require.NoError(t, os.MkdirAll(filepath.Join(root, "p", "sub"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(root, "p", ".dirvana.yml"), []byte(config.String()), 0o600))
			env := []string{"HOME=" + root, "PATH=" + os.Getenv("PATH"), "DV=" + bin, "ROOT=" + root, "DIRVANA_SHELL=" + sh}
			allow := exec.Command(bin, "allow", filepath.Join(root, "p"))
			allow.Env = env
			out, err := allow.CombinedOutput()
			require.NoError(t, err, string(out))

			cmd := exec.Command(shell, "-c", steps+`
go "$ROOT/p"
eval 'a-long-alias-name-1999; a_long_function_name_1999'
printenv SHORT
go "$ROOT/p/sub"
go "$ROOT"
printenv SHORT; /bin/echo left
eval 'a_long_function_name_7' 2>/dev/null
/bin/echo end
`)
			cmd.Env = env
			var stderr strings.Builder
			cmd.Stderr = &stderr
			output, err := cmd.Output()
			require.NoError(t, err, stderr.String())
			assert.Equal(t, "alias 1999\nfunction 1999\nhere\nleft\nend\n", string(output), stderr.String())
			assert.Contains(t, stderr.String(), "LONG left out")
		})
	}
}
