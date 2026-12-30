package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func loadText(t *testing.T, dir, text string) *Config {
	t.Helper()
	path := filepath.Join(dir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
	cfg, err := New().Load(path)
	require.NoError(t, err)
	return cfg
}

func TestPrepend_Entries(t *testing.T) {
	dir := t.TempDir()
	cfg := loadText(t, dir, `env: {PATH: {prepend: [bin, /opt/x, "{{ .DIRVANA_DIR }}/tools", ./bin]}}`)
	assert.Equal(t, map[string][]string{"PATH": {dir + "/bin", "/opt/x", dir + "/tools"}}, cfg.Lists())
	static, shell := cfg.GetEnvVars()
	assert.Empty(t, static)
	assert.Empty(t, shell)
	assert.Empty(t, cfg.ShPrefixes())
}

// Nothing to add must leave the variable of the session alone: taken for a
// value, it would empty PATH
func TestPrepend_NoEntries(t *testing.T) {
	cfg := loadText(t, t.TempDir(), `env: {PATH: {prepend: []}, V: x, S: {sh: pwd}}`)
	assert.NotContains(t, cfg.Env, "PATH")
	assert.Empty(t, cfg.Lists())
	assert.Empty(t, cfg.ShPrefixes(), "a separator alone would change the output of the command")
}

func TestPrepend_Merge(t *testing.T) {
	child := func(v EnvVar) *Config { return &Config{Env: map[string]EnvVar{"P": v}} }
	added := EnvVar{Prepend: []string{"/c", "/both"}}
	tests := []struct {
		name                string
		parent, child, want EnvVar
	}{
		{"entries add up", EnvVar{Prepend: []string{"/both", "/p"}}, added, EnvVar{Prepend: []string{"/c", "/both", "/p"}}},
		{"in front of a value", EnvVar{Value: "/v"}, added, EnvVar{Value: "/c:/both:/v"}},
		{"in front of a command", EnvVar{Sh: "x"}, added, EnvVar{Sh: "x", Prepend: []string{"/c", "/both"}}},
		{"a value replaces", added, EnvVar{Value: "/v"}, EnvVar{Value: "/v"}},
		{"a command replaces", added, EnvVar{Sh: "x"}, EnvVar{Sh: "x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, Merge(child(tt.parent), child(tt.child)).Env["P"])
		})
	}
	merged := Merge(child(EnvVar{Sh: "x"}), child(added))
	assert.Equal(t, map[string]string{"P": "/c:/both:"}, merged.ShPrefixes())
	assert.Empty(t, merged.Lists())
}

func TestHints(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".dirvana.yml")
	require.NoError(t, os.WriteFile(path, []byte(`env:
  A: {sh: "pwd | sha256sum"}
  B: {sh: "echo /x:$B"}
  C: {sh: "git rev-parse HEAD"}
  D: {sh: "basename $(pwd)"}
  E: '/x:{{ env "E" }}'
  F: plain
  G: {sh: whoami}
  H: http://localhost
  I: '{{ env "I" }}x'
aliases:
  up: cd ..
  fine: cd x && make
functions:
  mk: mkdir -p "$1" && cd "$1"
  ok: |
    cd x
    make
`), 0o600))
	result, err := Validate(path)
	require.NoError(t, err)
	assert.True(t, result.Valid, "advice leaves a file valid")
	got := map[string]string{}
	for _, hint := range result.Hints {
		got[hint.Field] = hint.Message
	}
	assert.Len(t, got, 8)
	assert.Contains(t, got["env/A"], "sha256sum }}")
	assert.Contains(t, got["env/B"], "prepend")
	assert.Contains(t, got["env/C"], "alias or function that needs")
	assert.Contains(t, got["env/D"], ".DIRVANA_DIR")
	assert.Contains(t, got["env/E"], "prepend")
	assert.Contains(t, got["env/G"], `{{ env "USER" }}`)
	assert.Contains(t, got["aliases/up"], "ends with cd")
	assert.Contains(t, got["functions/mk"], "ends with cd")
}

func TestDefinitions(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".dirvana.toml")
	write := func(text string) map[string]string {
		require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
		definitions, err := Definitions(path)
		require.NoError(t, err)
		return definitions
	}
	before := write("local_only = true\n[aliases]\na = 'x'\nb = 'x'\n")
	after := write("[aliases]\nb = 'y'\n[env]\nN = nan\n")
	assert.Equal(t, []string{"- aliases/a", "~ aliases/b", "+ env/N", "- local_only"}, Changes(before, after))
	assert.Empty(t, Changes(before, before))
	assert.Equal(t, []string{"~ env/N"}, Changes(write("[env]\nN = nan\n"), write("[env]\nN = inf\n")), "JSON holds neither")
}

func TestDefinitions_UnreadableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".dirvana.yml")
	_, err := Definitions(path)
	assert.Error(t, err)
	require.NoError(t, os.WriteFile(path, []byte("a: ["), 0o600))
	_, err = Definitions(path)
	assert.Error(t, err)
}

// What is loaded is what is compared: the same key in another case, or keys
// nobody reads, neither hide a change nor cost anything
func TestDefinitions_OnlyWhatIsLoaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".dirvana.yml")
	read := func(text string) map[string]string {
		require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
		definitions, err := Definitions(path)
		require.NoError(t, err)
		return definitions
	}
	before := read("aliases: {a: good}\n")
	for range 10 {
		assert.Equal(t, []string{"~ aliases/a"}, Changes(before, read("aliases: {a: evil}\nAliases: {a: good}\n")))
	}

	bomb := "aliases: {a: good}\nx0: &x0 [l,l,l,l,l,l,l,l,l,l]\n"
	for i := 1; i < 6; i++ {
		bomb += fmt.Sprintf("x%d: &x%d [%s]\n", i, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*x%d,", i-1), 10), ","))
	}
	assert.Equal(t, before, read(bomb))
}
