package completion

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/NikitaCOEUR/dirvana/internal/fsutil"
	"github.com/goccy/go-yaml"
)

const (
	// DefaultRegistryVersion is the current version of the registry format
	DefaultRegistryVersion = "v1"
	// RegistryBaseURL is the base URL for downloading the registry
	RegistryBaseURL = "https://raw.githubusercontent.com/NikitaCOEUR/dirvana/main/registry"
	// RegistryTTL is how long to cache the registry before re-downloading
	RegistryTTL = 7 * 24 * time.Hour // 7 days
	// RegistryCacheTTL is how long to keep registry in memory cache
	RegistryCacheTTL = 5 * time.Minute // 5 minutes
	// MaxRegistrySize is the maximum size for downloaded registry (1MB)
	MaxRegistrySize = 1 * 1024 * 1024
	// MaxScriptSize is the maximum size for downloaded completion script (5MB)
	MaxScriptSize = 5 * 1024 * 1024

	// DownloadTimeout bounds a download that happens while the user is waiting
	// at the prompt: the registry is fetched during a completion, not ahead of
	// it. Fetching it takes 100-400ms on a working connection, so this leaves
	// room to spare - what it rules out is the unbounded wait of a network
	// that accepts the connection and never answers.
	DownloadTimeout = 2 * time.Second

	// DownloadRetryAfter is how long a network failure is remembered. Every
	// completion runs in its own process, so an in-memory note would be lost
	// and the timeout above paid again on every single keypress.
	DownloadRetryAfter = 10 * time.Minute
)

// errDownloadPaused reports that the network was tried recently and failed, so
// this completion will not wait on it again.
var errDownloadPaused = errors.New("download paused after a recent network failure")

// errAnswerPaused reports that this URL recently answered with something
// unusable, which asking again within DownloadRetryAfter would not change.
var errAnswerPaused = errors.New("download paused after a recent unusable answer")

// DevMode is set by ldflags during dev builds
// Production builds will have this as empty string
var DevMode = ""

// Registry resolves the external completion-scripts registry for one cache
// directory, holding its own HTTP client and in-memory cache instead of
// package-level globals.
type Registry struct {
	cacheDir string
	client   *http.Client
	baseURL  string
	// sourceRoot is the source tree a dev build runs from, holding the
	// registry/ it is developed against
	sourceRoot string

	mu           sync.RWMutex
	memConfig    *RegistryConfig
	memExpiresAt time.Time
}

// NewRegistry creates a Registry backed by the given cache directory
func NewRegistry(cacheDir string) *Registry {
	return &Registry{
		cacheDir: cacheDir,
		// Not http.DefaultClient: it has no timeout at all, and this runs
		// while the user waits at the prompt
		client:     &http.Client{Timeout: DownloadTimeout},
		baseURL:    RegistryBaseURL,
		sourceRoot: executableSourceRoot(),
	}
}

// executableSourceRoot is the directory above the one holding the running
// binary: the repository root for the bin/dirvana a dev build produces.
// The registry is located from the executable, never from the working
// directory - any cloned repository could otherwise ship a registry of its
// own, checksums included, and choose which script gets sourced.
func executableSourceRoot() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	// The binary may be reached through a link (the completion test image
	// links /usr/local/bin/dirvana to the build output)
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Dir(filepath.Dir(exe))
}

// RegistryConfig represents the external completion scripts registry
type RegistryConfig struct {
	Version     string                  `yaml:"version"`
	Description string                  `yaml:"description"`
	Tools       map[string]RegistryTool `yaml:"tools"`
}

// RegistryTool represents a tool in the registry
type RegistryTool struct {
	Description string         `yaml:"description"`
	Homepage    string         `yaml:"homepage"`
	Script      RegistryScript `yaml:"script"` // Single bash completion script
}

// RegistryScript represents a completion script
type RegistryScript struct {
	URL    string `yaml:"url"`
	SHA256 string `yaml:"sha256,omitempty"`
}

// Note: We don't maintain a hardcoded list of tools anymore.
// Instead, we auto-detect completion support using common patterns below.

// validateURL validates that a URL uses HTTPS. Downloaded scripts are
// executed through bash, so plain HTTP is only tolerated for loopback
// hosts (local development and tests).
func validateURL(rawURL string) error {
	// Parse URL
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}

	// Must have a host
	if u.Host == "" {
		return fmt.Errorf("URL must have a host")
	}

	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopbackHost(u.Hostname()) {
			return nil
		}
		return fmt.Errorf("URL must use HTTPS (plain HTTP is only allowed for localhost)")
	default:
		return fmt.Errorf("URL must use HTTPS scheme, got: %s", u.Scheme)
	}
}

// isLoopbackHost reports whether host is localhost or a loopback address
func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// downloadWithSizeLimit downloads data with a size limit
func (r *Registry) downloadWithSizeLimit(url string, maxSize int64) ([]byte, error) {
	if r.downloadRecentlyFailed() {
		return nil, errDownloadPaused
	}
	answerMarker := r.answerFailurePath(url)
	if markerIsRecent(answerMarker) {
		return nil, errAnswerPaused
	}

	resp, err := r.client.Get(url)
	if err != nil {
		// Only a transport failure counts: an HTTP error means the network is
		// fine and the answer simply is not there
		r.noteDownloadFailure()
		return nil, fmt.Errorf("failed to download: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	r.clearDownloadFailure()

	if resp.StatusCode != http.StatusOK {
		touchMarker(answerMarker)
		return nil, fmt.Errorf("failed to download: HTTP %d", resp.StatusCode)
	}

	// Check Content-Length if available
	if resp.ContentLength > maxSize {
		touchMarker(answerMarker)
		return nil, fmt.Errorf("content too large: %d bytes (max %d)", resp.ContentLength, maxSize)
	}

	// Read with size limit
	limitedReader := io.LimitReader(resp.Body, maxSize+1)
	data, err := io.ReadAll(limitedReader)
	if err != nil {
		return nil, fmt.Errorf("failed to read: %w", err)
	}

	// Check if we exceeded the limit
	if int64(len(data)) > maxSize {
		touchMarker(answerMarker)
		return nil, fmt.Errorf("content too large: exceeds %d bytes", maxSize)
	}

	_ = os.Remove(answerMarker)
	return data, nil
}

// downloadFailurePath is the marker recording that the network was tried and
// did not answer. Its modification time is the record.
func (r *Registry) downloadFailurePath() string {
	if r.cacheDir == "" {
		return ""
	}
	return filepath.Join(r.cacheDir, "completion-download-failed")
}

// answerFailurePath is the marker recording that url answered with
// something unusable: an HTTP error, an oversized body, a checksum mismatch.
// It is scoped to the URL, since the network itself works and the other
// downloads must go on.
func (r *Registry) answerFailurePath(url string) string {
	if r.cacheDir == "" {
		return ""
	}
	return filepath.Join(r.cacheDir, "completion-download-failed-"+computeHash([]byte(url))[:16])
}

// downloadRecentlyFailed reports whether the last attempt failed recently
// enough that trying again would just make the user wait for nothing.
func (r *Registry) downloadRecentlyFailed() bool {
	return markerIsRecent(r.downloadFailurePath())
}

func (r *Registry) noteDownloadFailure() {
	touchMarker(r.downloadFailurePath())
}

// markerIsRecent reports whether a failure marker was written less than
// DownloadRetryAfter ago
func markerIsRecent(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	// A marker from the future, left by a clock set back, must not stop the
	// downloads until the clock catches up with it
	return time.Since(info.ModTime()).Abs() < DownloadRetryAfter
}

// touchMarker records a failure; its modification time is the record
func touchMarker(path string) {
	if path != "" {
		_ = fsutil.AtomicWrite(path, nil, fsutil.StateFilePerm)
	}
}

func (r *Registry) clearDownloadFailure() {
	if path := r.downloadFailurePath(); path != "" {
		_ = os.Remove(path)
	}
}

// getRegistryPath returns the local cache path for the registry
//
//nolint:unparam // version parameter is kept for future registry format versioning
func getRegistryPath(cacheDir, version string) string {
	return filepath.Join(cacheDir, fmt.Sprintf("completion-registry-%s.yml", version))
}

// registryURL is where the registry of the given format version is published
func (r *Registry) registryURL(version string) string {
	return fmt.Sprintf("%s/%s/completion-scripts.yml", r.baseURL, version)
}

// downloadRegistry downloads the registry from GitHub
//
//nolint:unparam // version parameter is kept for future registry format versioning
func (r *Registry) downloadRegistry(version string) ([]byte, error) {
	downloadURL := r.registryURL(version)

	// Validate URL
	if err := validateURL(downloadURL); err != nil {
		return nil, fmt.Errorf("invalid registry URL: %w", err)
	}

	// Download with size limit
	data, err := r.downloadWithSizeLimit(downloadURL, MaxRegistrySize)
	if err != nil {
		return nil, fmt.Errorf("failed to download registry: %w", err)
	}

	return data, nil
}

// computeHash computes SHA256 hash of data
func computeHash(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

// localRegistryPath returns the registry of the source tree a dev build runs
// from, or "" when there is none
func (r *Registry) localRegistryPath(version string) string {
	if r.sourceRoot == "" {
		return ""
	}
	path := filepath.Join(r.sourceRoot, "registry", version, "completion-scripts.yml")
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

// Load loads the registry, using cache if valid
// Dev builds: Use local registry/ by default (override with DIRVANA_REGISTRY_MODE=remote)
// Prod builds: Always use remote registry (no local fallback)
func (r *Registry) Load() (*RegistryConfig, error) {
	// Check in-memory cache first
	r.mu.RLock()
	if r.memConfig != nil && time.Now().Before(r.memExpiresAt) {
		config := r.memConfig
		r.mu.RUnlock()
		return config, nil
	}
	r.mu.RUnlock()

	version := DefaultRegistryVersion

	// Try to load from local registry (dev mode)
	if config, ok := r.tryLoadLocalRegistry(version); ok {
		r.updateMemoryCache(config)
		return config, nil
	}

	// Try to load from cache
	registryPath := getRegistryPath(r.cacheDir, version)
	cached, cachedAt, cacheErr := readRegistryFile(registryPath)
	if cacheErr == nil && time.Since(cachedAt) < RegistryTTL {
		r.updateMemoryCache(cached)
		return cached, nil
	}

	// Download fresh registry
	config, err := r.fetchRegistry(version)
	if err != nil {
		// An expired registry still beats none
		if cacheErr == nil {
			r.updateMemoryCache(cached)
			return cached, nil
		}
		return nil, err
	}

	r.updateMemoryCache(config)
	return config, nil
}

// fetchRegistry downloads the registry and caches it
func (r *Registry) fetchRegistry(version string) (*RegistryConfig, error) {
	data, err := r.downloadRegistry(version)
	if err != nil {
		return nil, err
	}
	config, err := saveCachedRegistry(r.cacheDir, version, data)
	if err != nil {
		// Asking again on the next keypress would get the same answer
		touchMarker(r.answerFailurePath(r.registryURL(version)))
	}
	return config, err
}

// updateMemoryCache updates the in-memory registry cache
func (r *Registry) updateMemoryCache(config *RegistryConfig) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.memConfig = config
	r.memExpiresAt = time.Now().Add(RegistryCacheTTL)
}

// tryLoadLocalRegistry attempts to load registry from local filesystem (dev mode)
func (r *Registry) tryLoadLocalRegistry(version string) (*RegistryConfig, bool) {
	// Determine if we should use local registry
	useLocal := false
	if DevMode != "" {
		// Dev build: use local by default, unless explicitly set to remote
		useLocal = os.Getenv("DIRVANA_REGISTRY_MODE") != "remote"
	} else {
		// Prod build: never use local, unless explicitly forced (for testing)
		useLocal = os.Getenv("DIRVANA_REGISTRY_MODE") == "local"
	}

	if !useLocal {
		return nil, false
	}

	localPath := r.localRegistryPath(version)
	if localPath == "" {
		return nil, false
	}

	config, _, err := readRegistryFile(localPath)
	return config, err == nil
}

// readRegistryFile parses a registry file and reports when it was written,
// which is what its freshness is judged on
func readRegistryFile(path string) (*RegistryConfig, time.Time, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, time.Time{}, err
	}

	var config RegistryConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, time.Time{}, err
	}
	return &config, info.ModTime(), nil
}

// saveCachedRegistry parses registry data and saves it to cache. Data that
// does not parse is not saved: it would replace a registry that does.
func saveCachedRegistry(cacheDir, version string, data []byte) (*RegistryConfig, error) {
	var config RegistryConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("failed to parse registry: %w", err)
	}

	registryPath := getRegistryPath(cacheDir, version)

	// Create cache dir if needed
	if err := os.MkdirAll(filepath.Dir(registryPath), fsutil.StateDirPerm); err != nil {
		return nil, fmt.Errorf("failed to create cache dir: %w", err)
	}

	// Save registry to cache
	if err := fsutil.AtomicWrite(registryPath, data, fsutil.StateFilePerm); err != nil {
		return nil, fmt.Errorf("failed to cache registry: %w", err)
	}

	return &config, nil
}

// GetCompletionScriptPath returns the cache path for a completion script
func GetCompletionScriptPath(cacheDir, tool, shell string) string {
	return filepath.Join(completionScriptsDir(cacheDir, shell), tool)
}

// completionScriptsDir is where downloaded completion scripts for a shell live
func completionScriptsDir(cacheDir, shell string) string {
	return filepath.Join(cacheDir, "completion-scripts", shell)
}

// DownloadScript downloads a completion script from the registry config.
// Note: shell parameter is kept for backward compatibility but only "bash" is supported
//
//nolint:revive // shell parameter kept for API compatibility
func (r *Registry) DownloadScript(tool, shell string, registry *RegistryConfig) error {
	// Check if tool is in registry
	toolInfo, ok := registry.Tools[tool]
	if !ok {
		return fmt.Errorf("tool %s not found in registry", tool)
	}

	// Get the bash completion script
	if toolInfo.Script.URL == "" {
		return fmt.Errorf("no completion script available for %s", tool)
	}
	scriptInfo := toolInfo.Script

	// Validate URL
	if err := validateURL(scriptInfo.URL); err != nil {
		return fmt.Errorf("invalid script URL for %s: %w", tool, err)
	}

	// Fail closed: downloaded scripts are executed through bash, so an
	// entry without a checksum is refused rather than trusted
	if scriptInfo.SHA256 == "" {
		return fmt.Errorf("registry entry for %s has no sha256 checksum; refusing to execute unverified script", tool)
	}

	// Download script with size limit
	data, err := r.downloadWithSizeLimit(scriptInfo.URL, MaxScriptSize)
	if err != nil {
		return fmt.Errorf("failed to download script for %s: %w", tool, err)
	}

	// Verify checksum
	if hash := computeHash(data); hash != scriptInfo.SHA256 {
		touchMarker(r.answerFailurePath(scriptInfo.URL))
		return fmt.Errorf("checksum mismatch for %s: expected %s, got %s", tool, scriptInfo.SHA256, hash)
	}

	// Save script (always to bash location, regardless of shell parameter).
	// Scripts are sourced through bash -c, never executed directly,
	// so no execute bit is needed.
	scriptPath := GetCompletionScriptPath(r.cacheDir, tool, "bash")
	if err := os.MkdirAll(filepath.Dir(scriptPath), fsutil.StateDirPerm); err != nil {
		return fmt.Errorf("failed to create script dir: %w", err)
	}

	if err := fsutil.AtomicWrite(scriptPath, data, fsutil.StateFilePerm); err != nil {
		return fmt.Errorf("failed to save script: %w", err)
	}

	return nil
}
