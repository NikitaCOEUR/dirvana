// Package config handles loading and parsing of Dirvana configuration files.
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// AuthChecker defines the interface for checking directory authorization
type AuthChecker interface {
	IsAllowed(path string) (bool, error)
}

// SupportedConfigNames contains supported configuration file names (in order of preference)
var SupportedConfigNames = []string{
	".dirvana.yml",
	".dirvana.yaml",
	".dirvana.toml",
	".dirvana.json",
}

// FindConfigInDir returns the path of the config file in dir, or "" if none exists.
// When several supported names are present, the first match in SupportedConfigNames wins.
func FindConfigInDir(dir string) string {
	for _, name := range SupportedConfigNames {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

// HasLocalConfig checks if a directory has a local configuration file
func HasLocalConfig(dir string) bool {
	return FindConfigInDir(dir) != ""
}

const (
	// GlobalConfigName is the name of the global config file
	GlobalConfigName = "global.yml"
)

// cachedConfig stores a parsed config with its modification time and hash
type cachedConfig struct {
	err     error // why it could not be loaded
	config  *Config
	modTime time.Time
	size    int64
	hash    string
}

// describes reports whether the entry was made from the file as info shows it
func (c *cachedConfig) describes(info os.FileInfo) bool {
	return info.ModTime().Equal(c.modTime) && info.Size() == c.size
}

// hashContent returns the hex SHA-256 of a config file's content
func hashContent(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

// Loader handles loading and parsing configuration files
type Loader struct {
	// Cache for parsed configs with modtime validation
	parsedCache map[string]*cachedConfig
	// spent is the time parsing took so far: parseTimeout is for all the
	// configs of a directory together
	spent time.Duration
	// Mutex to protect cache access for thread safety
	mu sync.RWMutex
}

// New creates a new config loader
func New() *Loader {
	return &Loader{
		parsedCache: make(map[string]*cachedConfig),
	}
}

// FindConfigs finds all config directories from root to the given directory
// Implements ConfigProvider interface from context package
func (l *Loader) FindConfigs(dir string) []string {
	configFiles := FindConfigFiles(dir)
	var dirs []string
	for _, configFile := range configFiles {
		dirs = append(dirs, filepath.Dir(configFile))
	}
	return dirs
}

// IsLocalOnly checks if a directory's config has the local_only flag set
// Implements ConfigProvider interface from context package
func (l *Loader) IsLocalOnly(dir string) bool {
	configPath := FindConfigInDir(dir)
	if configPath == "" {
		return false
	}

	// Load caches by path and notices when the file changes
	cfg, err := l.Load(configPath)
	if err != nil {
		return false
	}
	return cfg.LocalOnly
}

// Load reads and parses a configuration file
func (l *Loader) Load(path string) (*Config, error) {
	// Get file info first (single stat call)
	fileInfo, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("failed to stat config file: %w", err)
	}

	// Check cache with read lock.
	// cached.config may be nil when Hash() populated the entry before any
	// Load() — a hash-only entry must not short-circuit parsing.
	l.mu.RLock()
	cached := l.parsedCache[path]
	l.mu.RUnlock()
	if cached != nil && (cached.config != nil || cached.err != nil) && cached.describes(fileInfo) {
		return cached.config, cached.err
	}

	// File was modified or not cached, need to load it
	// Read file once for both parsing and hashing
	data, err := readFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	l.mu.RLock()
	// Never nothing: a config that is quick to read is still read
	left := max(parseTimeout-l.spent, parseTimeout/20)
	l.mu.RUnlock()
	start := time.Now()
	cfg, _, err := parseWithin(left, path, data)
	if err != nil {
		cfg, err = nil, fmt.Errorf("failed to load config %s: %w", path, err)
	}

	// Cache the parsed config with write lock. An error too: export asks
	// several times, and each would wait for a file that is too slow.
	l.mu.Lock()
	l.spent += time.Since(start)
	l.parsedCache[path] = &cachedConfig{
		config:  cfg,
		err:     err,
		modTime: fileInfo.ModTime(),
		size:    fileInfo.Size(),
		hash:    hashContent(data),
	}
	l.mu.Unlock()

	return cfg, err
}

// Hash computes SHA-256 hash of a config file
func (l *Loader) Hash(path string) (string, error) {
	// Check if we have it cached with the same modtime and size
	fileInfo, err := os.Stat(path)
	if err != nil {
		return "", err
	}

	// Check cache with read lock
	l.mu.RLock()
	cached := l.parsedCache[path]
	l.mu.RUnlock()
	if cached != nil && cached.describes(fileInfo) {
		return cached.hash, nil
	}

	// Compute hash
	data, err := readFile(path)
	if err != nil {
		return "", err
	}

	hashStr := hashContent(data)

	// Any entry here is missing or describes an older file, so its config
	// is stale too: replace it whole, and Load will reparse.
	l.mu.Lock()
	l.parsedCache[path] = &cachedConfig{
		hash:    hashStr,
		modTime: fileInfo.ModTime(),
		size:    fileInfo.Size(),
	}
	l.mu.Unlock()

	return hashStr, nil
}

// UserConfigHome returns the base directory of per-user configuration:
// $XDG_CONFIG_HOME, or ~/.config when it is unset or empty. Other tools (fish
// among them) resolve their own config the same way, so files written for
// them must be placed from here too.
func UserConfigHome() (string, error) {
	if configHome := UserEnv("XDG_CONFIG_HOME"); configHome != "" {
		return configHome, nil
	}
	home := UserEnv("HOME")
	if home == "" {
		var err error
		if home, err = os.UserHomeDir(); err != nil {
			return "", fmt.Errorf("failed to get home directory: %w", err)
		}
	}
	return filepath.Join(home, ".config"), nil
}

// UserEnv reads a variable as it is without the project loaded in the shell.
// The shell package, which knows what that is, sets it.
var UserEnv = os.Getenv

// Dir returns dirvana's configuration directory, which holds the global
// config and the shell hook files.
func Dir() (string, error) {
	configHome, err := UserConfigHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(configHome, "dirvana"), nil
}

// GetGlobalConfigPath returns the path to the global config file
func GetGlobalConfigPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, GlobalConfigName), nil
}

// FindConfigFiles searches for config files from current dir up to root
// Returns paths in order from root to leaf (for proper merging)
func FindConfigFiles(startDir string) []string {
	var configs []string
	currentDir := startDir

	// Walk up directory tree
	for {
		if path := FindConfigInDir(currentDir); path != "" {
			configs = append(configs, path)
		}

		// Move up to parent directory
		parent := filepath.Dir(currentDir)
		if parent == currentDir {
			// Reached root
			break
		}
		currentDir = parent
	}

	// Reverse to get root-to-leaf order
	slices.Reverse(configs)

	return configs
}

// LoadHierarchyWithAuth loads and merges all configs from global to current directory
// with authorization checks for each directory in the hierarchy
// Order: global config → root → ... → parent → current
func (l *Loader) LoadHierarchyWithAuth(dir string, auth AuthChecker) (*Config, []string, error) {
	// First pass: load the authorized local configs (root → leaf).
	// A local_only config discards everything above it, matching
	// core.ActiveConfigChain ("only use this directory's config").
	type loadedConfig struct {
		path string
		cfg  *Config
	}
	var chain []loadedConfig

	for _, path := range FindConfigFiles(dir) {
		configDir := filepath.Dir(path)

		// If auth checker is provided, verify authorization for this directory
		if auth != nil {
			allowed, err := auth.IsAllowed(configDir)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to check authorization for %s: %w", configDir, err)
			}
			if !allowed {
				// Skip unauthorized config files
				continue
			}
		}

		cfg, err := l.Load(path)
		if err != nil {
			return nil, nil, err
		}

		if cfg.LocalOnly {
			// local_only discards parent configs (children below still merge)
			chain = chain[:0]
		}
		chain = append(chain, loadedConfig{path: path, cfg: cfg})
	}

	// The global config applies unless any config of the effective chain
	// opts out with ignore_global
	ignoreGlobal := false
	for _, lc := range chain {
		if lc.cfg.IgnoreGlobal {
			ignoreGlobal = true
			break
		}
	}

	var allConfigFiles []string
	var merged *Config

	if !ignoreGlobal {
		globalPath, err := GetGlobalConfigPath()
		if err == nil {
			if _, statErr := os.Stat(globalPath); statErr == nil {
				if globalCfg, loadErr := l.Load(globalPath); loadErr == nil {
					merged = globalCfg
					allConfigFiles = append(allConfigFiles, globalPath)
				}
				// If global config is invalid, just skip it - user can still use local configs
			}
		}
	}

	// If no local configs and no global config, return empty config
	if len(chain) == 0 && merged == nil {
		return newConfig(), nil, nil
	}

	// Second pass: merge root → leaf on top of the global config
	for _, lc := range chain {
		if merged == nil {
			merged = lc.cfg
		} else {
			merged = Merge(merged, lc.cfg)
		}
		allConfigFiles = append(allConfigFiles, lc.path)
	}

	return merged, allConfigFiles, nil
}
