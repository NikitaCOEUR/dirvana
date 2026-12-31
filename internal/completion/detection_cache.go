package completion

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/NikitaCOEUR/dirvana/internal/fsutil"
)

// CacheEntry stores completer type with timestamp for TTL
type CacheEntry struct {
	CompleterType string    `json:"completer_type"`
	Timestamp     time.Time `json:"timestamp"`
	// File is what the tool's name led to. The same name is another program
	// in another project, maybe a script that must not be run on a TAB
	File string `json:"file,omitempty"`
	// Version is that of the detection. In use, an entry never expires: one
	// made when another completer was preferred would stay
	Version int `json:"version,omitempty"`
}

// detectionVersion changes when a tool can be given another completer
const detectionVersion = 2

// toolFile identifies the file a tool runs, "" when there is none
func toolFile(tool string) string {
	path, err := exec.LookPath(tool)
	if err != nil {
		return ""
	}
	if path, err = filepath.Abs(path); err != nil {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s %d %d", path, info.Size(), info.ModTime().UnixNano())
}

// DetectionCache persists which completer type works for each tool
// Only successful completions are cached, with a TTL to allow re-detection
type DetectionCache struct {
	mu       sync.RWMutex
	path     string
	cache    map[string]CacheEntry
	modified bool
	ttl      time.Duration
}

// detectionCachePath is where the detection cache of a cache directory lives
func detectionCachePath(cacheDir string) string {
	return filepath.Join(cacheDir, "completion-detection.json")
}

// NewDetectionCache creates or loads a detection cache with a 24h TTL.
// A missing, unreadable or corrupt cache file yields an empty cache —
// detection results are always recomputable, so this never fails.
func NewDetectionCache(cachePath string) *DetectionCache {
	c := &DetectionCache{
		path:  cachePath,
		cache: make(map[string]CacheEntry),
		ttl:   24 * time.Hour,
	}

	if err := c.load(); err != nil {
		// Reset in case of a partially decoded corrupt file
		c.cache = make(map[string]CacheEntry)
	}

	return c
}

// Get returns the completer type for a tool, or empty string if not cached or expired
func (c *DetectionCache) Get(tool string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()

	entry, ok := c.cache[tool]
	if !ok {
		return ""
	}

	// Check if entry is expired, or about another file
	if entry.Version != detectionVersion || time.Since(entry.Timestamp) > c.ttl || entry.File != toolFile(tool) {
		return ""
	}

	return entry.CompleterType
}

// Set stores the completer type for a tool with current timestamp
func (c *DetectionCache) Set(tool string, completerType string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	// Setting what is already known renews the entry, so that a detection
	// in use never ages out - but only past half its TTL, which keeps it
	// alive without writing the file on every completion
	file := toolFile(tool)
	if existing, ok := c.cache[tool]; ok && existing.CompleterType == completerType && existing.File == file && existing.Version == detectionVersion &&
		time.Since(existing.Timestamp) < c.ttl/2 {
		return
	}

	c.cache[tool] = CacheEntry{
		CompleterType: completerType,
		Timestamp:     time.Now(),
		File:          file,
		Version:       detectionVersion,
	}
	c.modified = true
}

// Save persists the cache to disk if it was modified
func (c *DetectionCache) Save() error {
	c.mu.RLock()
	if !c.modified {
		c.mu.RUnlock()
		return nil // Nothing to save
	}
	c.mu.RUnlock()

	c.mu.Lock()
	defer c.mu.Unlock()

	// Ensure directory exists
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, fsutil.StateDirPerm); err != nil {
		return err
	}

	// Marshal cache to JSON
	data, err := json.Marshal(c.cache)
	if err != nil {
		return err
	}

	// Write to file
	if err := fsutil.AtomicWrite(c.path, data, fsutil.StateFilePerm); err != nil {
		return err
	}

	c.modified = false
	return nil
}

// load reads the cache from disk
func (c *DetectionCache) load() error {
	data, err := os.ReadFile(c.path)
	if err != nil {
		return err
	}

	if err := json.Unmarshal(data, &c.cache); err != nil {
		return err
	}
	if c.cache == nil {
		// "null" decodes to a nil map, which a later Set would panic on
		return errors.New("no detections in cache file")
	}
	return nil
}
