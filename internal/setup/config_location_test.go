package setup

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetRCFilePath_ZshFollowsZDOTDIR(t *testing.T) {
	home := testHome(t)
	zdotdir := filepath.Join(home, ".config", "zsh")
	t.Setenv("ZDOTDIR", zdotdir)

	rcFile, err := GetRCFilePath("zsh")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(zdotdir, ".zshrc"), rcFile)
}

func TestGetRCFilePath_FishFollowsXDGConfigHome(t *testing.T) {
	home := testHome(t)
	configHome := filepath.Join(home, "xdg")
	t.Setenv("XDG_CONFIG_HOME", configHome)

	rcFile, err := GetRCFilePath("fish")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(configHome, "fish", "config.fish"), rcFile)
}

// TestDropIn_ZshLivesNextToZDOTDIRRC: a .zshrc in $ZDOTDIR loads the drop-in
// directory beside it, not one in the home directory.
func TestDropIn_ZshLivesNextToZDOTDIRRC(t *testing.T) {
	home := testHome(t)
	zdotdir := filepath.Join(home, ".config", "zsh")
	t.Setenv("ZDOTDIR", zdotdir)
	require.NoError(t, os.MkdirAll(zdotdir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(zdotdir, ".zshrc"),
		[]byte("for f in $ZDOTDIR/.zshrc.d/*.sh; do source $f; done\n"), 0o644))

	_, err := InstallHook("zsh")
	require.NoError(t, err)

	assert.FileExists(t, filepath.Join(zdotdir, ".zshrc.d", "dirvana.sh"))
	assert.NoDirExists(t, filepath.Join(home, ".zshrc.d"))
}

func TestExternalHook_LivesUnderXDGConfigHome(t *testing.T) {
	home := testHome(t)
	configHome := filepath.Join(home, "xdg")
	t.Setenv("XDG_CONFIG_HOME", configHome)

	_, err := InstallHook("bash")
	require.NoError(t, err)

	hookPath := filepath.Join(configHome, "dirvana", "hook-bash.sh")
	assert.FileExists(t, hookPath)
	data, err := os.ReadFile(filepath.Join(home, ".bashrc"))
	require.NoError(t, err)
	assert.Contains(t, string(data), hookPath)
}

// TestInstallHook_MovesHookInstalledBeforeXDG: releases that ignored
// $XDG_CONFIG_HOME put the hook under ~/.config/dirvana, where it still runs.
// It must read as installed, and setup must replace it rather than add a
// second one.
func TestInstallHook_MovesHookInstalledBeforeXDG(t *testing.T) {
	home := testHome(t)
	rcFile := filepath.Join(home, ".bashrc")
	require.NoError(t, os.WriteFile(rcFile, []byte("# my bashrc\n"), 0o644))
	_, err := InstallHook("bash")
	require.NoError(t, err)
	previousHook := filepath.Join(home, ".config", "dirvana", "hook-bash.sh")
	require.FileExists(t, previousHook)

	configHome := filepath.Join(home, "xdg")
	t.Setenv("XDG_CONFIG_HOME", configHome)

	state, err := InspectHook("bash")
	require.NoError(t, err)
	assert.True(t, state.Installed)
	assert.Equal(t, previousHook, state.File)

	_, err = InstallHook("bash")
	require.NoError(t, err)

	hookPath := filepath.Join(configHome, "dirvana", "hook-bash.sh")
	assert.FileExists(t, hookPath)
	assert.NoFileExists(t, previousHook)
	data, err := os.ReadFile(rcFile)
	require.NoError(t, err)
	assert.Contains(t, string(data), hookPath)
	assert.NotContains(t, string(data), previousHook)
}

// TestInstalledHook_LoadsInRealShell starts each shell interactively with the
// configuration setup wrote, relocated the way users relocate it, and checks
// the shell itself ended up defining the hook.
func TestInstalledHook_LoadsInRealShell(t *testing.T) {
	tests := []struct {
		shell, env, dir string
		check           string
	}{
		{"zsh", "ZDOTDIR", ".config/zsh", "whence -w __dirvana_hook"},
		{"fish", "XDG_CONFIG_HOME", "xdg", "functions -q __dirvana_hook; and echo __dirvana_hook: function"},
	}
	for _, tt := range tests {
		t.Run(tt.shell+" with "+tt.env, func(t *testing.T) {
			bin, err := exec.LookPath(tt.shell)
			if err != nil {
				t.Skipf("%s is not installed", tt.shell)
			}
			home := testHome(t)
			dir := filepath.Join(home, tt.dir)
			require.NoError(t, os.MkdirAll(dir, 0o755))
			t.Setenv(tt.env, dir)

			_, err = InstallHook(tt.shell)
			require.NoError(t, err)

			cmd := exec.Command(bin, "-i", "-c", tt.check)
			cmd.Dir = home
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "output:\n%s", out)
			assert.Contains(t, string(out), "__dirvana_hook: function")
		})
	}
}
