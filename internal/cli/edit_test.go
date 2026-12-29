package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/stretchr/testify/require"
)

func TestEdit_CreatesConfigIfNotExists(t *testing.T) {
	tmpDir := t.TempDir()

	// Change to temp dir
	originalWd, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(originalWd) }()

	err = os.Chdir(tmpDir)
	require.NoError(t, err)

	// Set a valid editor that just exits (for testing)
	t.Setenv("EDITOR", "true")

	// Run edit - should create config
	err = Edit(false)
	require.NoError(t, err)

	// Verify config was created
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	_, err = os.Stat(configPath)
	require.NoError(t, err)

	// Verify content is valid
	loader := config.New()
	cfg, err := loader.Load(configPath)
	require.NoError(t, err)
	require.NotNil(t, cfg)
}

func TestEdit_VisualTakesPrecedenceOverEditor(t *testing.T) {
	tmpDir := t.TempDir()

	originalWd, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(originalWd) }()
	require.NoError(t, os.Chdir(tmpDir))

	// POSIX convention: VISUAL wins over EDITOR. 'false' exits non-zero,
	// so Edit would fail if EDITOR were picked.
	t.Setenv("VISUAL", "true")
	t.Setenv("EDITOR", "false")

	require.NoError(t, Edit(false))
}

func TestEdit_OpensExistingConfig(t *testing.T) {
	tmpDir := t.TempDir()

	// Change to temp dir
	originalWd, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(originalWd) }()

	err = os.Chdir(tmpDir)
	require.NoError(t, err)

	// Create existing config
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte(testAliasConfig), 0o644))

	// Set a valid editor that just exits (for testing)
	t.Setenv("EDITOR", "true")

	// Run edit - should open existing config
	err = Edit(false)
	require.NoError(t, err)

	// Verify config still exists and wasn't overwritten
	data, err := os.ReadFile(configPath)
	require.NoError(t, err)
	require.Contains(t, string(data), "test: echo test")
}

func TestEdit_NoEditorAvailable(t *testing.T) {
	tmpDir := t.TempDir()

	// Change to temp dir
	originalWd, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(originalWd) }()

	err = os.Chdir(tmpDir)
	require.NoError(t, err)

	// Unset all editor vars and use empty PATH
	t.Setenv("EDITOR", "")
	t.Setenv("VISUAL", "")
	t.Setenv("PATH", "")

	// Run edit - should fail with no editor
	err = Edit(false)
	require.Error(t, err)
	require.Contains(t, err.Error(), "no editor found")
}

func TestEdit_Global_CreatesConfigIfNotExists(t *testing.T) {
	// Override XDG_CONFIG_HOME to use temp dir
	tmpDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpDir)

	// Set a valid editor that just exits (for testing)
	t.Setenv("EDITOR", "true")

	// Run edit with global flag - should create global config
	err := Edit(true)
	require.NoError(t, err)

	// Verify global config was created
	globalConfigPath := filepath.Join(tmpDir, "dirvana", "global.yml")
	_, err = os.Stat(globalConfigPath)
	require.NoError(t, err)

	// Verify content is valid
	loader := config.New()
	cfg, err := loader.Load(globalConfigPath)
	require.NoError(t, err)
	require.NotNil(t, cfg)
}

func TestEdit_Global_OpensExistingConfig(t *testing.T) {
	// Override XDG_CONFIG_HOME to use temp dir
	tmpDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpDir)

	// Create global config directory and file
	globalConfigDir := filepath.Join(tmpDir, "dirvana")
	err := os.MkdirAll(globalConfigDir, 0o755)
	require.NoError(t, err)

	globalConfigPath := filepath.Join(globalConfigDir, "global.yml")
	testConfig := `aliases:
  test: echo test`
	require.NoError(t, os.WriteFile(globalConfigPath, []byte(testConfig), 0o644))

	// Set a valid editor that just exits (for testing)
	t.Setenv("EDITOR", "true")

	// Run edit with global flag - should open existing config
	err = Edit(true)
	require.NoError(t, err)

	// Verify config still exists and wasn't overwritten
	data, err := os.ReadFile(globalConfigPath)
	require.NoError(t, err)
	require.Contains(t, string(data), "test: echo test")
}

func TestEdit_Global_NoEditorAvailable(t *testing.T) {
	// Override XDG_CONFIG_HOME to use temp dir
	tmpDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpDir)

	// Unset all editor vars and use empty PATH
	t.Setenv("EDITOR", "")
	t.Setenv("VISUAL", "")
	t.Setenv("PATH", "")

	// Run edit with global flag - should fail with no editor
	err := Edit(true)
	require.Error(t, err)
	require.Contains(t, err.Error(), "no editor found")
}

func TestEditorCommand(t *testing.T) {
	dir := t.TempDir()
	editor := filepath.Join(dir, "my editor")
	require.NoError(t, os.WriteFile(editor, []byte("#!/bin/sh\nprintf '[%s]' \"$@\"\n"), 0o755))

	out, err := editorCommand(editor, "a b").Output()
	require.NoError(t, err)
	require.Equal(t, "[a b]", string(out), "a path with a space is one program")

	out, err = editorCommand("printf '[%s]' --wait", "a b").Output()
	require.NoError(t, err)
	require.Equal(t, "[--wait][a b]", string(out), "options are split off")
}
