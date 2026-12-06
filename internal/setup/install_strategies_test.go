package setup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const dropInLoop = "for f in ~/.bashrc.d/*.sh; do source \"$f\"; done\n"

// installExternalThenLoadDropIns installs the bash hook while .bashrc loads
// no drop-in directory, which picks the external strategy, then makes
// .bashrc load ~/.bashrc.d. It returns the external hook file and .bashrc.
func installExternalThenLoadDropIns(t *testing.T, home string) (externalHook, rcFile string) {
	t.Helper()
	rcFile = filepath.Join(home, ".bashrc")
	require.NoError(t, os.WriteFile(rcFile, []byte("# my bashrc\n"), 0o644))

	_, err := InstallHook("bash")
	require.NoError(t, err)
	externalHook = filepath.Join(home, ".config", "dirvana", "hook-bash.sh")
	require.FileExists(t, externalHook)

	data, err := os.ReadFile(rcFile)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(rcFile, append(data, dropInLoop...), 0o644))
	return externalHook, rcFile
}

// installBothWays leaves a bash hook installed by both strategies.
func installBothWays(t *testing.T, home string) (externalHook, rcFile string) {
	t.Helper()
	externalHook, rcFile = installExternalThenLoadDropIns(t, home)

	dropIn, err := NewDropInStrategy("bash")
	require.NoError(t, err)
	require.NoError(t, dropIn.Install())
	return externalHook, rcFile
}

// TestInstallHook_RemovesHookOfAnotherStrategy: once .bashrc starts loading
// ~/.bashrc.d, setup picks the drop-in strategy; the external hook installed
// before must go, or it keeps running and survives --uninstall.
func TestInstallHook_RemovesHookOfAnotherStrategy(t *testing.T) {
	home := testHome(t)
	externalHook, rcFile := installExternalThenLoadDropIns(t, home)

	result, err := InstallHook("bash")
	require.NoError(t, err)
	assert.True(t, result.Updated)

	assert.FileExists(t, filepath.Join(home, ".bashrc.d", "dirvana.sh"))
	assert.NoFileExists(t, externalHook)
	data, err := os.ReadFile(rcFile)
	require.NoError(t, err)
	assert.NotContains(t, string(data), externalHook)
	assert.Contains(t, string(data), dropInLoop, "the user's own lines stay")
}

func TestInstallHook_UpToDateStillRemovesHookOfAnotherStrategy(t *testing.T) {
	home := testHome(t)
	externalHook, rcFile := installBothWays(t, home)

	result, err := InstallHook("bash")
	require.NoError(t, err)
	assert.True(t, result.Updated)
	assert.NoFileExists(t, externalHook)
	data, err := os.ReadFile(rcFile)
	require.NoError(t, err)
	assert.NotContains(t, string(data), externalHook)
}

func TestUninstallHook_RemovesEveryStrategy(t *testing.T) {
	home := testHome(t)
	externalHook, rcFile := installBothWays(t, home)

	result, err := UninstallHook("bash")
	require.NoError(t, err)
	assert.True(t, result.Updated)

	assert.NoFileExists(t, filepath.Join(home, ".bashrc.d", "dirvana.sh"))
	assert.NoFileExists(t, externalHook)
	data, err := os.ReadFile(rcFile)
	require.NoError(t, err)
	assert.NotContains(t, string(data), externalHook)

	state, err := InspectHook("bash")
	require.NoError(t, err)
	assert.False(t, state.Installed)
}
