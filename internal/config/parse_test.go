package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse_ByteOrderMarkIsNotPartOfTheFirstKey(t *testing.T) {
	for path, content := range map[string]string{
		".dirvana.yml":  "aliases: {a: ls}\nenv: {N: 010}\n",
		".dirvana.toml": "[aliases]\na = 'ls'\n[env]\nN = '010'\n",
		".dirvana.json": `{"aliases": {"a": "ls"}, "env": {"N": "010"}}`,
	} {
		cfg, problems, err := parse(path, []byte("\ufeff"+content))
		require.NoError(t, err, path)
		assert.Empty(t, problems, path)
		assert.Equal(t, "ls", cfg.Aliases["a"].Command, path)
	}
}

func TestParse_TellsOfDocumentsThatAreNotRead(t *testing.T) {
	cfg, problems, err := parse(".dirvana.yml", []byte("# first\n---\naliases: {a: ls}\n---\naliases: {b: ls}\n"))
	require.NoError(t, err)
	assert.Contains(t, cfg.Aliases, "a")
	assert.NotContains(t, cfg.Aliases, "b")
	require.Len(t, problems, 1)
	assert.Contains(t, problems[0].Message, "only the first YAML document is read")

	for _, one := range []string{"---\naliases: {a: ls}\n", "aliases: {a: ls}\n---\n", "aliases: {a: ls}\n...\n", "---\n", "%YAML 1.2\n---\naliases: {a: ls}\n"} {
		_, problems, err := parse(".dirvana.yml", []byte(one))
		require.NoError(t, err, one)
		assert.Empty(t, problems, one)
	}
}
