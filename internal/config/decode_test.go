package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecode_ReportsEachMistakeOnce(t *testing.T) {
	cfg, problems, err := parse(".dirvana.yml", []byte(`
aliases:
  k: {comand: kubectl}
  n: {command: 5}
  w: {command: x, when: {all: [{var: A}, {fil: b}]}}
env:
  A: {sh: 1}
`))
	require.NoError(t, err)
	assert.Equal(t, []ValidationError{
		{Field: "aliases/k", Message: "Alias command is empty"},
		{Field: "aliases/n/command", Message: "Must be a string, not a number"},
		{Field: "aliases/w/when/all/1/fil", Message: "Unknown condition: use file, var, dir, command, all or any"},
		{Field: "env/A/sh", Message: "Must be a string, not a number"},
	}, problems)

	assert.Len(t, cfg.Aliases, 3, "an alias in error still says so when run")
	require.Error(t, cfg.Aliases["w"].When.Check())
	assert.Empty(t, cfg.Env)
}

func TestDecode_FileUnusableAsAWhole(t *testing.T) {
	for _, content := range []string{"aliases: [a]\n", "local_only: maybe\n"} {
		_, problems, err := parse(".dirvana.yml", []byte(content))
		require.Error(t, err, content)
		assert.Len(t, problems, 1, content)
	}
}

func TestDecode_LenientSpellings(t *testing.T) {
	cfg, problems, err := parse(".dirvana.yml", []byte("Aliases: {a: b}\nEnv: {M: 0755}\nfunctions:\nlocal_only: \"true\"\n"))
	require.NoError(t, err)
	assert.Equal(t, map[string]AliasConfig{"a": {Command: "b"}}, cfg.Aliases)
	assert.Equal(t, map[string]EnvVar{"M": {Value: "0755"}}, cfg.Env)
	assert.True(t, cfg.LocalOnly)
	assert.Len(t, problems, 1)
}

func TestParse_SyntaxErrors(t *testing.T) {
	for name, content := range map[string]string{"c.yml": "a: [", "c.toml": "[a", "c.json": "{a"} {
		_, _, err := parse(name, []byte(content))
		var syntax *syntaxError
		require.ErrorAs(t, err, &syntax, name)
	}
	_, _, err := parse("c.txt", nil)
	assert.ErrorContains(t, err, "unsupported config format")
}
