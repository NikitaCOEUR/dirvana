package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

// run runs a command with a home of its own and returns what it prints
func run(t *testing.T, cmd *cli.Command, args ...string) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	require.NoError(t, err)
	stdout := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = stdout }()

	out := make(chan string)
	go func() {
		data, _ := io.ReadAll(r)
		out <- string(data)
	}()
	runErr := cmd.Run(context.Background(), append([]string{cmd.Name}, args...))
	require.NoError(t, w.Close())
	return <-out, runErr
}

func zshHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	// The argument wins over the shell dirvana would pick
	t.Setenv("DIRVANA_SHELL", "bash")
	return home
}

func TestSetupCmd_TakesTheShellAsArgument(t *testing.T) {
	home := zshHome(t)

	out, err := run(t, newSetupCmd(), "zsh")
	require.NoError(t, err)
	assert.Contains(t, out, "source "+filepath.Join(home, ".zshrc"))
	content, err := os.ReadFile(filepath.Join(home, ".zshrc"))
	require.NoError(t, err)
	assert.Contains(t, string(content), "dirvana")
	assert.NoFileExists(t, filepath.Join(home, ".bashrc"))

	out, err = run(t, newSetupCmd(), "--uninstall", "zsh")
	require.NoError(t, err)
	assert.NotContains(t, out, "To activate")
	content, err = os.ReadFile(filepath.Join(home, ".zshrc"))
	require.NoError(t, err)
	assert.NotContains(t, string(content), "dirvana")
}

func TestHookCmd_NamesTheFileTheShellReads(t *testing.T) {
	home := zshHome(t)

	out, err := run(t, newHookCmd(), "zsh")
	require.NoError(t, err)
	assert.Contains(t, out, "# Add this to "+filepath.Join(home, ".zshrc"))
	assert.Contains(t, out, "add-zsh-hook")

	out, err = run(t, newHookCmd())
	require.NoError(t, err)
	assert.Contains(t, out, ".bashrc", "DIRVANA_SHELL decides without an argument")
}

func TestSetupAndHookCmd_UnknownShell(t *testing.T) {
	zshHome(t)
	_, err := run(t, newSetupCmd(), "tcsh")
	require.Error(t, err)
	_, err = run(t, newHookCmd(), "tcsh")
	require.Error(t, err)
}
