package cache

import (
	"os"
	"path/filepath"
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
		Path:      "/test/path",
		Hash:      "abc123",
		Timestamp: time.Now(),
		Version:   "1.0.0",
		LocalOnly: false,
	}

	err = c.Set(entry)
	require.NoError(t, err)

	// Verify it was set
	got, found := c.Get("/test/path")
	assert.True(t, found)
	assert.Equal(t, entry.Hash, got.Hash)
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
		Path: "/test/path",
		Hash: "abc123",
	}
	require.NoError(t, c.Set(entry))

	got, found := c.Get("/test/path")
	assert.True(t, found)
	assert.Equal(t, "abc123", got.Hash)
}

func TestCache_Delete(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	c, err := New(cachePath)
	require.NoError(t, err)

	entry := &Entry{Path: "/test/path", Hash: "abc123"}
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
		Path:    "/test/path",
		Hash:    "abc123",
		Version: "1.0.0",
	}
	require.NoError(t, c1.Set(entry))

	// Create new cache instance from same file
	c2, err := New(cachePath)
	require.NoError(t, err)

	got, found := c2.Get("/test/path")
	assert.True(t, found)
	assert.Equal(t, entry.Hash, got.Hash)
}

func TestCache_InvalidPath(t *testing.T) {
	invalidPath := filepath.Join("/nonexistent", "path", "cache.json")
	_, err := New(invalidPath)
	assert.Error(t, err)
}

func TestCache_Clear(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	c, err := New(cachePath)
	require.NoError(t, err)

	// Add multiple entries
	require.NoError(t, c.Set(&Entry{Path: "/path1", Hash: "hash1"}))
	require.NoError(t, c.Set(&Entry{Path: "/path2", Hash: "hash2"}))

	err = c.Clear()
	require.NoError(t, err)

	_, found1 := c.Get("/path1")
	_, found2 := c.Get("/path2")
	assert.False(t, found1)
	assert.False(t, found2)
}

func TestCache_IsValid(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	c, err := New(cachePath)
	require.NoError(t, err)

	entry := &Entry{
		Path:      "/test/path",
		Hash:      "abc123",
		Version:   "1.0.0",
		Timestamp: time.Now(),
	}
	require.NoError(t, c.Set(entry))

	// Same hash should be valid
	valid := c.IsValid("/test/path", "abc123", "1.0.0")
	assert.True(t, valid)

	// Different hash should be invalid
	valid = c.IsValid("/test/path", "different", "1.0.0")
	assert.False(t, valid)

	// Different version should be invalid
	valid = c.IsValid("/test/path", "abc123", "2.0.0")
	assert.False(t, valid)

	// Non-existent path should be invalid
	valid = c.IsValid("/non/existent", "abc123", "1.0.0")
	assert.False(t, valid)
}

func TestCache_ClearHierarchy(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	c, err := New(cachePath)
	require.NoError(t, err)

	// Add entries in a hierarchy
	baseDir := "/home/user/projects"
	subDir := "/home/user/projects/myapp"
	subSubDir := "/home/user/projects/myapp/src"
	otherDir := "/home/user/other"

	require.NoError(t, c.Set(&Entry{Path: baseDir, Hash: "hash1"}))
	require.NoError(t, c.Set(&Entry{Path: subDir, Hash: "hash2"}))
	require.NoError(t, c.Set(&Entry{Path: subSubDir, Hash: "hash3"}))
	require.NoError(t, c.Set(&Entry{Path: otherDir, Hash: "hash4"}))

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
	require.NoError(t, c.Set(&Entry{Path: "/home/user/project", Hash: "hash1"}))
	require.NoError(t, c.Set(&Entry{Path: "/home/user/project/sub", Hash: "hash2"}))
	require.NoError(t, c.Set(&Entry{Path: "/other", Hash: "hash3"}))

	// Clear hierarchy from project dir
	err = c.ClearHierarchy("/home/user/project")
	require.NoError(t, err)

	// Project entries should be removed
	_, found := c.Get("/home/user/project")
	assert.False(t, found)
	_, found = c.Get("/home/user/project/sub")
	assert.False(t, found)

	// Other should remain
	_, found = c.Get("/other")
	assert.True(t, found)
}

func TestIsParentOf(t *testing.T) {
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
			expected: false,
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
			result := isParentOf(tt.parent, tt.child)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestCache_DeleteWithSubdirs(t *testing.T) {
	tmpDir := t.TempDir()
	cachePath := filepath.Join(tmpDir, "cache.json")

	c, err := New(cachePath)
	require.NoError(t, err)

	// Create entries for parent, child, grandchild, and sibling
	parent := &Entry{
		Path:      "/home/user",
		Hash:      "hash1",
		Timestamp: time.Now(),
		Version:   "1.0.0",
	}
	child := &Entry{
		Path:      "/home/user/project",
		Hash:      "hash2",
		Timestamp: time.Now(),
		Version:   "1.0.0",
	}
	grandchild := &Entry{
		Path:      "/home/user/project/subdir",
		Hash:      "hash3",
		Timestamp: time.Now(),
		Version:   "1.0.0",
	}
	sibling := &Entry{
		Path:      "/home/other",
		Hash:      "hash4",
		Timestamp: time.Now(),
		Version:   "1.0.0",
	}

	require.NoError(t, c.Set(parent))
	require.NoError(t, c.Set(child))
	require.NoError(t, c.Set(grandchild))
	require.NoError(t, c.Set(sibling))

	// Delete child and its subdirectories
	err = c.DeleteWithSubdirs("/home/user/project")
	require.NoError(t, err)

	// Parent should still exist
	_, found := c.Get("/home/user")
	assert.True(t, found, "Parent should still exist")

	// Child should be deleted
	_, found = c.Get("/home/user/project")
	assert.False(t, found, "Child should be deleted")

	// Grandchild should be deleted
	_, found = c.Get("/home/user/project/subdir")
	assert.False(t, found, "Grandchild should be deleted")

	// Sibling should still exist
	_, found = c.Get("/home/other")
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

	require.NoError(t, c.Set(&Entry{Path: link, Hash: "h", Version: "v1"}))

	entry, found := c.Get(target)
	require.True(t, found, "the entry filed through the symlink must be found by the target path")
	assert.Equal(t, "h", entry.Hash)
	assert.True(t, c.IsValid(target, "h", "v1"))

	// And one entry, not two
	require.NoError(t, c.Set(&Entry{Path: target, Hash: "h2", Version: "v1"}))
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
