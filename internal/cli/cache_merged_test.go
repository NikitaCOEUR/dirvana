package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/NikitaCOEUR/dirvana/internal/cache"
	"github.com/NikitaCOEUR/dirvana/internal/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCacheMergedConfig_StoresTheMergedSnapshot(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, `aliases:
  test: echo test
env:
  TEST_VAR: value
functions:
  test_func: |
    echo "test function"
`)
	env.allow(t)

	comps, err := initializeComponents(env.CachePath, env.AuthPath)
	require.NoError(t, err)

	cfg, err := comps.config.Load(filepath.Join(env.Dir, ".dirvana.yml"))
	require.NoError(t, err)
	dctx := core.NewContext(cfg.GetAliases(), cfg.Functions)

	cacheMergedConfig(env.Dir, "test_hash", cfg, dctx, comps, testLogger())

	entry, found := comps.cache.Get(env.Dir)
	require.True(t, found)
	assert.Contains(t, entry.MergedAliases, "test")
	assert.Contains(t, entry.MergedFunctions, "test_func")
	assert.Equal(t, "test_hash", entry.HierarchyHash)
}

func TestCacheMergedConfig_EmptyHash(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases:\n  test: echo test\n")

	comps, err := initializeComponents(env.CachePath, env.AuthPath)
	require.NoError(t, err)
	cfg, err := comps.config.Load(filepath.Join(env.Dir, ".dirvana.yml"))
	require.NoError(t, err)

	// Without a hierarchy hash there is nothing to invalidate against, so
	// nothing may be cached
	cacheMergedConfig(env.Dir, "", cfg, core.NewContext(cfg.GetAliases(), cfg.Functions), comps, testLogger())

	_, found := comps.cache.Get(env.Dir)
	assert.False(t, found)
}

func TestExport_CachedEntryKeepsLocalOnly(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	env := newTestEnv(t)
	env.writeConfig(t, "local_only: true\naliases:\n  ll: ls -la\n")
	env.allow(t)

	captureStdout(t, func() {
		require.NoError(t, Export(env.exportParams("")))
	})

	// What 'dirvana status' reports as "local only" for the cache
	comps, err := initializeComponents(env.CachePath, env.AuthPath)
	require.NoError(t, err)
	currentDir, err := os.Getwd()
	require.NoError(t, err)
	entry, found := comps.cache.Get(currentDir)
	require.True(t, found)
	assert.True(t, entry.LocalOnly)
}

// cachedEntry reads back what the cache file holds for dir
func cachedEntry(t *testing.T, cachePath, dir string) *cache.Entry {
	t.Helper()
	c, err := cache.New(cachePath)
	require.NoError(t, err)
	entry, found := c.Get(dir)
	require.True(t, found, "no cache entry for %s", dir)
	return entry
}

func TestExport_LeavesAnUpToDateEntryAlone(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	env := newTestEnv(t)
	env.writeConfig(t, "aliases:\n  ll: ls -la\n")
	env.allow(t)
	project, err := os.Getwd()
	require.NoError(t, err)

	captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
	first := cachedEntry(t, env.CachePath, project)

	// Coming back with nothing changed must not rewrite the cache file
	captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
	assert.True(t, first.Timestamp.Equal(cachedEntry(t, env.CachePath, project).Timestamp))

	// Once the config changes, the snapshot is rebuilt
	env.writeConfig(t, "aliases:\n  ll: ls -l\n")
	captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
	assert.Equal(t, "ls -l", cachedEntry(t, env.CachePath, project).MergedAliases["ll"].Command)
}

// Every alias shape must read back from the cache as it was stored, or each
// export would rewrite the whole file for nothing
func TestExport_LeavesARichEntryAlone(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	env := newTestEnv(t)
	env.writeConfig(t, `aliases:
  k:
    command: kubectl
    completion: false
  g:
    command: git
    completion: git
  cond:
    command: echo yes
    else: echo no
    when:
      all:
        - file: x
        - any:
            - var: HOME
            - command: ls
functions:
  f: echo f
`)
	env.allow(t)
	project, err := os.Getwd()
	require.NoError(t, err)

	captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
	first := cachedEntry(t, env.CachePath, project)
	captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
	assert.True(t, first.Timestamp.Equal(cachedEntry(t, env.CachePath, project).Timestamp))
}

// The same files can expand to other values: a template reading the
// environment must reach exec as of the latest export, not the first one
func TestExport_RefreshesASnapshotWhoseTemplatesExpandedDifferently(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	env := newTestEnv(t)
	env.writeConfig(t, "aliases:\n  e: echo val={{ env \"DIRVANA_TEST_FOO\" }}\n")
	env.allow(t)
	project, err := os.Getwd()
	require.NoError(t, err)

	t.Setenv("DIRVANA_TEST_FOO", "1")
	captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
	t.Setenv("DIRVANA_TEST_FOO", "2")
	captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })

	assert.Equal(t, "echo val=2", cachedEntry(t, env.CachePath, project).MergedAliases["e"].Command)
}

func TestExport_KeepsTheParentSnapshotWhenEnteringAChild(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	env := newTestEnv(t)
	env.writeConfig(t, "aliases:\n  parentalias: echo parent\n")
	env.allow(t)
	parent, err := os.Getwd()
	require.NoError(t, err)
	child := filepath.Join(parent, "child")
	env.writeConfigIn(t, child, "aliases:\n  childalias: echo child\n")
	env.allowDir(t, child)

	captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
	before := cachedEntry(t, env.CachePath, parent)

	chdir(t, child)
	captureStdout(t, func() { require.NoError(t, Export(env.exportParams(parent))) })

	// The parent's merged snapshot is what exec and completion read there:
	// exporting in the child must not replace it
	after := cachedEntry(t, env.CachePath, parent)
	assert.Contains(t, after.MergedAliases, "parentalias")
	assert.True(t, before.Timestamp.Equal(after.Timestamp))
}
