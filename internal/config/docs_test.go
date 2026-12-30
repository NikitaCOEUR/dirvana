package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	yamlBlock = regexp.MustCompile("(?ms)^ *```yaml[^\n]*\n(.*?)^ *```")
	configKey = regexp.MustCompile(`(?m)^ *(aliases|functions|env|local_only|ignore_global):`)
)

// Every config the documentation shows loads as written
func TestDocs_ConfigsAreValid(t *testing.T) {
	root := filepath.Join("..", "..")
	pages := []string{filepath.Join(root, "README.md")}
	for _, dir := range []string{filepath.Join(root, "docs", "content"), filepath.Join(root, "examples")} {
		require.NoError(t, filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
			if strings.HasSuffix(path, ".md") {
				pages = append(pages, path)
			}
			return err
		}))
	}

	shown := 0
	for _, page := range pages {
		text, err := os.ReadFile(page)
		require.NoError(t, err)
		for _, block := range yamlBlock.FindAllStringSubmatch(string(text), -1) {
			if !configKey.MatchString(block[1]) {
				continue
			}
			shown++
			path := filepath.Join(t.TempDir(), ".dirvana.yml")
			require.NoError(t, os.WriteFile(path, []byte(block[1]), 0o600))
			result, err := Validate(path)
			require.NoError(t, err, "%s\n%s", page, block[1])
			assert.Empty(t, result.Errors, "%s\n%s", page, block[1])
		}
	}
	assert.Greater(t, shown, 30)
}
