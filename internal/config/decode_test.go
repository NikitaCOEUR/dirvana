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

// Anchors, aliases and merges do not change what a variable holds: the
// characters of the file
func TestParse_EnvLiteralsThroughAnchors(t *testing.T) {
	for name, tt := range map[string]struct {
		content string
		want    map[string]string
	}{
		"value":           {"env:\n  A: &p 0755\n  B: *p\n  C: {value: *p}\n", map[string]string{"A": "0755", "B": "0755", "C": "0755"}},
		"defined outside": {"x: &p 1.20\nenv:\n  B: *p\n", map[string]string{"B": "1.20"}},
		"anchored env":    {"env: &e\n  A: 0755\n", map[string]string{"A": "0755"}},
		"aliased env":     {"x: &e {A: 0755, V: 1.20}\nenv: *e\n", map[string]string{"A": "0755", "V": "1.20"}},
		"merged":          {"x: &e {A: 0755, V: 1.20}\nenv:\n  <<: *e\n  V: 1.10\n", map[string]string{"A": "0755", "V": "1.10"}},
		"merged last":     {"x: &e {A: 0755, V: 1.20}\nenv:\n  V: 1.10\n  <<: *e\n", map[string]string{"A": "0755", "V": "1.10"}},
		"merged list":     {"x: &a {A: 0755}\ny: &b {A: 0644, B: 0600}\nenv:\n  <<: [*a, *b]\n  C: 1.10\n", map[string]string{"A": "0644", "B": "0600", "C": "1.10"}},
		"aliased mapping": {"x: &e {value: 0755}\nenv:\n  A: *e\n", map[string]string{"A": "0755"}},
		"anchor reused":   {"env:\n  A: &p 0755\n  B: *p\n  C: &p 0644\n  D: *p\n", map[string]string{"A": "0755", "B": "0755", "C": "0644", "D": "0644"}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, problems, err := parse("c.yml", []byte(tt.content))
			require.NoError(t, err)
			assert.Empty(t, problems)
			got, _ := cfg.GetEnvVars()
			assert.Equal(t, tt.want, got)
		})
	}
}

// Whatever the parser makes of an anchor holding itself, loading ends
func TestParse_RecursiveAnchorEnds(_ *testing.T) {
	for _, content := range []string{
		"env: &e\n  A: 1\n  <<: *e\n", "env:\n  A: &a *a\n  B: 1\n", "env:\n  A: *none\n  B: 1\n",
		"env: &e\n  A: *e\n  B: 1\n", "x: &e {<<: [*e]}\nenv:\n  <<: *e\n  B: 1\n",
	} {
		_, _, _ = parse("c.yml", []byte(content))
	}
}
