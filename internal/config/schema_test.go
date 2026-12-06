package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateWithSchema_ValidYAML(t *testing.T) {
	content := []byte(`
aliases:
  ll: ls -lah
  test: echo test
functions:
  greet: echo "Hello $1"
env:
  PROJECT_NAME: myproject
  GIT_BRANCH:
    sh: git branch --show-current
local_only: false
ignore_global: false
`)

	result, err := ValidateWithSchema("test.yml", content)
	require.NoError(t, err)
	assert.True(t, result.Valid)
	assert.Empty(t, result.Errors)
}

func TestValidateWithSchema_InvalidAliasName(t *testing.T) {
	content := []byte(`
aliases:
  123invalid: bad command
`)

	result, err := ValidateWithSchema("test.yml", content)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	assert.NotEmpty(t, result.Errors)
	assert.Contains(t, result.Errors[0].Message, "123invalid")
}

func TestValidateWithSchema_InvalidEnvVarName(t *testing.T) {
	content := []byte(`
env:
  123BAD: value
`)

	result, err := ValidateWithSchema("test.yml", content)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	assert.NotEmpty(t, result.Errors)
}

func TestValidateWithSchema_InvalidEnvVarShell(t *testing.T) {
	content := []byte(`
env:
  VAR:
    sh: ""
`)

	result, err := ValidateWithSchema("test.yml", content)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	assert.NotEmpty(t, result.Errors)
}

func TestValidateWithSchema_ValidYAMLExtension(t *testing.T) {
	content := []byte(`
aliases:
  ll: ls -lah
`)

	result, err := ValidateWithSchema("test.yaml", content)
	require.NoError(t, err)
	assert.True(t, result.Valid)
	assert.Empty(t, result.Errors)
}

func TestValidateWithSchema_ValidJSON(t *testing.T) {
	content := []byte(`{
  "aliases": {
    "ll": "ls -lah"
  },
  "env": {
    "VAR": "value"
  }
}`)

	result, err := ValidateWithSchema("test.json", content)
	require.NoError(t, err)
	assert.True(t, result.Valid)
	assert.Empty(t, result.Errors)
}

func TestValidateWithSchema_InvalidJSONSyntax(t *testing.T) {
	content := []byte(`{invalid json`)

	result, err := ValidateWithSchema("test.json", content)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	assert.Contains(t, result.Errors[0].Field, "syntax")
}

func TestValidateWithSchema_InvalidYAMLSyntax(t *testing.T) {
	content := []byte(`
aliases:
  - invalid yaml structure
`)

	result, err := ValidateWithSchema("test.yml", content)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	// This YAML is valid syntax but wrong schema - aliases should be an object not array
	assert.NotEmpty(t, result.Errors)
}

func TestValidateWithSchema_UnparsableYAML(t *testing.T) {
	// Genuinely broken syntax, as opposed to a well-formed document that
	// does not match the schema
	content := []byte("aliases:\n  ll: [unterminated\n")

	result, err := ValidateWithSchema("test.yml", content)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	require.Len(t, result.Errors, 1)
	assert.Equal(t, "syntax", result.Errors[0].Field)
	assert.Contains(t, result.Errors[0].Message, "Invalid YAML syntax")
}

func TestValidateWithSchema_ValidTOML(t *testing.T) {
	tmpDir := t.TempDir()
	tomlFile := filepath.Join(tmpDir, "test.toml")

	content := []byte(`
[aliases]
ll = "ls -lah"

[env]
PROJECT = "test"
`)
	require.NoError(t, os.WriteFile(tomlFile, content, 0o644))

	result, err := ValidateWithSchema(tomlFile, content)
	require.NoError(t, err)
	assert.True(t, result.Valid)
	assert.Empty(t, result.Errors)
}

func TestValidateWithSchema_InvalidTOML(t *testing.T) {
	content := []byte(`[invalid toml syntax`)

	result, err := ValidateWithSchema("test.toml", content)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	assert.NotEmpty(t, result.Errors)
	assert.Contains(t, result.Errors[0].Message, "TOML")
}

// Load reads an upper-case extension; validate must accept the same files.
func TestValidateWithSchema_UpperCaseExtension(t *testing.T) {
	result, err := ValidateWithSchema("test.YML", []byte("aliases:\n  ll: ls -la\n"))
	require.NoError(t, err)
	assert.True(t, result.Valid)
}

func TestValidateWithSchema_UnsupportedFormat(t *testing.T) {
	content := []byte(`some content`)

	_, err := ValidateWithSchema("test.txt", content)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported config format")
}

func TestValidateWithSchema_InvalidYAMLSchema(t *testing.T) {
	content := []byte(`
aliases:
  - invalid: structure
`)

	result, err := ValidateWithSchema("test.yml", content)
	require.NoError(t, err)
	assert.False(t, result.Valid)
	assert.NotEmpty(t, result.Errors)
}

func TestGetSchemaJSON(t *testing.T) {
	schema := GetSchemaJSON()
	assert.NotEmpty(t, schema)
	assert.Contains(t, schema, "draft-07")
	assert.Contains(t, schema, "Dirvana Configuration")
	assert.Contains(t, schema, "aliases")
	assert.Contains(t, schema, "functions")
	assert.Contains(t, schema, "env")
}

func TestValidateWithSchema_ScalarEnvValues(t *testing.T) {
	result, err := ValidateWithSchema("test.yml", []byte("env:\n  PORT: 8080\n  DEBUG: true\n  N:\n    value: 3\n"))
	require.NoError(t, err)
	assert.True(t, result.Valid, "%v", result.Errors)

	// A decimal fits the schema; whether its spelling survived depends on
	// the format, which Validate checks
	result, err = ValidateWithSchema("test.yml", []byte("env:\n  GO_VERSION: 1.20\n"))
	require.NoError(t, err)
	assert.True(t, result.Valid, "%v", result.Errors)

	result, err = ValidateWithSchema("test.yml", []byte("env:\n  LIST: [a, b]\n"))
	require.NoError(t, err)
	assert.False(t, result.Valid)
}

// Each mistake reads once, as what to fix: the missing property itself,
// not a "Value is null" for it, nor the summaries of the branches below
func TestValidateWithSchema_ReportsTheActualMistakes(t *testing.T) {
	result, err := ValidateWithSchema("test.yml", []byte("aliases:\n  k:\n    comand: kubectl\nlocal_only: \"yes\"\nenv:\n  A:\n    sh: 1\n"))
	require.NoError(t, err)
	require.False(t, result.Valid)

	var lines []string
	for _, e := range result.Errors {
		lines = append(lines, e.Message)
	}
	all := strings.Join(lines, "\n")
	assert.Contains(t, all, "/aliases/k: Required property 'command' is missing")
	assert.Contains(t, all, "/local_only: Value is string but should be boolean")
	assert.Contains(t, all, "/env/A/sh: Value is integer but should be string")
	assert.NotContains(t, all, "null")
	assert.NotContains(t, all, "does not match the")
}
