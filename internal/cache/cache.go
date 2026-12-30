// Package cache keeps the merged configuration of the directories visited.
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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
// are added for every directory visited and nothing else removes them. A
// dropped entry is rebuilt the next time its directory is used.
const maxEntryAge = 30 * 24 * time.Hour

// pruneEvery is how often old entries are looked for, which reads them all
const pruneEvery = 24 * time.Hour

const (
	// entryExt ends the name of an entry's file
	entryExt = ".json"
	// prunedMark is the file whose date is that of the last pruning
	prunedMark = ".pruned"
	// formerFile is what versions up to 0.12 kept every entry in, next to
	// where the cache is now
	formerFile = "cache.json"
)

// Cache keeps one file per directory. Every exec and every cd reads the entry
// of one directory: a single file for all of them would make each alias pay
// for all the directories visited in a month, and two shells writing at once
// lose an entry.
type Cache struct {
	dir string
}

// New returns the cache kept in the given directory, created if needed. With
// an error, which says why nothing can be kept, comes a cache that is always
// empty: whoever only wants to save work can go on with it.
func New(dir string) (*Cache, error) {
	return &Cache{dir: dir}, os.MkdirAll(dir, fsutil.StateDirPerm)
}

// cacheKey is how a directory is identified here: the same identity auth uses,
// so reaching a project through a symlink and through its real path shares one
// entry instead of building two.
func cacheKey(path string) string {
	return fsutil.ResolvePath(path)
}

// file returns the file of the entry with the given key
func (c *Cache) file(key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:16])+entryExt)
}

// Get retrieves the entry of a directory. A cache only saves work: a file that
// cannot be used counts as none, and is written again.
func (c *Cache) Get(path string) (*Entry, bool) {
	key := cacheKey(path)
	entry := readEntry(c.file(key))
	if entry == nil || entry.Path != key {
		return nil, false
	}
	return entry, true
}

// readEntry returns the entry in a file, nil when there is none to use
func readEntry(file string) *Entry {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var entry *Entry
	if json.Unmarshal(data, &entry) != nil {
		return nil
	}
	return entry
}

// Set stores an entry. Entries that are no longer worth keeping are dropped
// on the way, once in a while: Set is what makes the cache grow.
func (c *Cache) Set(entry *Entry) error {
	entry.Path = cacheKey(entry.Path)
	c.prune(time.Now())
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	return fsutil.AtomicWrite(c.file(entry.Path), data, fsutil.StateFilePerm)
}

// prune drops the entries of directories that are gone and those older than
// maxEntryAge, unless that was done lately. Best effort: it only saves space.
func (c *Cache) prune(now time.Time) {
	mark := filepath.Join(c.dir, prunedMark)
	if info, err := os.Stat(mark); err == nil && now.Sub(info.ModTime()).Abs() < pruneEvery {
		return
	}
	if os.WriteFile(mark, nil, fsutil.StateFilePerm) != nil || os.Chtimes(mark, now, now) != nil {
		return
	}
	_ = c.deleteIf(func(entry *Entry) bool {
		if now.Sub(entry.Timestamp) > maxEntryAge {
			return true
		}
		_, err := os.Stat(entry.Path)
		return errors.Is(err, fs.ErrNotExist)
	})
	if former := filepath.Join(filepath.Dir(c.dir), formerFile); former != c.dir {
		if info, err := os.Lstat(former); err == nil && info.Mode().IsRegular() {
			_ = os.Remove(former)
		}
	}
}

// deleteIf removes the entries drop is true for, and the files that hold none
func (c *Cache) deleteIf(drop func(*Entry) bool) error {
	files, err := c.files()
	if err != nil {
		return err
	}
	var failed error
	for _, file := range files {
		if entry := readEntry(file); entry == nil || drop(entry) {
			failed = errors.Join(failed, remove(file))
		}
	}
	return failed
}

// files returns the files of all entries
func (c *Cache) files() ([]string, error) {
	found, err := os.ReadDir(c.dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range found {
		if strings.HasSuffix(f.Name(), entryExt) {
			files = append(files, filepath.Join(c.dir, f.Name()))
		}
	}
	return files, nil
}

// remove deletes a file, which another shell may have done already
func remove(file string) error {
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Delete removes the entry of a directory
func (c *Cache) Delete(path string) error {
	return remove(c.file(cacheKey(path)))
}

// Clear removes all entries
func (c *Cache) Clear() error {
	return c.deleteIf(func(*Entry) bool { return true })
}

// ClearHierarchy removes the entries of a directory, of those above it and of
// those below
func (c *Cache) ClearHierarchy(dir string) error {
	dir = cacheKey(dir)
	return c.deleteIf(func(entry *Entry) bool {
		return isWithin(dir, entry.Path) || isWithin(entry.Path, dir)
	})
}

// DeleteWithSubdirs removes the entries of a directory and of all its
// subdirectories: those a revoked authorization no longer applies to
func (c *Cache) DeleteWithSubdirs(dir string) error {
	dir = cacheKey(dir)
	return c.deleteIf(func(entry *Entry) bool {
		return isWithin(dir, entry.Path)
	})
}

// Usage returns how many entries there are, and the space they take
func (c *Cache) Usage() (entries int, size int64) {
	files, _ := c.files()
	for _, file := range files {
		if info, err := os.Stat(file); err == nil {
			entries++
			size += info.Size()
		}
	}
	return entries, size
}

// isWithin checks if child is parent itself or somewhere below it
func isWithin(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	// Child is outside when the relative path escapes upward. Only a whole
	// ".." element does: "..data" (as Kubernetes mounts ConfigMaps) is an
	// ordinary subdirectory.
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
