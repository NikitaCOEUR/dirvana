package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// FuzzInstallHook installs the hook in any rc file, and takes it out again
func FuzzInstallHook(f *testing.F) {
	for _, seed := range []string{
		"", "alias a=b", "export A=1\n\n", "if status is-interactive\n    set -g x 1\nend\n", "if status is-interactive; and true\nend",
		"for f in ~/.bashrc.d/*.sh; do . \"$f\"; done\n", "a\r\nb\r\n", "# dirvana\neval \"$(dirvana hook)\"\n", "\n\n\n", "if status is-interactive\n",
	} {
		for shell := range 3 {
			f.Add(seed, byte(shell))
		}
	}
	f.Fuzz(func(t *testing.T, content string, kind byte) {
		shell := []string{"bash", "zsh", "fish"}[kind%3]
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("ZDOTDIR", "")
		t.Setenv("XDG_CONFIG_HOME", "")
		rc, err := GetRCFilePath(shell)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(rc), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(rc, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		read := func() string {
			data, err := os.ReadFile(rc)
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}

		if _, err := InstallHook(shell); err != nil {
			t.Fatal(err)
		}
		installed := read()
		if state, err := InspectHook(shell); err != nil || !state.Installed {
			t.Fatalf("installed, yet not found (%v) in %q", err, installed)
		}
		if _, err := InstallHook(shell); err != nil {
			t.Fatal(err)
		}
		if twice := read(); twice != installed {
			t.Fatalf("installed again: %q became %q", installed, twice)
		}
		if strings.Contains(strings.ToLower(content), "dirvana") {
			return // an older hook, which goes away
		}
		if _, err := UninstallHook(shell); err != nil {
			t.Fatal(err)
		}
		// The block added to a config.fish without one is the one fish itself
		// starts everybody with: it stays, and a new install uses it again
		left := strings.TrimSuffix(read(), "if status is-interactive\n    # Commands to run in interactive sessions can go here\nend\n")
		content = strings.TrimSuffix(content, "if status is-interactive\n    # Commands to run in interactive sessions can go here\nend\n")
		if strings.TrimRight(left, "\n") != strings.TrimRight(content, "\n") {
			t.Fatalf("%q became %q", content, left)
		}
	})
}
