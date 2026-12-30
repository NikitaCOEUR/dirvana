package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSession_Prepend walks a real shell through projects adding entries to
// lists the user changes meanwhile
func TestSession_Prepend(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "dirvana")
	out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput()
	require.NoError(t, err, string(out))

	for sh, steps := range hookSteps {
		t.Run(sh, func(t *testing.T) {
			t.Parallel()
			shell, err := exec.LookPath(sh)
			if err != nil {
				t.Skipf("%s is not installed", sh)
			}
			root, err := filepath.EvalSymlinks(t.TempDir())
			require.NoError(t, err)
			env := []string{
				"HOME=" + root + "/home", "PATH=" + os.Getenv("PATH"), "DV=" + bin, "ROOT=" + root,
				"DIRVANA_SHELL=" + sh, "LIST=/user:/a/bin2", "SET=/mine",
			}
			for _, project := range [][2]string{ // a parent is allowed before its child
				{"home", ""},
				{"a/sub", ""},
				{"a", "env: {LIST: {prepend: [bin, lib]}, NEW: {prepend: [n]}, SET: {sh: echo /sh}, PATH: {prepend: [tools]}}\nfunctions: {fn: 'tool; hi \"$1\"; return 4'}\naliases: {hi: echo hi}\n"},
				{"a/child", "env: {LIST: {prepend: [bin]}, SET: {prepend: [s]}}\n"},
				{"b", "env: {LIST: /only}\n"},
			} {
				dir, config := project[0], project[1]
				if sh == "fish" {
					config = strings.ReplaceAll(config, "$1", "$argv")
				}
				dir = filepath.Join(root, dir)
				require.NoError(t, os.MkdirAll(dir, 0o755))
				if config == "" {
					continue
				}
				require.NoError(t, os.WriteFile(filepath.Join(dir, ".dirvana.yml"), []byte(config), 0o644))
				cmd := exec.Command(bin, "allow", "--auto-approve-shell", dir)
				cmd.Env = env
				out, err := cmd.CombinedOutput()
				require.NoError(t, err, string(out))
			}
			require.NoError(t, os.MkdirAll(filepath.Join(root, "a/tools"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(root, "a/tools/tool"), []byte("#!/bin/sh\necho tool ran\n"), 0o755))

			show := `s() { echo "$1 $LIST new=${NEW-none} set=$SET"; }`
			activate, deactivate, call := `OLD="$LIST"; export LIST="/venv:$LIST"`, `export LIST="$OLD"`, `fn "a b"; echo "status $?"`
			if sh == "fish" {
				show = "function s; set -l new none; set -q NEW; and set new $NEW; echo \"$argv[1] $LIST new=$new set=$SET\"; end"
				activate, deactivate, call = `set OLD "$LIST"; set -gx LIST "/venv:$LIST"`, `set -gx LIST "$OLD"`, `fn "a b"; echo "status $status"`
			}
			script := steps + show + "\n" + strings.Join([]string{
				`go "$ROOT/a"`, "s load", call,
				activate, `go "$ROOT/a/sub"`, "s sub",
				`go "$ROOT/a/child"`, "s child", deactivate, "s off",
				`go "$ROOT/a"`, "s back", activate,
				`go "$ROOT"`, "s left",
				`go "$ROOT/b"`, "s b",
				`go "$ROOT/a"`, "s direct",
				`go /`, "s out",
			}, "\n") + "\ntrue\n"
			path := filepath.Join(root, "home/script")
			require.NoError(t, os.WriteFile(path, []byte(script), 0o644))

			args := map[string][]string{"bash": {"--norc", "--noprofile"}, "zsh": {"-f"}, "fish": {"--no-config"}}[sh]
			cmd := exec.Command(shell, append(args, path)...)
			cmd.Env = env
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			got, err := cmd.Output()
			require.NoError(t, err, string(got))

			const user, a = "/user:/a/bin2", "/a/bin:/a/lib:"
			want := "load " + a + user + " new=/a/n set=/sh\n" +
				"tool ran\nhi a b\nstatus 4\n" +
				"sub /venv:" + a + user + " new=/a/n set=/sh\n" +
				"child /a/child/bin:" + a + "/venv:" + user + " new=/a/n set=/a/child/s:/sh\n" +
				// What the user puts back holds the entries once, as before
				"off " + a + user + " new=/a/n set=/a/child/s:/sh\n" +
				"back " + a + user + " new=/a/n set=/sh\n" +
				"left /venv:" + user + " new=none set=/mine\n" +
				"b /only new=none set=/mine\n" +
				"direct " + a + "/venv:" + user + " new=/a/n set=/sh\n" +
				"out /venv:" + user + " new=none set=/mine\n"
			assert.Equal(t, want, strings.ReplaceAll(string(got), root, ""))
		})
	}
}
