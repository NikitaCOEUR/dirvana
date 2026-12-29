package cache

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	c, err := New(cachePath)
	require.NoError(t, err)
	assert.NotNil(t, c)
}

func TestCache_Set(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	c, err := New(cachePath)
	require.NoError(t, err)

	entry := &Entry{
		Path:          "/test/path",
		HierarchyHash: "abc123",
		Timestamp:     time.Now(),
		Version:       "1.0.0",
		LocalOnly:     false,
	}

	err = c.Set(entry)
	require.NoError(t, err)

	// Verify it was set
	got, found := c.Get("/test/path")
	assert.True(t, found)
	assert.Equal(t, entry.HierarchyHash, got.HierarchyHash)
}

func TestCache_Get(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	c, err := New(cachePath)
	require.NoError(t, err)

	// Non-existent key
	_, found := c.Get("/non/existent")
	assert.False(t, found)

	// Existing key
	entry := &Entry{
		Path:          "/test/path",
		HierarchyHash: "abc123",
	}
	require.NoError(t, c.Set(entry))

	got, found := c.Get("/test/path")
	assert.True(t, found)
	assert.Equal(t, "abc123", got.HierarchyHash)
}

func TestCache_Delete(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	c, err := New(cachePath)
	require.NoError(t, err)

	entry := &Entry{Path: "/test/path", HierarchyHash: "abc123"}
	require.NoError(t, c.Set(entry))

	err = c.Delete("/test/path")
	require.NoError(t, err)

	_, found := c.Get("/test/path")
	assert.False(t, found)
}

func TestCache_Persistence(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	// Create cache and add entry
	c1, err := New(cachePath)
	require.NoError(t, err)

	entry := &Entry{
		Path:          "/test/path",
		HierarchyHash: "abc123",
		Version:       "1.0.0",
	}
	require.NoError(t, c1.Set(entry))

	// Create new cache instance from same file
	c2, err := New(cachePath)
	require.NoError(t, err)

	got, found := c2.Get("/test/path")
	assert.True(t, found)
	assert.Equal(t, entry.HierarchyHash, got.HierarchyHash)
}

func TestCache_InvalidPath(t *testing.T) {
	invalidPath := filepath.Join(unusableDir(t), "cache.json")
	_, err := New(invalidPath)
	assert.Error(t, err)
}

func TestCache_Clear(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	c, err := New(cachePath)
	require.NoError(t, err)

	// Add multiple entries
	require.NoError(t, c.Set(&Entry{Path: "/path1", HierarchyHash: "hash1"}))
	require.NoError(t, c.Set(&Entry{Path: "/path2", HierarchyHash: "hash2"}))

	err = c.Clear()
	require.NoError(t, err)

	_, found1 := c.Get("/path1")
	_, found2 := c.Get("/path2")
	assert.False(t, found1)
	assert.False(t, found2)
}

func TestCache_ClearHierarchy(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	c, err := New(cachePath)
	require.NoError(t, err)

	// Add entries in a hierarchy
	baseDir := filepath.Join(tmpDir, "projects")
	subDir := filepath.Join(baseDir, "myapp")
	subSubDir := filepath.Join(subDir, "src")
	otherDir := filepath.Join(tmpDir, "other")
	setLiveEntries(t, c, baseDir, subDir, subSubDir, otherDir)

	// Clear hierarchy from subDir
	err = c.ClearHierarchy(subDir)
	require.NoError(t, err)

	// Entries in the hierarchy should be removed
	_, found := c.Get(subDir)
	assert.False(t, found)
	_, found = c.Get(subSubDir)
	assert.False(t, found)
	_, found = c.Get(baseDir) // Parent should also be removed
	assert.False(t, found)

	// Other dir should remain
	_, found = c.Get(otherDir)
	assert.True(t, found)
}

func TestCache_ClearHierarchy_RootDir(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	c, err := New(cachePath)
	require.NoError(t, err)

	// Add entries
	project := filepath.Join(tmpDir, "project")
	sub := filepath.Join(project, "sub")
	other := filepath.Join(tmpDir, "other")
	setLiveEntries(t, c, project, sub, other)

	// Clear hierarchy from project dir
	err = c.ClearHierarchy(project)
	require.NoError(t, err)

	// Project entries should be removed
	_, found := c.Get(project)
	assert.False(t, found)
	_, found = c.Get(sub)
	assert.False(t, found)

	// Other should remain
	_, found = c.Get(other)
	assert.True(t, found)
}

func TestIsWithin(t *testing.T) {
	tests := []struct {
		name     string
		parent   string
		child    string
		expected bool
	}{
		{
			name:     "direct parent",
			parent:   "/home/user",
			child:    "/home/user/project",
			expected: true,
		},
		{
			name:     "grandparent",
			parent:   "/home/user",
			child:    "/home/user/project/src",
			expected: true,
		},
		{
			name:     "not parent",
			parent:   "/home/user",
			child:    "/other/path",
			expected: false,
		},
		{
			name:     "same path",
			parent:   "/home/user",
			child:    "/home/user",
			expected: true,
		},
		{
			name:     "child is parent",
			parent:   "/home/user/project",
			child:    "/home/user",
			expected: false,
		},
		{
			// Regression: rel[:2] used to panic when the relative
			// path was a single character (1-char child basename)
			name:     "single-character child basename",
			parent:   "/home/user",
			child:    "/home/user/a",
			expected: true,
		},
		{
			// Regression: a name merely starting with ".." is not an
			// upward escape (Kubernetes mounts ConfigMaps under "..data")
			name:     "child named like ..data",
			parent:   "/home/user",
			child:    "/home/user/..data",
			expected: true,
		},
		{
			name:     "parent of the parent",
			parent:   "/home/user/project",
			child:    "/home/other",
			expected: false,
		},
		{
			name:     "single-character sibling",
			parent:   "/home/user/a",
			child:    "/home/user/b",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isWithin(tt.parent, tt.child)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestCache_DeleteWithSubdirs(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	c, err := New(cachePath)
	require.NoError(t, err)

	parentDir := filepath.Join(tmpDir, "user")
	childDir := filepath.Join(parentDir, "project")
	grandchildDir := filepath.Join(childDir, "subdir")
	siblingDir := filepath.Join(tmpDir, "other")
	setLiveEntries(t, c, parentDir, childDir, grandchildDir, siblingDir)

	// Delete child and its subdirectories
	err = c.DeleteWithSubdirs(childDir)
	require.NoError(t, err)

	// Parent should still exist
	_, found := c.Get(parentDir)
	assert.True(t, found, "Parent should still exist")

	// Child should be deleted
	_, found = c.Get(childDir)
	assert.False(t, found, "Child should be deleted")

	// Grandchild should be deleted
	_, found = c.Get(grandchildDir)
	assert.False(t, found, "Grandchild should be deleted")

	// Sibling should still exist
	_, found = c.Get(siblingDir)
	assert.True(t, found, "Sibling should still exist")
}

func TestCache_DeleteWithSubdirs_EmptyCache(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	c, err := New(cachePath)
	require.NoError(t, err)

	// Should not error on empty cache
	err = c.DeleteWithSubdirs("/home/user/project")
	require.NoError(t, err)
}

// TestCache_SymlinkedPathSharesOneEntry keeps the cache keyed the way auth
// identifies a directory: reaching a project through a symlink and through its
// target path is the same project, so it must not be computed twice.
func TestCache_SymlinkedPathSharesOneEntry(t *testing.T) {
	tmp := t.TempDir()
	target := filepath.Join(tmp, "project")
	link := filepath.Join(tmp, "link")
	require.NoError(t, os.Mkdir(target, 0o755))
	require.NoError(t, os.Symlink(target, link))

	c, err := New(filepath.Join(tmp, "cache.json"))
	require.NoError(t, err)

	require.NoError(t, c.Set(&Entry{Path: link, HierarchyHash: "h", Version: "v1"}))

	entry, found := c.Get(target)
	require.True(t, found, "the entry filed through the symlink must be found by the target path")
	assert.Equal(t, "h", entry.HierarchyHash)

	// And one entry, not two
	require.NoError(t, c.Set(&Entry{Path: target, HierarchyHash: "h2", Version: "v1"}))
	assert.Len(t, c.entries, 1)

	require.NoError(t, c.Delete(link))
	_, found = c.Get(target)
	assert.False(t, found, "deleting through either name removes the entry")
}

func TestNew_UnusableContentStartsOver(t *testing.T) {
	for name, content := range map[string]string{
		"null":        "null",
		"garbage":     "{not json",
		"null entry":  `{"/some/dir": null}`,
		"wrong shape": `["a", "b"]`,
		"empty file":  "",
	} {
		t.Run(name, func(t *testing.T) {
			cachePath := filepath.Join(t.TempDir(), "cache.json")
			require.NoError(t, os.WriteFile(cachePath, []byte(content), 0o600))

			c, err := New(cachePath)
			require.NoError(t, err, "a broken cache must not block the commands that use it")

			_, found := c.Get("/some/dir")
			assert.False(t, found)
			require.NoError(t, c.Set(&Entry{Path: "/test/path", Version: "1.0.0"}))

			reloaded, err := New(cachePath)
			require.NoError(t, err)
			_, found = reloaded.Get("/test/path")
			assert.True(t, found, "the rebuilt cache must be usable afterwards")
		})
	}
}

func TestNew_DiscardedReportsWhy(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "cache.json")
	require.NoError(t, os.WriteFile(cachePath, []byte("{not json"), 0o600))

	c, err := New(cachePath)
	require.NoError(t, err)
	assert.ErrorContains(t, c.Discarded(), cachePath)

	fresh, err := New(filepath.Join(t.TempDir(), "cache.json"))
	require.NoError(t, err)
	assert.NoError(t, fresh.Discarded())
}

// setLiveEntries creates each directory and stores a fresh entry for it:
// an entry for a directory that does not exist is pruned by the next Set
func setLiveEntries(t *testing.T, c *Cache, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, c.Set(&Entry{Path: dir, HierarchyHash: "hash", Timestamp: time.Now(), Version: "1.0.0"}))
	}
}

func TestCache_SetPrunesEntriesNoLongerWorthKeeping(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")
	c, err := New(cachePath)
	require.NoError(t, err)

	live := filepath.Join(tmpDir, "live")
	removed := filepath.Join(tmpDir, "removed")
	stale := filepath.Join(tmpDir, "stale")
	setLiveEntries(t, c, live, removed, stale)
	require.NoError(t, os.Remove(removed))
	c.entries[cacheKey(stale)].Timestamp = time.Now().Add(-maxEntryAge - time.Hour)

	// Any write is the occasion: the entry written is never the one dropped
	written := filepath.Join(tmpDir, "written")
	require.NoError(t, c.Set(&Entry{Path: written, HierarchyHash: "hash"}))

	reloaded, err := New(cachePath)
	require.NoError(t, err)
	for dir, kept := range map[string]bool{live: true, written: true, removed: false, stale: false} {
		_, found := reloaded.Get(dir)
		assert.Equal(t, kept, found, dir)
	}
}

func TestCache_WritesCompactJSON(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")
	c, err := New(cachePath)
	require.NoError(t, err)
	setLiveEntries(t, c, filepath.Join(tmpDir, "project"))

	data, err := os.ReadFile(cachePath)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "\n", "every exec reads the file whole: no indentation")
}

func TestNew_LoadsEntriesWrittenByEarlierVersions(t *testing.T) {
	// The file holds resolved paths (on macOS the temp dir is behind /private)
	tmpDir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	cachePath := filepath.Join(tmpDir, "cache.json")
	project := filepath.Join(tmpDir, "project")
	require.NoError(t, os.Mkdir(project, 0o755))

	// The cleanup bookkeeping earlier versions kept in each entry
	old := `{
  "PROJECT": {
    "path": "PROJECT",
    "timestamp": "2026-11-30T10:00:00Z",
    "version": "1.0.0",
    "local_only": false,
    "aliases": ["ll"],
    "functions": ["greet"],
    "env_vars": ["EDITOR"],
    "merged_aliases": {"ll": {"command": "ls -la"}},
    "merged_functions": {},
    "hierarchy_hash": "hash"
  }
}`
	require.NoError(t, os.WriteFile(cachePath, []byte(strings.ReplaceAll(old, "PROJECT", project)), 0o600))

	c, err := New(cachePath)
	require.NoError(t, err)
	require.NoError(t, c.Discarded())
	entry, found := c.Get(project)
	require.True(t, found)
	assert.Equal(t, "hash", entry.HierarchyHash)
	assert.Equal(t, "ls -la", entry.MergedAliases["ll"].Command)
}

// unusableDir returns a path no directory can be created at, root included:
// it is below a regular file
func unusableDir(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	return filepath.Join(file, "dir")
}
