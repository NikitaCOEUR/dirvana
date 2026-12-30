package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NikitaCOEUR/dirvana/internal/auth"
	"github.com/NikitaCOEUR/dirvana/internal/cache"
	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/stretchr/testify/require"
)

// FuzzCachedContext edits, moves, allows and revokes nested configs: what
// comes through the cache must always be what a dirvana without one gives
func FuzzCachedContext(f *testing.F) {
	contents := []string{
		"aliases: {a: one}", "aliases: {a: two, b: x}", "functions: {a: echo}",
		"aliases: {here: 'ls {{ .DIRVANA_DIR }}'}", "local_only: true\naliases: {c: c}",
		"ignore_global: true\nfunctions: {f: f}", "", "aliases: [",
		`{"aliases": {"a": {"command": "x", "when": {"file": "{{ .DIRVANA_DIR }}/x"}, "else": "y"}}}`,
	}
	f.Add([]byte{0, 0, 3, 2, 0, 0, 1, 0, 0, 0, 1, 3, 2, 1, 0})
	f.Add([]byte{0, 3, 0, 0, 0, 5, 2, 0, 0, 3, 0, 0, 1, 3, 0, 0, 1, 4, 2, 1, 0})
	// Each project in turn has the same file, then only the inner one
	f.Add([]byte{0, 0, 3, 0, 1, 3, 2, 0, 0, 2, 1, 0, 3, 1, 0, 2, 1, 0, 3, 0, 0})
	f.Fuzz(func(t *testing.T, steps []byte) {
		if len(steps) > 45 {
			return // each step loads everything several times
		}
		root := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
		dirs := []string{filepath.Join(root, "p"), filepath.Join(root, "p/q"), filepath.Join(root, "p/q/r"), filepath.Join(root, "config/dirvana")}
		for _, dir := range dirs {
			require.NoError(t, os.MkdirAll(dir, 0o700))
		}
		state := t.TempDir()
		cachePath, authPath := filepath.Join(state, "cache"), filepath.Join(state, "auth.json")

		for ; len(steps) >= 3; steps = steps[3:] {
			dir, choice := dirs[int(steps[1])%len(dirs)], int(steps[2])
			name := config.SupportedConfigNames[choice/len(contents)%2]
			if dir == dirs[3] {
				name = config.GlobalConfigName
			}
			authMgr, err := auth.New(authPath)
			require.NoError(t, err)
			switch steps[0] % 4 {
			case 0:
				require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(contents[choice%len(contents)]), 0o600))
			case 1:
				_ = os.Remove(filepath.Join(dir, name))
			case 2:
				require.NoError(t, authMgr.Allow(dir))
			case 3:
				require.NoError(t, authMgr.Revoke(dir))
			}

			for _, from := range dirs[:3] {
				ageEntry(t, cachePath, from)
				cached, cachedErr := NewEngine(cachePath, authPath).Load(from)
				fresh, err := NewEngine(filepath.Join(t.TempDir(), "none"), authPath).Load(from)
				require.Equal(t, err == nil, cachedErr == nil, "%v, or %v with the cache", err, cachedErr)
				if err == nil {
					require.Equal(t, fresh.Aliases, cached.Aliases, from)
					require.Equal(t, fresh.Functions, cached.Functions, from)
				}
			}
		}
	})
}

// ageEntry makes the entry of dir too old to be trusted without a look at the
// files, as it is for two seconds
func ageEntry(t *testing.T, cachePath, dir string) {
	t.Helper()
	store, err := cache.New(cachePath)
	require.NoError(t, err)
	if entry, found := store.Get(dir); found {
		entry.Timestamp = time.Now().Add(-time.Minute)
		require.NoError(t, store.Set(entry))
	}
}

// Moving a file keeps its content, but not what its templates give
func TestEngine_Load_ConfigMovedToAnotherDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	outer, inner := filepath.Join(root, "p"), filepath.Join(root, "p", "q")
	require.NoError(t, os.MkdirAll(inner, 0o700))
	file := filepath.Join(outer, ".dirvana.yml")
	require.NoError(t, os.WriteFile(file, []byte("aliases: {here: 'ls {{ .DIRVANA_DIR }}'}"), 0o600))
	engine := NewEngine(filepath.Join(root, "cache"), filepath.Join(root, "auth.json"))
	authMgr, err := auth.New(engine.AuthPath)
	require.NoError(t, err)
	require.NoError(t, authMgr.Allow(outer))
	require.NoError(t, authMgr.Allow(inner))

	loaded, err := engine.Load(inner)
	require.NoError(t, err)
	require.Equal(t, "ls "+outer, loaded.Aliases["here"].Command)

	require.NoError(t, os.Rename(file, filepath.Join(inner, ".dirvana.yml")))
	ageEntry(t, engine.CachePath, inner)
	loaded, err = engine.Load(inner)
	require.NoError(t, err)
	require.Equal(t, "ls "+inner, loaded.Aliases["here"].Command)
}
