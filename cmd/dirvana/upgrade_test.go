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

// TestUpgrade_OpenSession replaces dirvana under a shell that is inside a
// project: the hook, the definitions and the recorded state are those of the
// release, and the new binary has to work with them and undo them.
// DIRVANA_RELEASED is the path of the released binary, see upgrade.yml.
func TestUpgrade_OpenSession(t *testing.T) {
	released := os.Getenv("DIRVANA_RELEASED")
	if released == "" {
		t.Skip("DIRVANA_RELEASED is not set")
	}
	built := filepath.Join(t.TempDir(), "dirvana")
	out, err := exec.Command("go", "build", "-o", built, ".").CombinedOutput()
	require.NoError(t, err, string(out))

	const config = `aliases: {hi: echo hi}
functions: {fn: echo fn}
env:
  MINE: theirs
  NEW: here
  PATH: '{{.DIRVANA_DIR}}/bin:{{ env "PATH" }}'
  LIST: {sh: 'echo "/project:$LIST"'}
`
	for sh := range hookSteps {
		t.Run(sh, func(t *testing.T) {
			if !installed(sh) {
				// Where the release is given, nothing may be left untested
				t.Fatalf("%s is not installed", sh)
			}
			root, err := filepath.EvalSymlinks(t.TempDir())
			require.NoError(t, err)
			for _, dir := range []string{"home", "p/sub", "p/bin", "q", "bin"} {
				require.NoError(t, os.MkdirAll(filepath.Join(root, dir), 0o755))
			}
			copyBinary := func(from, name string) {
				data, err := os.ReadFile(from)
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(filepath.Join(root, "bin", name), data, 0o755))
			}
			copyBinary(released, "dirvana")
			copyBinary(built, "new")
			require.NoError(t, os.WriteFile(filepath.Join(root, "p/.dirvana.yml"), []byte(config), 0o600))
			require.NoError(t, os.WriteFile(filepath.Join(root, "q/.dirvana.yml"), []byte("aliases: {other: echo other}\n"), 0o600))

			dv := filepath.Join(root, "bin/dirvana")
			env := []string{
				"HOME=" + root + "/home", "PATH=" + os.Getenv("PATH"), "R=" + root, "DV=" + dv,
				"MINE=mine", "LIST=/user",
			}
			run := func(args ...string) string {
				cmd := exec.Command(dv, args...)
				cmd.Env = env
				out, err := cmd.Output()
				require.NoError(t, err, "%v", args)
				return string(out)
			}
			run("allow", "--auto-approve-shell", filepath.Join(root, "p"))
			run("allow", filepath.Join(root, "q"))

			hook := run("hook", "--shell", sh)
			withoutTest := strings.NewReplacer(`[[ ! -t 0 ]]`, "false", "not isatty stdin", "false", "not test -t 0", "false").Replace(hook)
			require.NotEqual(t, hook, withoutTest)
			move := map[string]string{
				"bash": "shopt -s expand_aliases\ngo() { cd \"$1\" && __dirvana_hook; }\n",
				"zsh":  "go() { cd \"$1\"; }\n",
				"fish": "function go; cd $argv[1]; end\n",
			}[sh]
			gone := `for n in hi fn other; do type $n >/dev/null 2>&1 && echo "$n is left"; done`
			if sh == "fish" {
				gone = `for n in hi fn other; type -q $n; and echo "$n is left"; end`
			}
			script := withoutTest + "\n" + move + strings.Join([]string{
				`go "$R"`, `env -0 > "$R/before"`,
				`go "$R/p"`, `eval 'hi released'`, `env -0 > "$R/released"`,
				`mv -f "$R/bin/new" "$DV"`,
				`eval 'hi upgraded; fn'`,
				// Commands are approved again by whoever is asked: 0.12.0 recorded
				// approvals in a way that two sets of commands could share
				`"$DV" allow --auto-approve-shell "$R/p" </dev/null >/dev/null 2>&1`,
				`go "$R/p/sub"`, `eval 'hi sub; fn'`, `env -0 > "$R/sub"`,
				`go "$R/q"`, `eval 'other q'`, `env -0 > "$R/other"`,
				`go "$R/p"`, `eval 'hi again; fn'`, `env -0 > "$R/again"`,
				`go "$R"`, gone, `env -0 > "$R/after"`, "true",
			}, "\n") + "\n"
			require.NoError(t, os.WriteFile(filepath.Join(root, "script"), []byte(script), 0o600))
			output := runShell(t, sh, filepath.Join(root, "script"), env)

			var said []string
			for _, line := range strings.Split(output, "\n") {
				// What dirvana tells the user comes along
				if line != "" && !strings.Contains(line, "irvana") {
					said = append(said, line)
				}
			}
			assert.Equal(t, []string{
				"hi released", "hi upgraded", "fn", "hi sub", "fn", "other q", "hi again", "fn",
			}, said, output)

			look := func(name string) map[string]string { return readEnv(t, filepath.Join(root, name)) }
			before := look("before")
			assert.Equal(t, before, look("after"))
			assert.Equal(t, before, look("other"))
			for _, name := range []string{"released", "sub", "again"} {
				inside := look(name)
				assert.Equal(t, "theirs", inside["MINE"], name)
				assert.Equal(t, "here", inside["NEW"], name)
				assert.Equal(t, "/project:/user", inside["LIST"], name)
				// In front of what was there, and once
				assert.Equal(t, filepath.Join(root, "p/bin")+":"+before["PATH"], inside["PATH"], name)
			}
		})
	}
}
