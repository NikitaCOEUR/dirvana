package config

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// What a repository can put in place of a config must neither hang a cd nor
// fill the memory
func TestReadFile_OnlyARegularFileOfReasonableSize(t *testing.T) {
	for name, create := range map[string]func(path string) error{
		"endless device": func(path string) error { return os.Symlink("/dev/zero", path) },
		"pipe":           func(path string) error { return syscall.Mkfifo(path, 0o600) },
		"directory":      func(path string) error { return os.Mkdir(path, 0o700) },
		"huge": func(path string) error {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				return err
			}
			return os.Truncate(path, maxFileSize+1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".dirvana.yml")
			require.NoError(t, create(path))

			_, err := New().Load(path)
			assert.ErrorContains(t, err, path)
			_, err = New().Hash(path)
			assert.Error(t, err)
			_, err = Validate(path)
			assert.Error(t, err)
			_, err = Definitions(path)
			assert.Error(t, err)
		})
	}
}

func TestReadFile_FollowsALinkToAFile(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "real"), []byte("aliases: {a: ls}"), 0o600))
	link := filepath.Join(dir, ".dirvana.yml")
	require.NoError(t, os.Symlink("real", link))
	cfg, err := New().Load(link)
	require.NoError(t, err)
	assert.Contains(t, cfg.Aliases, "a")
}
