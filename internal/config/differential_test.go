package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Each pair loads differently, and once read as the same
func TestDefinitions_TellThoseThatLookAlike(t *testing.T) {
	for _, tt := range []struct{ name, before, after string }{
		{".dirvana.yml", `aliases: {a: {command: "a else:b", x: .nan}}`, `aliases: {a: {command: a, else: b, x: .nan}}`},
		{".dirvana.yml", "env: {A: !!binary aGk=}", "env: {A: aGk=}"},
		{".dirvana.toml", "env.A = 1.0", "env.A = 1"},
		{".dirvana.toml", "aliases.a = 1979-05-27", "aliases.a = '1979-05-27'"},
		{".dirvana.json", `{"env": {"A": 9007199254740992}}`, `{"env": {"A": 9007199254740993}}`},
	} {
		path := filepath.Join(t.TempDir(), tt.name)
		before, err := Definitions(write(t, path, []byte(tt.before)))
		require.NoError(t, err)
		was, err := New().Load(path)
		require.NoError(t, err)
		after, err := Definitions(write(t, path, []byte(tt.after)))
		require.NoError(t, err)
		is, err := New().Load(path)
		require.NoError(t, err)

		require.NotEqual(t, was, is)
		assert.Len(t, Changes(before, after), 1, tt.after)
	}
}

func TestLoad_JSONIntegersAsWritten(t *testing.T) {
	path := write(t, filepath.Join(t.TempDir(), ".dirvana.json"),
		[]byte(`{"env": {"A": 9007199254740993, "B": 123456789012345678901234567890, "C": -1, "D": 8080.0, "E": 1.5}}`))
	cfg, err := New().Load(path)
	require.NoError(t, err)
	static, _ := cfg.GetEnvVars()
	assert.Equal(t, map[string]string{
		"A": "9007199254740993", "B": "123456789012345678901234567890", "C": "-1", "D": "8080",
	}, static)
}

func TestLoad_RefusesWhatIsNotUTF8(t *testing.T) {
	for _, name := range SupportedConfigNames {
		path := write(t, filepath.Join(t.TempDir(), name), []byte("{\"aliases\": {\"a\": \"caf\xe9\"}}"))
		_, err := New().Load(path)
		require.ErrorContains(t, err, "not in UTF-8")
		result, err := Validate(path)
		require.NoError(t, err)
		assert.False(t, result.Valid)
	}
}

func TestMerge_EntryAddedAtTwoLevelsIsThereOnce(t *testing.T) {
	parent := &Config{Env: map[string]EnvVar{"P": {Value: "/v:/x::/v"}}}
	child := &Config{Env: map[string]EnvVar{"P": {Prepend: []string{"/x"}}}}
	merged := Merge(Merge(parent, child), child)
	assert.Equal(t, "/x:/v::/v", merged.Env["P"].Value)
}

// A date is not the text it reads as, wherever it is
func TestDefinitions_TellTypesApartInside(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".dirvana.toml")
	read := func(content string) map[string]string {
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
		definitions, err := Definitions(path)
		require.NoError(t, err)
		return definitions
	}
	for _, pair := range [][2]string{
		{"[env.A]\nprepend = [1979-05-27]", "[env.A]\nprepend = ['1979-05-27']"},
		{"[env.A]\nsh = 1979-05-27\nb = [1.5]", "[env.A]\nsh = '1979-05-27'\nb = [1.5]"},
	} {
		assert.Equal(t, []string{"~ env/A"}, Changes(read(pair[0]), read(pair[1])))
		assert.Empty(t, Changes(read(pair[0]), read(pair[0])))
	}
}
