package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidate_ValidConfig(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	content := `aliases:
  ll: ls -la
  gs: git status
functions:
  greet: echo "Hello, $1!"
env:
  PROJECT_NAME: myproject
  GIT_BRANCH:
    sh: git branch --show-current
`
	require.NoError(t, os.WriteFile(configPath, []byte(content), 0o644))

	result, err := Validate(configPath)
	require.NoError(t, err)
	assert.True(t, result.Valid)
	assert.Len(t, result.Errors, 0)
}

func TestValidate_FileNotFound(t *testing.T) {
	_, err := Validate("/nonexistent/path/.dirvana.yml")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "config file not found")
}

func TestValidate_InvalidSyntax(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	content := `aliases:
  ll: ls -la
  invalid yaml here [[[
`
	require.NoError(t, os.WriteFile(configPath, []byte(content), 0o644))

	result, err := Validate(configPath)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	assert.Greater(t, len(result.Errors), 0)
	assert.Equal(t, "syntax", result.Errors[0].Field)
}

func TestValidate_NameConflict(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	content := `aliases:
  test: echo alias
functions:
  test: echo function
`
	require.NoError(t, os.WriteFile(configPath, []byte(content), 0o644))

	result, err := Validate(configPath)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	assert.Greater(t, len(result.Errors), 0)
	assert.Contains(t, result.Errors[0].Message, "Name conflict")
	assert.Contains(t, result.Errors[0].Message, "test")
}

func TestValidate_EmptyAlias(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	content := `aliases:
  ll: ls -la
  empty: ""
`
	require.NoError(t, os.WriteFile(configPath, []byte(content), 0o644))

	result, err := Validate(configPath)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	assert.Greater(t, len(result.Errors), 0)
	assert.Contains(t, result.Errors[0].Message, "Alias command is empty")
}

func TestValidate_EmptyFunction(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	content := `functions:
  greet: echo hello
  empty: ""
`
	require.NoError(t, os.WriteFile(configPath, []byte(content), 0o644))

	result, err := Validate(configPath)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	assert.Greater(t, len(result.Errors), 0)
	assert.Contains(t, result.Errors[0].Message, "Function body is empty")
}

func TestValidate_EmptyShellCommand(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	content := `env:
  VAR1: static
  VAR2:
    sh: ""
`
	require.NoError(t, os.WriteFile(configPath, []byte(content), 0o644))

	result, err := Validate(configPath)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	assert.Greater(t, len(result.Errors), 0)
	assert.Contains(t, result.Errors[0].Message, "Shell command is empty")
}

// The export runs a command of several lines, so validate accepts it
func TestValidate_MultilineShellCommand(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte("env:\n  VAR:\n    sh: |\n      line1\n      line2\n"), 0o644))

	result, err := Validate(configPath)
	require.NoError(t, err)
	assert.True(t, result.Valid, "%v", result.Errors)
}

// A folded block scalar (sh: >) ends with a newline; that is still a
// one-line command.
func TestValidate_FoldedShellCommand(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	content := `env:
  REV:
    sh: >
      git rev-parse
      --short HEAD
`
	require.NoError(t, os.WriteFile(configPath, []byte(content), 0o644))

	result, err := Validate(configPath)
	require.NoError(t, err)
	assert.True(t, result.Valid, "%v", result.Errors)
}

func TestValidate_MultipleErrors(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	content := `aliases:
  test: echo test
  empty: ""
functions:
  test: echo function
env:
  VAR:
    sh: ""
`
	require.NoError(t, os.WriteFile(configPath, []byte(content), 0o644))

	result, err := Validate(configPath)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	// Should have at least 3 errors: name conflict, empty alias, empty shell command
	assert.GreaterOrEqual(t, len(result.Errors), 3)
}

// An unquoted TOML decimal has already lost its spelling (1.20 parses as
// 1.2), so it cannot become the string the user meant. YAML keeps it as
// written (see TestLoad_YAMLEnvKeepsUnquotedValuesAsWritten).
func TestValidate_DecimalEnvValue(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), ".dirvana.toml")
	content := "[env]\nGO_VERSION = 1.20\nPORT = 8080\n\n[env.OTHER]\nvalue = 2.5\n"
	require.NoError(t, os.WriteFile(configPath, []byte(content), 0o644))

	result, err := Validate(configPath)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	require.Len(t, result.Errors, 2)
	fields := []string{result.Errors[0].Field, result.Errors[1].Field}
	assert.ElementsMatch(t, []string{"env/GO_VERSION", "env/OTHER"}, fields)
	for _, e := range result.Errors {
		assert.Contains(t, e.Message, "quote")
	}
}

func TestValidate_SaysWhatANameCanBe(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte("aliases: {'a b': x}\nenv: {A-B: x}\n"), 0o644))

	result, err := Validate(configPath)
	require.NoError(t, err)
	require.Len(t, result.Errors, 2)
	for _, problem := range result.Errors {
		if strings.HasPrefix(problem.Field, "env") {
			assert.Contains(t, problem.Message, "is not a variable name")
		} else {
			assert.Contains(t, problem.Message, "cannot be a command name")
		}
	}
}
