package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTerminal drives the installed hook in interactive shells, through the
// pseudo-terminal script(1) gives them, where it runs and Ctrl-C works
func TestTerminal(t *testing.T) {
	if _, err := exec.LookPath("script"); err != nil || runtime.GOOS != "linux" {
		t.Skip("needs the script command of Linux")
	}
	for sh, rc := range map[string]string{"bash": ".bashrc", "zsh": ".zshrc", "fish": ".config/fish/config.fish"} {
		t.Run(sh, func(t *testing.T) {
			t.Parallel()
			if _, err := exec.LookPath(sh); err != nil {
				t.Skipf("%s is not installed", sh)
			}
			home, err := filepath.EvalSymlinks(t.TempDir())
			require.NoError(t, err)
			at := func(path string) string { return filepath.Join(home, path) }
			write := func(path, content string) {
				require.NoError(t, os.MkdirAll(filepath.Dir(at(path)), 0o755))
				require.NoError(t, os.WriteFile(at(path), []byte(content), 0o644))
			}
			bin := at("dirvana")
			out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput()
			require.NoError(t, err, string(out))
			env := []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "TERM=dumb", "SHELL=/bin/sh", "fish_features=no-query-term"}
			run := func(args ...string) {
				cmd := exec.Command(bin, args...)
				cmd.Env = env
				out, err := cmd.CombinedOutput()
				require.NoError(t, err, string(out))
			}
			write("p/.dirvana.yml", "env: {WHERE: project}\n")
			write("hang/.dirvana.yml", `env: {SLOW: {sh: "echo x >> ~/started; sleep 100"}}`)
			write(rc, "")
			// Unless it is there, fish starts filling it in the background
			require.NoError(t, os.MkdirAll(at(".local/share/fish/generated_completions"), 0o755))
			run("setup", "--shell", sh)
			run("allow", "--auto-approve-shell", at("p"))
			run("allow", "--auto-approve-shell", at("hang"))

			var screen bytes.Buffer
			cmd := exec.Command("script", "-qec", sh+" -i", "/dev/null")
			cmd.Env, cmd.Dir, cmd.Stdout = env, home, &screen
			keys, err := cmd.StdinPipe()
			require.NoError(t, err)
			require.NoError(t, cmd.Start())
			t.Cleanup(func() { _ = cmd.Process.Kill() })
			press := func(text string) {
				_, err := io.WriteString(keys, text)
				require.NoError(t, err)
			}
			// told runs a command writing to a file, and returns what it wrote.
			// Typed again while nothing comes: Ctrl-C drops what follows it.
			told := func(name, command string) string {
				for range 40 {
					press(command + " >~/" + name + ".new; command mv -f ~/" + name + ".new ~/" + name + "\n")
					for range 10 {
						time.Sleep(50 * time.Millisecond)
						if got, err := os.ReadFile(at(name)); err == nil {
							return string(got)
						}
					}
				}
				require.Fail(t, "the shell does not answer", name)
				return ""
			}

			if sh == "fish" {
				press("function away; cd ~/p; end\n")
			} else {
				assert.Equal(t, "0\n", told("status", "echo $?"), "a new shell shows no failure")
				press("away() { cd ~/p; }\n")
			}
			press("away </dev/null\n")
			assert.Equal(t, "project\n", told("away", "echo $WHERE"), "loaded without a terminal on stdin")

			press("cd ~/hang\n")
			require.Eventually(t, func() bool {
				_, err := os.Stat(at("started"))
				return err == nil
			}, 20*time.Second, 20*time.Millisecond)
			press("\x03")
			assert.Equal(t, "\n", told("interrupted", "echo $WHERE"), "Ctrl-C gives the shell back")
			started, err := os.ReadFile(at("started"))
			require.NoError(t, err)
			assert.Equal(t, "x\n", string(started), "the command is not run again at the next prompt")

			require.NoError(t, os.Remove(bin))
			press("cd ~\n")
			told("removed", "echo")
			press("exit\n")
			_ = cmd.Wait() // the status is that of the last command
			assert.NotContains(t, screen.String(), "nknown command", "no error once dirvana is gone")
		})
	}
}
