package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Whatever a cloned project holds, looking at it does not let it drive the
// terminal
func TestOutput_NoRawEscapes(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "dirvana")
	out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput()
	require.NoError(t, err, string(out))

	for name, content := range map[string]string{
		"valid":   `{"env": {"X": "\u001b[2J"}, "aliases": {"ls": "\u001b[2J"}}`,
		"invalid": `{"aliases": {"\u001b[2J": 1}, "functions": {"\u001b[2J": []}}`,
		"broken":  "aliases: {\"\x1b[2J\u200b\": [",
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "p\x1b[2J")
			require.NoError(t, os.Mkdir(dir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".dirvana.yml"), []byte(content), 0o600))
			home := t.TempDir()
			for _, args := range [][]string{
				{"validate"}, {"allow"}, {"allow"}, {"list"}, {"status", "--plain"}, {"export"}, {"exec", "ls"}, {"revoke"}, {"revoke"},
			} {
				cmd := exec.Command(bin, args...)
				cmd.Dir = dir
				cmd.Env = []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "NO_COLOR=1", "DIRVANA_SHELL=bash", "DIRVANA_TEST_MODE=1"}
				if args[0] == "export" {
					// Its output is for the shell
					var stderr strings.Builder
					cmd.Stderr = &stderr
					_ = cmd.Run()
					assert.NotContains(t, stderr.String(), "\x1b", args)
					continue
				}
				out, _ := cmd.CombinedOutput()
				assert.NotContains(t, string(out), "\x1b", args)
			}
		})
	}
}
