package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NikitaCOEUR/dirvana/internal/auth"
	"github.com/NikitaCOEUR/dirvana/internal/cache"
	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/NikitaCOEUR/dirvana/pkg/version"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testAliasConfig = `aliases:
  test: echo test
`

const childAliasConfig = `aliases:
  child: echo child
`

func TestContext_CommandMap(t *testing.T) {
	aliases := map[string]config.AliasConfig{
		"simple":  {Command: "echo hello"},
		"complex": {Command: "git status"},
	}
	functions := map[string]string{
		"myfunc": "echo func",
	}

	commandMap := NewContext(aliases, functions).CommandMap()

	assert.Equal(t, "echo hello", commandMap["simple"])
	assert.Equal(t, "git status", commandMap["complex"])
	assert.Equal(t, FunctionPrefix+"myfunc", commandMap["myfunc"])
}

func TestContext_CompletionMap(t *testing.T) {
	aliases := map[string]config.AliasConfig{
		"kc": {
			Command:    "kubecolor",
			Completion: "kubectl", // String completion
		},
		"gs": {
			Command: "git status",
		},
		"test": {
			Command:      "echo test",
			NoCompletion: true, // Disabled -> no entry
		},
		"enabled": {
			Command: "echo enabled",
		},
	}

	completionMap := NewContext(aliases, nil).CompletionMap()

	// Should include all except "test" (completion: false)
	assert.Len(t, completionMap, 3)

	// Explicitly enabled -> uses command
	assert.Equal(t, "echo enabled", completionMap["enabled"])

	// Explicit string completion
	assert.Equal(t, "kubectl", completionMap["kc"])

	// No completion -> uses command
	assert.Equal(t, "git status", completionMap["gs"])

	// Disabled -> no entry
	assert.NotContains(t, completionMap, "test")
}

func TestContext_CompletionMap_Empty(t *testing.T) {
	completionMap := NewContext(nil, nil).CompletionMap()
	assert.Len(t, completionMap, 0)
	assert.NotNil(t, completionMap)
}

func TestHierarchyHash(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a hierarchy of config dirs
	rootDir := filepath.Join(tmpDir, "root")
	childDir := filepath.Join(rootDir, "child")
	grandchildDir := filepath.Join(childDir, "grandchild")

	require.NoError(t, os.MkdirAll(rootDir, 0o755))
	require.NoError(t, os.MkdirAll(childDir, 0o755))
	require.NoError(t, os.MkdirAll(grandchildDir, 0o755))

	// Create config files
	rootConfigPath := filepath.Join(rootDir, ".dirvana.yml")
	childConfigPath := filepath.Join(childDir, ".dirvana.yml")

	rootConfig := `aliases:
  root: echo root
`

	require.NoError(t, os.WriteFile(rootConfigPath, []byte(rootConfig), 0o644))
	require.NoError(t, os.WriteFile(childConfigPath, []byte(childAliasConfig), 0o644))

	// Create config loader
	loader := config.New()

	// Test: compute hash for hierarchy
	configDirs := []string{rootDir, childDir}
	hierarchyHash, err := HierarchyHash(configDirs, loader)

	require.NoError(t, err)
	assert.NotEmpty(t, hierarchyHash)

	// Hash should be in format "hash1:hash2"
	assert.Contains(t, hierarchyHash, ":")

	// Test: same hierarchy should produce same hash
	hierarchyHash2, err := HierarchyHash(configDirs, loader)
	require.NoError(t, err)
	assert.Equal(t, hierarchyHash, hierarchyHash2)

	// Test: change a config file, hash should change
	modifiedChildConfig := `aliases:
  child: echo modified
`
	require.NoError(t, os.WriteFile(childConfigPath, []byte(modifiedChildConfig), 0o644))

	hierarchyHash3, err := HierarchyHash(configDirs, loader)
	require.NoError(t, err)
	assert.NotEqual(t, hierarchyHash, hierarchyHash3, "Hash should change when config changes")
}

func TestHierarchyHash_EmptyHierarchy(t *testing.T) {
	loader := config.New()

	hierarchyHash, err := HierarchyHash([]string{}, loader)

	require.NoError(t, err)
	assert.Empty(t, hierarchyHash)
}

func TestHierarchyHash_NoConfigFiles(t *testing.T) {
	tmpDir := t.TempDir()

	// Create dirs without config files
	dir1 := filepath.Join(tmpDir, "dir1")
	dir2 := filepath.Join(tmpDir, "dir2")

	require.NoError(t, os.MkdirAll(dir1, 0o755))
	require.NoError(t, os.MkdirAll(dir2, 0o755))

	loader := config.New()

	// Should not error, just return empty
	hierarchyHash, err := HierarchyHash([]string{dir1, dir2}, loader)

	require.NoError(t, err)
	assert.Empty(t, hierarchyHash)
}

func TestHierarchyHash_SingleConfig(t *testing.T) {
	tmpDir := t.TempDir()

	// Create single config
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte(testAliasConfig), 0o644))

	loader := config.New()

	hierarchyHash, err := HierarchyHash([]string{tmpDir}, loader)

	require.NoError(t, err)
	assert.NotEmpty(t, hierarchyHash)

	// Hash should NOT contain ":" for single config
	assert.NotContains(t, hierarchyHash, ":")
}

func TestValidateEntry_Valid(t *testing.T) {
	tmpDir := t.TempDir()
	authPath := filepath.Join(tmpDir, "auth.json")

	// Create config
	configDir := filepath.Join(tmpDir, "project")
	require.NoError(t, os.MkdirAll(configDir, 0o755))

	configPath := filepath.Join(configDir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte(testAliasConfig), 0o644))

	authMgr, err := auth.New(authPath)
	require.NoError(t, err)
	require.NoError(t, authMgr.Allow(configDir))

	loader := config.New()

	hierarchyHash, err := HierarchyHash([]string{configDir}, loader)
	require.NoError(t, err)

	entry := &cache.Entry{
		Path:            configDir,
		Version:         version.Version,
		Timestamp:       time.Now(),
		MergedAliases:   map[string]config.AliasConfig{"test": {Command: "echo test"}},
		MergedFunctions: map[string]string{},
		HierarchyHash:   hierarchyHash,
	}

	assert.True(t, EntryUpToDate(entry, configDir, loader, authMgr))
}

func TestValidateEntry_InvalidVersion(t *testing.T) {
	tmpDir := t.TempDir()
	authPath := filepath.Join(tmpDir, "auth.json")

	configDir := filepath.Join(tmpDir, "project")
	require.NoError(t, os.MkdirAll(configDir, 0o755))

	authMgr, err := auth.New(authPath)
	require.NoError(t, err)
	loader := config.New()

	entry := &cache.Entry{
		Path:            configDir,
		Version:         "0.0.1", // Wrong version
		MergedAliases:   map[string]config.AliasConfig{"test": {Command: "echo test"}},
		MergedFunctions: map[string]string{},
		HierarchyHash:   "somehash",
	}

	assert.False(t, EntryUpToDate(entry, configDir, loader, authMgr))
}

func TestValidateEntry_NoMergedSnapshot(t *testing.T) {
	tmpDir := t.TempDir()
	authPath := filepath.Join(tmpDir, "auth.json")

	configDir := filepath.Join(tmpDir, "project")
	require.NoError(t, os.MkdirAll(configDir, 0o755))

	authMgr, err := auth.New(authPath)
	require.NoError(t, err)
	loader := config.New()

	// Entry without merged snapshot (old format)
	entry := &cache.Entry{
		Path:          configDir,
		Version:       version.Version,
		MergedAliases: nil, // Missing merged snapshot
		HierarchyHash: "somehash",
	}

	assert.False(t, EntryUpToDate(entry, configDir, loader, authMgr))
}

func TestValidateEntry_NoHierarchyHash(t *testing.T) {
	tmpDir := t.TempDir()
	authPath := filepath.Join(tmpDir, "auth.json")

	configDir := filepath.Join(tmpDir, "project")
	require.NoError(t, os.MkdirAll(configDir, 0o755))

	authMgr, err := auth.New(authPath)
	require.NoError(t, err)
	loader := config.New()

	entry := &cache.Entry{
		Path:            configDir,
		Version:         version.Version,
		MergedAliases:   map[string]config.AliasConfig{"test": {Command: "echo test"}},
		MergedFunctions: map[string]string{},
		HierarchyHash:   "", // Missing hierarchy hash
	}

	assert.False(t, EntryUpToDate(entry, configDir, loader, authMgr))
}

func TestValidateEntry_HierarchyChanged(t *testing.T) {
	tmpDir := t.TempDir()
	authPath := filepath.Join(tmpDir, "auth.json")

	// Create config
	configDir := filepath.Join(tmpDir, "project")
	require.NoError(t, os.MkdirAll(configDir, 0o755))

	configPath := filepath.Join(configDir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte(testAliasConfig), 0o644))

	authMgr, err := auth.New(authPath)
	require.NoError(t, err)
	require.NoError(t, authMgr.Allow(configDir))

	loader := config.New()

	hierarchyHash, err := HierarchyHash([]string{configDir}, loader)
	require.NoError(t, err)

	entry := &cache.Entry{
		Path:            configDir,
		Version:         version.Version,
		Timestamp:       time.Now(),
		MergedAliases:   map[string]config.AliasConfig{"test": {Command: "echo test"}},
		MergedFunctions: map[string]string{},
		HierarchyHash:   hierarchyHash,
	}

	// Modify config file (this will change the hash)
	modifiedConfig := `aliases:
  test: echo modified
`
	require.NoError(t, os.WriteFile(configPath, []byte(modifiedConfig), 0o644))

	assert.False(t, EntryUpToDate(entry, configDir, loader, authMgr))
}

func TestValidateEntry_NewConfigAdded(t *testing.T) {
	tmpDir := t.TempDir()
	authPath := filepath.Join(tmpDir, "auth.json")

	// Create initial config structure
	rootDir := filepath.Join(tmpDir, "root")
	childDir := filepath.Join(rootDir, "child")
	require.NoError(t, os.MkdirAll(childDir, 0o755))

	// Only create child config initially
	childConfigPath := filepath.Join(childDir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(childConfigPath, []byte(childAliasConfig), 0o644))

	authMgr, err := auth.New(authPath)
	require.NoError(t, err)
	require.NoError(t, authMgr.Allow(rootDir))
	require.NoError(t, authMgr.Allow(childDir))

	loader := config.New()

	hierarchyHash, err := HierarchyHash([]string{childDir}, loader)
	require.NoError(t, err)

	entry := &cache.Entry{
		Path:            childDir,
		Version:         version.Version,
		MergedAliases:   map[string]config.AliasConfig{"child": {Command: "echo child"}},
		MergedFunctions: map[string]string{},
		HierarchyHash:   hierarchyHash,
	}

	// Add parent config (changes hierarchy)
	rootConfigPath := filepath.Join(rootDir, ".dirvana.yml")
	rootConfig := `aliases:
  root: echo root
`
	require.NoError(t, os.WriteFile(rootConfigPath, []byte(rootConfig), 0o644))

	// Now the hierarchy includes both root and child:
	// the entry must be invalid because the hierarchy changed
	assert.False(t, EntryUpToDate(entry, childDir, loader, authMgr))
}

func TestEngine_Load_FastPathAndInvalidation(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")
	authPath := filepath.Join(tmpDir, "auth.json")

	projectDir := filepath.Join(tmpDir, "project")
	require.NoError(t, os.MkdirAll(projectDir, 0o755))
	configPath := filepath.Join(projectDir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte(testAliasConfig), 0o644))

	authMgr, err := auth.New(authPath)
	require.NoError(t, err)
	require.NoError(t, authMgr.Allow(projectDir))

	engine := NewEngine(cachePath, authPath)

	// First load: slow path, then written back to cache
	ctx1, err := engine.Load(projectDir)
	require.NoError(t, err)
	assert.Equal(t, "echo test", ctx1.Aliases["test"].Command)

	// The write-back must land in the cache with a merged snapshot
	cacheStore, err := cache.New(cachePath)
	require.NoError(t, err)
	entry, found := cacheStore.Get(projectDir)
	require.True(t, found, "slow path should write the merged snapshot back")
	assert.NotNil(t, entry.MergedAliases)

	// Second load within the TTL: fast path returns the same context
	ctx2, err := engine.Load(projectDir)
	require.NoError(t, err)
	assert.Equal(t, ctx1.Aliases, ctx2.Aliases)

	// exec and completion must see the same resolved commands
	assert.Equal(t, ctx2.CommandMap()["test"], ctx1.Aliases["test"].Command)
}

func TestEngine_Load_SeesConfigEditsAfterTTL(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")
	authPath := filepath.Join(tmpDir, "auth.json")

	projectDir := filepath.Join(tmpDir, "project")
	require.NoError(t, os.MkdirAll(projectDir, 0o755))
	configPath := filepath.Join(projectDir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte(testAliasConfig), 0o644))

	authMgr, err := auth.New(authPath)
	require.NoError(t, err)
	require.NoError(t, authMgr.Allow(projectDir))

	engine := NewEngine(cachePath, authPath)

	ctx1, err := engine.Load(projectDir)
	require.NoError(t, err)
	assert.Equal(t, "echo test", ctx1.Aliases["test"].Command)

	// Edit the config, then expire the cached entry's TTL manually so the
	// test doesn't have to sleep through cacheValidationTTL
	require.NoError(t, os.WriteFile(configPath, []byte("aliases:\n  test: echo edited\n"), 0o644))

	cacheStore, err := cache.New(cachePath)
	require.NoError(t, err)
	entry, found := cacheStore.Get(projectDir)
	require.True(t, found)
	entry.Timestamp = time.Now().Add(-2 * cacheValidationTTL)
	require.NoError(t, cacheStore.Set(entry))

	ctx2, err := engine.Load(projectDir)
	require.NoError(t, err)
	assert.Equal(t, "echo edited", ctx2.Aliases["test"].Command,
		"config edits must be visible once the TTL expired")
}

func TestEngine_Load_NoContext(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")
	authPath := filepath.Join(tmpDir, "auth.json")

	emptyDir := filepath.Join(tmpDir, "empty")
	require.NoError(t, os.MkdirAll(emptyDir, 0o755))

	ctx, err := NewEngine(cachePath, authPath).Load(emptyDir)
	require.NoError(t, err)
	assert.True(t, ctx.Empty())
}

func TestEngine_Load_KeepsExpiredEntryWhenHierarchyUnchanged(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")
	authPath := filepath.Join(tmpDir, "auth.json")

	projectDir := filepath.Join(tmpDir, "project")
	require.NoError(t, os.MkdirAll(projectDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, ".dirvana.yml"), []byte(testAliasConfig), 0o644))

	authMgr, err := auth.New(authPath)
	require.NoError(t, err)
	require.NoError(t, authMgr.Allow(projectDir))

	engine := NewEngine(cachePath, authPath)
	_, err = engine.Load(projectDir)
	require.NoError(t, err)

	// Expire the TTL without touching the config: the entry survives
	// validation and is served without reloading the hierarchy
	cacheStore, err := cache.New(cachePath)
	require.NoError(t, err)
	entry, found := cacheStore.Get(projectDir)
	require.True(t, found)
	entry.Timestamp = time.Now().Add(-2 * cacheValidationTTL)
	entry.MergedAliases = map[string]config.AliasConfig{"test": {Command: "echo from-cache"}}
	require.NoError(t, cacheStore.Set(entry))

	ctx, err := engine.Load(projectDir)
	require.NoError(t, err)
	assert.Equal(t, "echo from-cache", ctx.Aliases["test"].Command,
		"an unchanged hierarchy must be served from the validated cache")
}

func TestEngine_Load_UnreadableState(t *testing.T) {
	tmpDir := t.TempDir()

	// A regular file where a state directory is expected
	blocker := filepath.Join(tmpDir, "not-a-dir")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), 0o644))

	t.Run("broken cache path", func(t *testing.T) {
		_, err := NewEngine(filepath.Join(blocker, "cache.json"), filepath.Join(tmpDir, "auth.json")).Load(tmpDir)
		require.NoError(t, err, "a cache only saves work")
	})

	t.Run("broken auth path", func(t *testing.T) {
		_, err := NewEngine(filepath.Join(tmpDir, "cache.json"), filepath.Join(blocker, "auth.json")).Load(tmpDir)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to initialize auth")
	})
}

func TestEngine_Load_InvalidConfig(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")
	authPath := filepath.Join(tmpDir, "auth.json")

	projectDir := filepath.Join(tmpDir, "project")
	require.NoError(t, os.MkdirAll(projectDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, ".dirvana.yml"), []byte("aliases:\n  ll: [unterminated\n"), 0o644))

	authMgr, err := auth.New(authPath)
	require.NoError(t, err)
	require.NoError(t, authMgr.Allow(projectDir))

	_, err = NewEngine(cachePath, authPath).Load(projectDir)
	require.Error(t, err)
}

func TestHierarchyHash_UnreadableConfig(t *testing.T) {
	tmpDir := t.TempDir()

	projectDir := filepath.Join(tmpDir, "project")
	require.NoError(t, os.MkdirAll(projectDir, 0o755))
	// A directory named like a config file cannot be hashed
	require.NoError(t, os.MkdirAll(filepath.Join(projectDir, ".dirvana.yml"), 0o755))

	_, err := HierarchyHash([]string{projectDir}, config.New())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to hash")
}

func TestEngine_Load_SeesGlobalConfigEditsAfterTTL(t *testing.T) {
	tmpDir := t.TempDir()
	xdg := filepath.Join(tmpDir, "xdg")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	globalPath, err := config.GetGlobalConfigPath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(globalPath), 0o755))
	require.NoError(t, os.WriteFile(globalPath, []byte("aliases:\n  g: echo one\n"), 0o644))

	cachePath := filepath.Join(tmpDir, "cache.json")
	authPath := filepath.Join(tmpDir, "auth.json")
	projectDir := filepath.Join(tmpDir, "project")
	require.NoError(t, os.MkdirAll(projectDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(projectDir, ".dirvana.yml"), []byte(testAliasConfig), 0o644))

	authMgr, err := auth.New(authPath)
	require.NoError(t, err)
	require.NoError(t, authMgr.Allow(projectDir))

	engine := NewEngine(cachePath, authPath)
	ctx1, err := engine.Load(projectDir)
	require.NoError(t, err)
	assert.Equal(t, "echo one", ctx1.Aliases["g"].Command)

	// Edit the global config only, then expire the TTL
	require.NoError(t, os.WriteFile(globalPath, []byte("aliases:\n  g: echo two\n"), 0o644))
	cacheStore, err := cache.New(cachePath)
	require.NoError(t, err)
	entry, found := cacheStore.Get(projectDir)
	require.True(t, found)
	entry.Timestamp = time.Now().Add(-2 * cacheValidationTTL)
	require.NoError(t, cacheStore.Set(entry))

	ctx2, err := engine.Load(projectDir)
	require.NoError(t, err)
	assert.Equal(t, "echo two", ctx2.Aliases["g"].Command,
		"a global config edit must be seen once the TTL expired, not on the next cd")
}

// exec validates its cache entry on every call: that must not cost a parse
// of the whole hierarchy, and must still notice local_only coming and going
func TestEntryUpToDate_LocalOnlyHierarchy(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "child")
	require.NoError(t, os.MkdirAll(child, 0o755))
	write := func(dir, content string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".dirvana.yml"), []byte(content), 0o644))
	}
	write(root, "aliases:\n  root: echo root\n")
	write(child, "local_only: true\naliases:\n  child: echo child\n")

	authPath := filepath.Join(t.TempDir(), "auth.json")
	authMgr, err := auth.New(authPath)
	require.NoError(t, err)
	require.NoError(t, authMgr.Allow(root))
	require.NoError(t, authMgr.Allow(child))

	cachePath := filepath.Join(t.TempDir(), "cache.json")
	engine := NewEngine(cachePath, authPath)
	loaded, err := engine.Load(child)
	require.NoError(t, err)
	assert.NotContains(t, loaded.Aliases, "root")

	store, err := cache.New(cachePath)
	require.NoError(t, err)
	entry, found := store.Get(child)
	require.True(t, found)
	assert.True(t, EntryUpToDate(entry, child, config.New(), authMgr))

	write(child, "aliases:\n  child: echo child\n")
	assert.False(t, EntryUpToDate(entry, child, config.New(), authMgr))
}

func TestFingerprint(t *testing.T) {
	base := Fingerprint([]string{"/a", "/b"}, "h", "dirvana")
	assert.Equal(t, base, Fingerprint([]string{"/a", "/b"}, "h", "dirvana"))
	for name, other := range map[string]string{
		"directories": Fingerprint([]string{"/a"}, "h", "dirvana"),
		"contents":    Fingerprint([]string{"/a", "/b"}, "i", "dirvana"),
		"binary":      Fingerprint([]string{"/a", "/b"}, "h", "/opt/dirvana"),
		"boundaries":  Fingerprint([]string{"/a\"\n\"/b"}, "h", "dirvana"),
	} {
		assert.NotEqual(t, base, other, name)
	}
}

func TestShareMerged(t *testing.T) {
	store, err := cache.New(filepath.Join(t.TempDir(), "cache.json"))
	require.NoError(t, err)
	require.NoError(t, StoreMerged(store, "/p", "h", NewContext(map[string]config.AliasConfig{"hi": {Command: "echo"}}, nil), true))

	require.NoError(t, ShareMerged(store, "/p", "/p/other", "changed"))
	_, found := store.Get("/p/other")
	assert.False(t, found, "a snapshot of something else")

	for range 2 { // the second finds it there
		require.NoError(t, ShareMerged(store, "/p", "/p/sub", "h"))
		entry, found := store.Get("/p/sub")
		require.True(t, found)
		assert.Contains(t, entry.MergedAliases, "hi")
		assert.True(t, entry.LocalOnly)
	}
}
