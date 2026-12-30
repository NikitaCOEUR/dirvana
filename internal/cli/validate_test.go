package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validAliasConfig = `aliases:
  ll: ls -la
`

func TestValidate_ValidConfig(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	content := `aliases:
  ll: ls -la
functions:
  greet: echo hello
`
	require.NoError(t, os.WriteFile(configPath, []byte(content), 0o644))

	err := Validate(configPath)
	require.NoError(t, err)
}

func TestValidate_InvalidConfig(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	content := `aliases:
  test: echo test
  empty: ""
`
	require.NoError(t, os.WriteFile(configPath, []byte(content), 0o644))

	out := captureStdout(t, func() {
		assert.ErrorContains(t, Validate(configPath), "validation failed")
	})
	assert.Equal(t, "Validating: "+configPath+"\n\n❌ Configuration has errors:\n"+
		"1. [aliases/empty] Alias command is empty\n\nFound 1 error(s)\n", out)
}

func TestValidate_AutoDetect(t *testing.T) {
	tmpDir := t.TempDir()

	// Change to temp dir
	originalWd, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(originalWd) }()

	err = os.Chdir(tmpDir)
	require.NoError(t, err)

	// Create config
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte(validAliasConfig), 0o644))

	// Should auto-detect config in current dir
	err = Validate("")
	require.NoError(t, err)
}

func TestValidate_NoConfigFound(t *testing.T) {
	tmpDir := t.TempDir()

	// Change to temp dir
	originalWd, err := os.Getwd()
	require.NoError(t, err)
	defer func() { _ = os.Chdir(originalWd) }()

	err = os.Chdir(tmpDir)
	require.NoError(t, err)

	// No config file
	err = Validate("")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no config file found")
}

func TestValidate_FileNotExist(t *testing.T) {
	err := Validate("/nonexistent/path/.dirvana.yml")
	require.Error(t, err)
}

func TestValidate_ReportsUnusableWhen(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".dirvana.yml")
	require.NoError(t, os.WriteFile(path, []byte("aliases:\n  a:\n    command: x\n    when: {file: f, all: [{var: V}]}\n"), 0o600))
	require.Error(t, Validate(path))
}
