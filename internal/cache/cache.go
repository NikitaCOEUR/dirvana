// Package cache provides persistent and in-memory caching for Dirvana configuration.
package cache

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/NikitaCOEUR/dirvana/internal/fsutil"
)

// Entry represents a cached configuration entry
type Entry struct {
	Path      string    `json:"path"`
	Timestamp time.Time `json:"timestamp"`
	Version   string    `json:"version"`
	LocalOnly bool      `json:"local_only"`

	// Merged configuration snapshot for fast completion/exec:
	// the result after applying hierarchy, auth, global config, etc.
	// Full alias specs are stored so exec keeps conditions (when/else)
	// and completion overrides. No omitempty: an empty non-nil map is
	// the marker that a merged snapshot exists.
	MergedAliases   map[string]config.AliasConfig `json:"merged_aliases"`
	MergedFunctions map[string]string             `json:"merged_functions"`
	// Hash of the full hierarchy (all config files that contributed to the merge)
	// Format: "hash1:hash2:hash3:..." from global, then root to leaf
	HierarchyHash string `json:"hierarchy_hash,omitempty"`
}

// maxEntryAge is how long an entry is kept without being rewritten. Entries
// are added for every directory visited and nothing else removes them, so
// without a limit the file - read whole by every exec - grows for ever. A
// dropped entry is rebuilt the next time its directory is used.
const maxEntryAge = 30 * 24 * time.Hour

// Cache manages persistent and in-memory cache
type Cache struct {
	path    string
	mu      sync.RWMutex
	entries map[string]*Entry
	// discarded is why the file's content was thrown away, if it was
	discarded error
}

// New creates a new cache instance
func New(path string) (*Cache, error) {
	c := &Cache{
		path:    path,
		entries: make(map[string]*Entry),
	}

	// Ensure directory exists
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, fsutil.StateDirPerm); err != nil {
		return nil, err
	}

	// Load existing cache if it exists
	if err := c.load(); err != nil && !os.IsNotExist(err) {
		return nil, err
	}

	return c, nil
}

// Discarded returns why the cache file's content could not be used and was
// started over empty, or nil when it was read (or did not exist yet)
func (c *Cache) Discarded() error {
	return c.discarded
}

// Get retrieves an entry from cache
func (c *Cache) Get(path string) (*Entry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	entry, found := c.entries[cacheKey(path)]
	return entry, found
}

// cacheKey is how a directory is identified here: the same identity auth uses,
// so reaching a project through a symlink and through its real path shares one
// entry instead of building two.
func cacheKey(path string) string {
	return fsutil.ResolvePath(path)
}

// Set stores an entry in cache and persists it. Entries that are no longer
// worth keeping go in the same write: Set is what makes the cache grow.
func (c *Cache) Set(entry *Entry) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	// The stored path is keyed the same way, so the hierarchy walks below
	// compare like with like
	entry.Path = cacheKey(entry.Path)
	c.prune(time.Now())
	c.entries[entry.Path] = entry
	return c.persist()
}

// prune drops the entries of directories that are gone and those older than
// maxEntryAge
func (c *Cache) prune(now time.Time) {
	for path, entry := range c.entries {
		if now.Sub(entry.Timestamp) > maxEntryAge {
			delete(c.entries, path)
			continue
		}
		if _, err := os.Stat(path); os.IsNotExist(err) {
			delete(c.entries, path)
		}
	}
}

// Delete removes an entry from cache
func (c *Cache) Delete(path string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.entries, cacheKey(path))
	return c.persist()
}

// Clear removes all entries from cache
func (c *Cache) Clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.entries = make(map[string]*Entry)
	return c.persist()
}

// ClearHierarchy removes cache entries for the given directory and its hierarchy
func (c *Cache) ClearHierarchy(dir string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	dir = cacheKey(dir)

	// Track which entries to delete
	toDelete := []string{}

	for path := range c.entries {
		// Delete if path is the directory or is within its hierarchy
		cleanPath := fsutil.NormalizePath(path)
		if cleanPath == dir || isParentOf(dir, cleanPath) || isParentOf(cleanPath, dir) {
			toDelete = append(toDelete, path)
		}
	}

	// Delete the entries
	for _, path := range toDelete {
		delete(c.entries, path)
	}

	return c.persist()
}

// DeleteWithSubdirs removes cache entries for the given directory and all its subdirectories
// This is useful when revoking authorization - we want to invalidate the revoked directory
// and all subdirectories, but not parent directories
func (c *Cache) DeleteWithSubdirs(dir string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	dir = cacheKey(dir)

	// Track which entries to delete
	toDelete := []string{}

	for path := range c.entries {
		// Delete if path is the directory or is a subdirectory
		cleanPath := fsutil.NormalizePath(path)
		if cleanPath == dir || isParentOf(dir, cleanPath) {
			toDelete = append(toDelete, path)
		}
	}

	// Delete the entries
	for _, path := range toDelete {
		delete(c.entries, path)
	}

	return c.persist()
}

// isParentOf checks if parent is a parent directory of child
func isParentOf(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	// Child is strictly under parent when the relative path is neither
	// "." (same directory) nor escapes upward with "..". Only a whole ".."
	// element escapes: "..data" (as Kubernetes mounts ConfigMaps) is an
	// ordinary subdirectory.
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// load reads cache from disk
func (c *Cache) load() error {
	data, err := os.ReadFile(c.path)
	if err != nil {
		return err
	}

	// A cache only saves work: content that cannot be used is rebuilt
	// rather than failing export, exec and even 'dirvana clean' until
	// someone deletes the file by hand
	var entries map[string]*Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		c.discarded = fmt.Errorf("unreadable cache %s: %w", c.path, err)
		return nil
	}

	// "null" decodes to a nil map and a null entry to a nil pointer: both
	// would make a later Set or Get panic
	for path, entry := range entries {
		if entry != nil {
			c.entries[path] = entry
		}
	}
	return nil
}

// persist writes cache to disk. Compact: nobody reads the file but dirvana,
// which reads it whole on every exec.
func (c *Cache) persist() error {
	data, err := json.Marshal(c.entries)
	if err != nil {
		return err
	}

	return fsutil.AtomicWrite(c.path, data, fsutil.StateFilePerm)
}
