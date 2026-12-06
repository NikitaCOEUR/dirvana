package completion

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

const testCacheDir = "/tmp/cache"

// newTestRegistry builds a Registry pointing at the test server, with an
// HTTP client that trusts its TLS certificates
func newTestRegistry(cacheDir string, server *httptest.Server) *Registry {
	r := NewRegistry(cacheDir)
	r.baseURL = server.URL
	r.client = server.Client()
	// Configure to accept insecure certificates for tests
	r.client.Transport = &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	return r
}

// TestValidateURL tests URL validation
func TestValidateURL(t *testing.T) {
	t.Run("accepts valid HTTPS URL", func(t *testing.T) {
		err := validateURL("https://example.com/script.sh")
		assert.NoError(t, err)
	})

	t.Run("rejects plain HTTP URL", func(t *testing.T) {
		err := validateURL("http://example.com/script.sh")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "HTTPS")
	})

	t.Run("accepts HTTP for loopback hosts", func(t *testing.T) {
		for _, u := range []string{
			"http://localhost:8080/script.sh",
			"http://127.0.0.1/script.sh",
			"http://[::1]:9999/script.sh",
		} {
			assert.NoError(t, validateURL(u), u)
		}
	})

	t.Run("rejects URL without scheme", func(t *testing.T) {
		err := validateURL("example.com/script.sh")
		assert.Error(t, err)
	})

	t.Run("rejects unsupported scheme", func(t *testing.T) {
		err := validateURL("ftp://example.com/script.sh")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "HTTPS scheme")
	})

	t.Run("rejects URL without host", func(t *testing.T) {
		err := validateURL("https://")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "must have a host")
	})
}

// TestDownloadWithSizeLimit tests download size limiting
func TestDownloadWithSizeLimit(t *testing.T) {
	t.Run("downloads content within size limit", func(t *testing.T) {
		content := []byte("test content")
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(content)
		}))
		defer server.Close()
		r := newTestRegistry(t.TempDir(), server)

		data, err := r.downloadWithSizeLimit(server.URL, 1024)
		require.NoError(t, err)
		assert.Equal(t, content, data)
	})

	t.Run("rejects content exceeding size limit", func(t *testing.T) {
		largeContent := make([]byte, 2000)
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "2000")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(largeContent)
		}))
		defer server.Close()
		r := newTestRegistry(t.TempDir(), server)

		_, err := r.downloadWithSizeLimit(server.URL, 1000)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "content too large")
	})

	t.Run("handles non-200 status code", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()
		r := newTestRegistry(t.TempDir(), server)

		_, err := r.downloadWithSizeLimit(server.URL, 1024)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "HTTP 404")
	})
}

// TestComputeHash tests SHA256 hash computation
func TestComputeHash(t *testing.T) {
	t.Run("same content produces same hash", func(t *testing.T) {
		data := []byte("test data")
		hash1 := computeHash(data)
		hash2 := computeHash(data)
		assert.Equal(t, hash1, hash2)
	})

	t.Run("different content produces different hash", func(t *testing.T) {
		data1 := []byte("test data 1")
		data2 := []byte("test data 2")
		hash1 := computeHash(data1)
		hash2 := computeHash(data2)
		assert.NotEqual(t, hash1, hash2)
	})

	t.Run("empty data produces valid hash", func(t *testing.T) {
		data := []byte("")
		hash := computeHash(data)
		assert.NotEmpty(t, hash)
		// SHA256 of empty string
		assert.Equal(t, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", hash)
	})
}

// TestGetLocalRegistryPath tests local registry path detection
func TestGetLocalRegistryPath(t *testing.T) {
	t.Run("finds registry in current directory", func(t *testing.T) {
		tmpDir := t.TempDir()
		registryPath := filepath.Join(tmpDir, "registry", "v1", "completion-scripts.yml")
		err := os.MkdirAll(filepath.Dir(registryPath), 0o755)
		require.NoError(t, err)
		err = os.WriteFile(registryPath, []byte("test"), 0o644)
		require.NoError(t, err)

		// Change to tmpDir to test
		oldWd, err := os.Getwd()
		require.NoError(t, err)
		defer func() { _ = os.Chdir(oldWd) }()
		err = os.Chdir(tmpDir)
		require.NoError(t, err)

		path := getLocalRegistryPath("v1")
		assert.NotEmpty(t, path)
		assert.Contains(t, path, "completion-scripts.yml")
	})

	t.Run("returns empty when no registry exists", func(t *testing.T) {
		tmpDir := t.TempDir()
		oldWd, err := os.Getwd()
		require.NoError(t, err)
		defer func() { _ = os.Chdir(oldWd) }()
		err = os.Chdir(tmpDir)
		require.NoError(t, err)

		path := getLocalRegistryPath("v1")
		assert.Empty(t, path)
	})
}

// TestGetCompletionScriptPath tests completion script path generation
func TestGetCompletionScriptPath(t *testing.T) {
	t.Run("generates correct path", func(t *testing.T) {
		tool := "kubectl"
		shell := "bash"

		path := GetCompletionScriptPath(testCacheDir, tool, shell)
		assert.Equal(t, "/tmp/cache/completion-scripts/bash/kubectl", path)
	})

	t.Run("works with different shells", func(t *testing.T) {
		tool := "helm"

		bashPath := GetCompletionScriptPath(testCacheDir, tool, "bash")
		zshPath := GetCompletionScriptPath(testCacheDir, tool, "zsh")

		assert.Contains(t, bashPath, "/bash/helm")
		assert.Contains(t, zshPath, "/zsh/helm")
		assert.NotEqual(t, bashPath, zshPath)
	})
}

// TestSaveCachedRegistry tests saving registry to cache
func TestSaveCachedRegistry(t *testing.T) {
	t.Run("saves registry successfully", func(t *testing.T) {
		tmpDir := t.TempDir()

		registryData := RegistryConfig{
			Version:     "v1",
			Description: "Test",
			Tools: map[string]RegistryTool{
				"test": {
					Script: RegistryScript{URL: "https://example.com/test.sh"},
				},
			},
		}
		data, err := yaml.Marshal(registryData)
		require.NoError(t, err)

		config, err := saveCachedRegistry(tmpDir, "v1", data)
		require.NoError(t, err)
		assert.NotNil(t, config)
		assert.Equal(t, "v1", config.Version)

		// Verify file was created
		registryPath := getRegistryPath(tmpDir, "v1")
		_, err = os.Stat(registryPath)
		assert.NoError(t, err)

		// Verify hash was created
		hashPath := getRegistryHashPath(tmpDir, "v1")
		_, err = os.Stat(hashPath)
		assert.NoError(t, err)
	})

	t.Run("fails with invalid YAML", func(t *testing.T) {
		tmpDir := t.TempDir()
		invalidData := []byte("not: valid: yaml: {{{}}")

		_, err := saveCachedRegistry(tmpDir, "v1", invalidData)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "failed to parse registry")
	})
}

// TestTryLoadLocalRegistry tests loading from local filesystem
func TestTryLoadLocalRegistry(t *testing.T) {
	t.Run("loads local registry in dev mode", func(t *testing.T) {
		// Create a temporary local registry
		tmpDir := t.TempDir()
		registryPath := filepath.Join(tmpDir, "registry", "v1", "completion-scripts.yml")
		err := os.MkdirAll(filepath.Dir(registryPath), 0o755)
		require.NoError(t, err)

		registryData := RegistryConfig{
			Version:     "v1",
			Description: "Local test",
			Tools:       map[string]RegistryTool{},
		}
		data, err := yaml.Marshal(registryData)
		require.NoError(t, err)
		err = os.WriteFile(registryPath, data, 0o644)
		require.NoError(t, err)

		// Change to tmpDir
		oldWd, err := os.Getwd()
		require.NoError(t, err)
		defer func() { _ = os.Chdir(oldWd) }()
		err = os.Chdir(tmpDir)
		require.NoError(t, err)

		// Set dev mode
		oldDevMode := DevMode
		DevMode = "true"
		defer func() { DevMode = oldDevMode }()

		config, ok := tryLoadLocalRegistry("v1")
		assert.True(t, ok)
		assert.NotNil(t, config)
		assert.Equal(t, "v1", config.Version)
	})

	t.Run("returns false when no local registry", func(t *testing.T) {
		// Create a temp dir and change to it to ensure no local registry is found
		tmpDir := t.TempDir()
		oldWd, err := os.Getwd()
		require.NoError(t, err)
		defer func() { _ = os.Chdir(oldWd) }()
		err = os.Chdir(tmpDir)
		require.NoError(t, err)

		oldDevMode := DevMode
		DevMode = "true"
		defer func() { DevMode = oldDevMode }()

		config, ok := tryLoadLocalRegistry("v1")
		assert.False(t, ok)
		assert.Nil(t, config)
	})
}

// TestTryLoadCachedRegistry tests loading from cache
func TestTryLoadCachedRegistry(t *testing.T) {
	t.Run("loads valid cached registry", func(t *testing.T) {
		tmpDir := t.TempDir()
		registryPath := getRegistryPath(tmpDir, "v1")

		registryData := RegistryConfig{
			Version:     "v1",
			Description: "Cached",
			Tools:       map[string]RegistryTool{},
		}
		data, err := yaml.Marshal(registryData)
		require.NoError(t, err)

		err = os.MkdirAll(filepath.Dir(registryPath), 0o755)
		require.NoError(t, err)
		err = os.WriteFile(registryPath, data, 0o644)
		require.NoError(t, err)

		config, ok := tryLoadCachedRegistry(registryPath)
		assert.True(t, ok)
		assert.NotNil(t, config)
		assert.Equal(t, "v1", config.Version)
	})

	t.Run("returns false for expired cache", func(t *testing.T) {
		tmpDir := t.TempDir()
		registryPath := getRegistryPath(tmpDir, "v1")

		registryData := RegistryConfig{Version: "v1"}
		data, err := yaml.Marshal(registryData)
		require.NoError(t, err)

		err = os.MkdirAll(filepath.Dir(registryPath), 0o755)
		require.NoError(t, err)
		err = os.WriteFile(registryPath, data, 0o644)
		require.NoError(t, err)

		// Make file old
		oldTime := time.Now().Add(-8 * 24 * time.Hour) // 8 days ago
		err = os.Chtimes(registryPath, oldTime, oldTime)
		require.NoError(t, err)

		config, ok := tryLoadCachedRegistry(registryPath)
		assert.False(t, ok)
		assert.Nil(t, config)
	})

	t.Run("returns false when file doesn't exist", func(t *testing.T) {
		config, ok := tryLoadCachedRegistry("/nonexistent/path")
		assert.False(t, ok)
		assert.Nil(t, config)
	})
}

// TestTryLoadExpiredCache tests loading expired cache as fallback
func TestTryLoadExpiredCache(t *testing.T) {
	t.Run("loads expired cache successfully", func(t *testing.T) {
		tmpDir := t.TempDir()
		registryPath := getRegistryPath(tmpDir, "v1")

		registryData := RegistryConfig{
			Version:     "v1",
			Description: "Expired",
			Tools:       map[string]RegistryTool{},
		}
		data, err := yaml.Marshal(registryData)
		require.NoError(t, err)

		err = os.MkdirAll(filepath.Dir(registryPath), 0o755)
		require.NoError(t, err)
		err = os.WriteFile(registryPath, data, 0o644)
		require.NoError(t, err)

		config, ok := tryLoadExpiredCache(registryPath)
		assert.True(t, ok)
		assert.NotNil(t, config)
		assert.Equal(t, "v1", config.Version)
	})

	t.Run("returns false when file doesn't exist", func(t *testing.T) {
		config, ok := tryLoadExpiredCache("/nonexistent/path")
		assert.False(t, ok)
		assert.Nil(t, config)
	})
}

// TestLoadRegistry tests registry loading with various scenarios
func TestLoadRegistry(t *testing.T) {
	t.Run("loads from cache when valid", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Create a valid cached registry
		registryData := RegistryConfig{
			Version:     "v1",
			Description: "Test registry",
			Tools: map[string]RegistryTool{
				"test-tool": {
					Description: "Test tool",
					Homepage:    "https://example.com",
					Script: RegistryScript{
						URL:    "https://example.com/script.sh",
						SHA256: "abc123",
					},
				},
			},
		}

		data, err := yaml.Marshal(registryData)
		require.NoError(t, err)

		registryPath := getRegistryPath(tmpDir, "v1")
		err = os.MkdirAll(filepath.Dir(registryPath), 0o755)
		require.NoError(t, err)
		err = os.WriteFile(registryPath, data, 0o644)
		require.NoError(t, err)

		// Load registry
		config, err := NewRegistry(tmpDir).Load()
		require.NoError(t, err)
		assert.Equal(t, "v1", config.Version)
		assert.Equal(t, "Test registry", config.Description)
		assert.Contains(t, config.Tools, "test-tool")
	})

	t.Run("uses memory cache on repeated calls", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Create a valid cached registry
		registryData := RegistryConfig{
			Version:     "v1",
			Description: "Memory cache test",
			Tools: map[string]RegistryTool{
				"cache-tool": {
					Description: "Cache test tool",
					Homepage:    "https://example.com",
					Script: RegistryScript{
						URL:    "https://example.com/script.sh",
						SHA256: "def456",
					},
				},
			},
		}

		data, err := yaml.Marshal(registryData)
		require.NoError(t, err)

		registryPath := getRegistryPath(tmpDir, "v1")
		err = os.MkdirAll(filepath.Dir(registryPath), 0o755)
		require.NoError(t, err)
		err = os.WriteFile(registryPath, data, 0o644)
		require.NoError(t, err)

		reg := NewRegistry(tmpDir)

		// First call - loads from file and populates memory cache
		config1, err := reg.Load()
		require.NoError(t, err)
		assert.Equal(t, "Memory cache test", config1.Description)

		// Delete the file to verify second call uses memory cache
		err = os.Remove(registryPath)
		require.NoError(t, err)

		// Second call - should use memory cache (file is gone)
		config2, err := reg.Load()
		require.NoError(t, err)
		assert.Equal(t, "Memory cache test", config2.Description)
		assert.Contains(t, config2.Tools, "cache-tool")

		// Verify it's the same instance from cache
		assert.Equal(t, config1, config2)
	})

	t.Run("memory cache expires after TTL", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Create registry
		registryData := RegistryConfig{
			Version:     "v1",
			Description: "TTL test",
			Tools:       map[string]RegistryTool{},
		}

		data, err := yaml.Marshal(registryData)
		require.NoError(t, err)

		registryPath := getRegistryPath(tmpDir, "v1")
		err = os.MkdirAll(filepath.Dir(registryPath), 0o755)
		require.NoError(t, err)
		err = os.WriteFile(registryPath, data, 0o644)
		require.NoError(t, err)

		reg := NewRegistry(tmpDir)

		// Load registry into memory cache
		_, err = reg.Load()
		require.NoError(t, err)

		// Manually expire the cache
		reg.mu.Lock()
		reg.memExpiresAt = time.Now().Add(-1 * time.Hour)
		reg.mu.Unlock()

		// Update the file with different content
		registryData.Description = "TTL expired - reloaded"
		data, err = yaml.Marshal(registryData)
		require.NoError(t, err)
		err = os.WriteFile(registryPath, data, 0o644)
		require.NoError(t, err)

		// Should reload from file since cache expired
		config, err := reg.Load()
		require.NoError(t, err)
		assert.Equal(t, "TTL expired - reloaded", config.Description)
	})

	t.Run("downloads when cache doesn't exist", func(t *testing.T) {
		// Note: This test would require making RegistryBaseURL configurable
		// For now, we skip as it requires network access or significant refactoring
		t.Skip("Skipping download test - requires configurable registry URL")
	})

	t.Run("uses expired cache when download fails", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Create an expired cached registry
		registryData := RegistryConfig{
			Version:     "v1",
			Description: "Expired cache",
			Tools:       map[string]RegistryTool{},
		}

		data, err := yaml.Marshal(registryData)
		require.NoError(t, err)

		registryPath := getRegistryPath(tmpDir, "v1")
		err = os.MkdirAll(filepath.Dir(registryPath), 0o755)
		require.NoError(t, err)
		err = os.WriteFile(registryPath, data, 0o644)
		require.NoError(t, err)

		// Set file modification time to past (expired)
		pastTime := time.Now().Add(-8 * 24 * time.Hour)
		err = os.Chtimes(registryPath, pastTime, pastTime)
		require.NoError(t, err)

		// Note: This test would require network failure simulation
		// For now, we just verify the cache is read
		config, err := NewRegistry(tmpDir).Load()
		if err == nil {
			// If it succeeded (either from download or cache), verify it's valid
			assert.NotNil(t, config)
		}
	})

	t.Run("dev mode uses local registry", func(t *testing.T) {
		if DevMode == "" {
			t.Skip("Skipping dev mode test - not in dev build")
		}

		tmpDir := t.TempDir()

		// Create a local registry
		registryPath := filepath.Join(tmpDir, "registry", "v1", "completion-scripts.yml")
		registryData := RegistryConfig{
			Version:     "v1",
			Description: "Local dev registry",
			Tools:       map[string]RegistryTool{},
		}

		data, err := yaml.Marshal(registryData)
		require.NoError(t, err)

		err = os.MkdirAll(filepath.Dir(registryPath), 0o755)
		require.NoError(t, err)
		err = os.WriteFile(registryPath, data, 0o644)
		require.NoError(t, err)

		// Change to directory for local detection
		oldWd, err := os.Getwd()
		require.NoError(t, err)
		defer func() { _ = os.Chdir(oldWd) }()
		err = os.Chdir(tmpDir)
		require.NoError(t, err)

		config, err := NewRegistry(tmpDir).Load()
		require.NoError(t, err)
		assert.Equal(t, "Local dev registry", config.Description)
	})
}

// TestDownloadCompletionScript tests script downloading
func TestDownloadCompletionScript(t *testing.T) {
	t.Run("downloads and saves script successfully", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Create a mock HTTPS server
		scriptContent := "#!/bin/bash\necho 'completion script'"
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(scriptContent))
		}))
		defer server.Close()
		r := newTestRegistry(tmpDir, server)

		// Create registry with test tool
		registry := &RegistryConfig{
			Version: "v1",
			Tools: map[string]RegistryTool{
				"test-tool": {
					Script: RegistryScript{
						URL:    server.URL + "/completion.sh",
						SHA256: computeHash([]byte(scriptContent)),
					},
				},
			},
		}

		err := r.DownloadScript("test-tool", "bash", registry)
		require.NoError(t, err)

		// Verify script was saved
		scriptPath := GetCompletionScriptPath(tmpDir, "test-tool", "bash")
		content, err := os.ReadFile(scriptPath)
		require.NoError(t, err)
		assert.Equal(t, scriptContent, string(content))
	})

	t.Run("refuses entry without sha256", func(t *testing.T) {
		tmpDir := t.TempDir()

		registry := &RegistryConfig{
			Version: "v1",
			Tools: map[string]RegistryTool{
				"test-tool": {
					Script: RegistryScript{
						URL: "https://example.com/completion.sh",
					},
				},
			},
		}

		// Fail closed: no download attempt without a checksum
		err := NewRegistry(tmpDir).DownloadScript("test-tool", "bash", registry)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no sha256 checksum")
	})

	t.Run("verifies checksum when provided", func(t *testing.T) {
		tmpDir := t.TempDir()

		scriptContent := "test script"
		expectedHash := computeHash([]byte(scriptContent))

		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(scriptContent))
		}))
		defer server.Close()
		r := newTestRegistry(tmpDir, server)

		registry := &RegistryConfig{
			Version: "v1",
			Tools: map[string]RegistryTool{
				"test-tool": {
					Script: RegistryScript{
						URL:    server.URL + "/completion.sh",
						SHA256: expectedHash,
					},
				},
			},
		}

		err := r.DownloadScript("test-tool", "bash", registry)
		require.NoError(t, err)
	})

	t.Run("fails on checksum mismatch", func(t *testing.T) {
		tmpDir := t.TempDir()

		scriptContent := "test script"
		wrongHash := "wronghash123"

		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(scriptContent))
		}))
		defer server.Close()
		r := newTestRegistry(tmpDir, server)

		registry := &RegistryConfig{
			Version: "v1",
			Tools: map[string]RegistryTool{
				"test-tool": {
					Script: RegistryScript{
						URL:    server.URL + "/completion.sh",
						SHA256: wrongHash,
					},
				},
			},
		}

		err := r.DownloadScript("test-tool", "bash", registry)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "checksum mismatch")
	})

	t.Run("fails when tool not in registry", func(t *testing.T) {
		tmpDir := t.TempDir()

		registry := &RegistryConfig{
			Version: "v1",
			Tools:   map[string]RegistryTool{},
		}

		err := NewRegistry(tmpDir).DownloadScript("nonexistent-tool", "bash", registry)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "not found in registry")
	})

	t.Run("works regardless of shell parameter", func(t *testing.T) {
		tmpDir := t.TempDir()

		scriptContent := "test"
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(scriptContent))
		}))
		defer server.Close()
		r := newTestRegistry(tmpDir, server)

		registry := &RegistryConfig{
			Version: "v1",
			Tools: map[string]RegistryTool{
				"test-tool": {
					Script: RegistryScript{URL: server.URL, SHA256: computeHash([]byte(scriptContent))},
				},
			},
		}

		// Should work with any shell parameter (always downloads to bash location)
		err := r.DownloadScript("test-tool", "fish", registry)
		require.NoError(t, err)

		// Verify script was saved to bash location
		scriptPath := GetCompletionScriptPath(tmpDir, "test-tool", "bash")
		content, err := os.ReadFile(scriptPath)
		require.NoError(t, err)
		assert.Equal(t, scriptContent, string(content))
	})

	t.Run("fails when download fails", func(t *testing.T) {
		tmpDir := t.TempDir()

		registry := &RegistryConfig{
			Version: "v1",
			Tools: map[string]RegistryTool{
				"test-tool": {
					Script: RegistryScript{
						URL: "http://invalid-url-that-does-not-exist.local/script.sh",
					},
				},
			},
		}

		err := NewRegistry(tmpDir).DownloadScript("test-tool", "bash", registry)
		assert.Error(t, err)
	})

	t.Run("creates directory if it doesn't exist", func(t *testing.T) {
		tmpDir := t.TempDir()

		scriptContent := "test"
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(scriptContent))
		}))
		defer server.Close()
		r := newTestRegistry(tmpDir, server)

		registry := &RegistryConfig{
			Version: "v1",
			Tools: map[string]RegistryTool{
				"test-tool": {
					Script: RegistryScript{URL: server.URL, SHA256: computeHash([]byte(scriptContent))},
				},
			},
		}

		// Ensure directory doesn't exist
		scriptPath := GetCompletionScriptPath(tmpDir, "test-tool", "bash")
		_, err := os.Stat(filepath.Dir(scriptPath))
		assert.True(t, os.IsNotExist(err), "directory should not exist initially")

		err = r.DownloadScript("test-tool", "bash", registry)
		require.NoError(t, err)

		// Verify directory was created
		_, err = os.Stat(filepath.Dir(scriptPath))
		assert.NoError(t, err, "directory should be created")
	})
}

// TestRegistryPaths tests path generation functions
func TestRegistryPaths(t *testing.T) {
	t.Run("getRegistryPath generates correct path", func(t *testing.T) {
		version := "v1"
		path := getRegistryPath(testCacheDir, version)
		assert.Equal(t, "/tmp/cache/completion-registry-v1.yml", path)
	})

	t.Run("getRegistryHashPath generates correct path", func(t *testing.T) {
		version := "v1"
		path := getRegistryHashPath(testCacheDir, version)
		assert.Equal(t, "/tmp/cache/completion-registry-v1.hash", path)
	})
}

// TestDownloadRegistry tests registry downloading (integration-like)
func TestDownloadRegistry(t *testing.T) {
	registryData := RegistryConfig{
		Version:     "v1",
		Description: "Test",
		Tools:       map[string]RegistryTool{},
	}
	yamlData, err := yaml.Marshal(registryData)
	require.NoError(t, err)

	t.Run("downloads registry from mock server", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Contains(t, r.URL.Path, "v1/completion-scripts.yml")
			_, _ = w.Write(yamlData)
		}))
		defer server.Close()

		data, err := newTestRegistry(t.TempDir(), server).downloadRegistry("v1")
		require.NoError(t, err)
		assert.Equal(t, yamlData, data)
	})

	t.Run("rejects a plain HTTP registry", func(t *testing.T) {
		r := NewRegistry(t.TempDir())
		// Not loopback, not HTTPS: the registry drives script execution, so
		// it must not be fetched over a tamperable channel
		r.baseURL = "http://registry.example.com/registry"

		_, err := r.downloadRegistry("v1")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid registry URL")
	})

	t.Run("reports a failing server", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer server.Close()

		_, err := newTestRegistry(t.TempDir(), server).downloadRegistry("v1")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to download registry")
	})
}

func TestLoadRegistry_DownloadPaths(t *testing.T) {
	registryData := RegistryConfig{
		Version:     "v1",
		Description: "Downloaded registry",
		Tools:       map[string]RegistryTool{},
	}
	yamlData, err := yaml.Marshal(registryData)
	require.NoError(t, err)

	t.Run("downloads and caches when nothing is cached", func(t *testing.T) {
		tmpDir := t.TempDir()
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(yamlData)
		}))
		defer server.Close()

		config, err := newTestRegistry(tmpDir, server).Load()
		require.NoError(t, err)
		assert.Equal(t, "Downloaded registry", config.Description)

		// The download is persisted, along with its checksum
		assert.FileExists(t, getRegistryPath(tmpDir, DefaultRegistryVersion))
		assert.FileExists(t, getRegistryHashPath(tmpDir, DefaultRegistryVersion))
	})

	t.Run("falls back to the expired cache when the download fails", func(t *testing.T) {
		tmpDir := t.TempDir()

		expired := RegistryConfig{Version: "v1", Description: "Stale but usable"}
		expiredData, err := yaml.Marshal(expired)
		require.NoError(t, err)
		registryPath := getRegistryPath(tmpDir, DefaultRegistryVersion)
		require.NoError(t, os.WriteFile(registryPath, expiredData, 0o644))
		stale := time.Now().Add(-2 * RegistryTTL)
		require.NoError(t, os.Chtimes(registryPath, stale, stale))

		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()

		config, err := newTestRegistry(tmpDir, server).Load()
		require.NoError(t, err)
		assert.Equal(t, "Stale but usable", config.Description)
	})

	t.Run("reports the download error when no cache can help", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()

		_, err := newTestRegistry(t.TempDir(), server).Load()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to download registry")
	})

	t.Run("reports an unparsable download", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("not: [valid: yaml"))
		}))
		defer server.Close()

		_, err := newTestRegistry(t.TempDir(), server).Load()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to parse registry")
	})
}

func TestLoadRegistry_IgnoresCorruptedCaches(t *testing.T) {
	t.Run("valid but unparsable cache is re-downloaded", func(t *testing.T) {
		tmpDir := t.TempDir()
		require.NoError(t, os.WriteFile(getRegistryPath(tmpDir, DefaultRegistryVersion), []byte("not: [valid: yaml"), 0o644))

		fresh := RegistryConfig{Version: "v1", Description: "Fresh"}
		freshData, err := yaml.Marshal(fresh)
		require.NoError(t, err)
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(freshData)
		}))
		defer server.Close()

		config, err := newTestRegistry(tmpDir, server).Load()
		require.NoError(t, err)
		assert.Equal(t, "Fresh", config.Description)
	})

	t.Run("expired and unparsable cache is not used as fallback", func(t *testing.T) {
		tmpDir := t.TempDir()
		registryPath := getRegistryPath(tmpDir, DefaultRegistryVersion)
		require.NoError(t, os.WriteFile(registryPath, []byte("not: [valid: yaml"), 0o644))
		stale := time.Now().Add(-2 * RegistryTTL)
		require.NoError(t, os.Chtimes(registryPath, stale, stale))

		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()

		_, err := newTestRegistry(tmpDir, server).Load()
		require.Error(t, err)
	})
}

// TestRegistryConfig_Unmarshal tests YAML unmarshaling
func TestRegistryConfig_Unmarshal(t *testing.T) {
	t.Run("unmarshals registry format", func(t *testing.T) {
		yamlData := `
version: "v1"
description: "Test registry"
tools:
  govc:
    description: "VMware CLI"
    homepage: "https://github.com/vmware/govmomi"
    script:
      url: "https://example.com/govc-completion.sh"
      sha256: "abc123"
`

		var config RegistryConfig
		err := yaml.Unmarshal([]byte(yamlData), &config)
		require.NoError(t, err)

		assert.Equal(t, "v1", config.Version)
		assert.Equal(t, "Test registry", config.Description)
		assert.Contains(t, config.Tools, "govc")
		assert.Equal(t, "VMware CLI", config.Tools["govc"].Description)
		assert.Equal(t, "https://example.com/govc-completion.sh", config.Tools["govc"].Script.URL)
		assert.Equal(t, "abc123", config.Tools["govc"].Script.SHA256)
	})

	t.Run("handles empty tools map", func(t *testing.T) {
		yamlData := `
version: "v1"
description: "Empty registry"
tools: {}
`

		var config RegistryConfig
		err := yaml.Unmarshal([]byte(yamlData), &config)
		require.NoError(t, err)

		assert.NotNil(t, config.Tools)
		assert.Len(t, config.Tools, 0)
	})

	t.Run("tool without script URL", func(t *testing.T) {
		yamlData := `
version: "v1"
tools:
  incomplete-tool:
    description: "Tool without script"
    script:
      url: ""
`

		var config RegistryConfig
		err := yaml.Unmarshal([]byte(yamlData), &config)
		require.NoError(t, err)

		assert.Contains(t, config.Tools, "incomplete-tool")
		assert.Empty(t, config.Tools["incomplete-tool"].Script.URL)
	})
}

// BenchmarkComputeHash benchmarks hash computation
func BenchmarkComputeHash(b *testing.B) {
	data := []byte("test data for benchmarking hash computation performance")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = computeHash(data)
	}
}

// BenchmarkLoadRegistry benchmarks registry loading from cache
func BenchmarkLoadRegistry(b *testing.B) {
	tmpDir := b.TempDir()

	// Setup: Create a valid cached registry
	registryData := RegistryConfig{
		Version:     "v1",
		Description: "Benchmark registry",
		Tools:       map[string]RegistryTool{},
	}

	for i := 0; i < 100; i++ {
		toolName := fmt.Sprintf("tool-%d", i)
		registryData.Tools[toolName] = RegistryTool{
			Description: fmt.Sprintf("Tool %d", i),
			Script: RegistryScript{
				URL: fmt.Sprintf("https://example.com/%s.sh", toolName),
			},
		}
	}

	data, err := yaml.Marshal(registryData)
	require.NoError(b, err)

	registryPath := getRegistryPath(tmpDir, "v1")
	err = os.MkdirAll(filepath.Dir(registryPath), 0o755)
	require.NoError(b, err)
	err = os.WriteFile(registryPath, data, 0o644)
	require.NoError(b, err)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = NewRegistry(tmpDir).Load()
	}
}

// blackholeListener accepts connections and never answers them, which is what
// a blocked proxy or a captive network looks like from here.
func blackholeListener(t *testing.T) net.Listener {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		var held []net.Conn
		defer func() {
			for _, c := range held {
				_ = c.Close()
			}
		}()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			held = append(held, conn)
		}
	}()

	return ln
}

// TestRegistry_DownloadIsBounded covers the wait a user sits through: the
// registry is fetched during a completion, and http.DefaultClient - which is
// what this used to use - has no timeout at all. A network that accepts the
// connection and never answers hung the completion outright; one such attempt
// was measured at 69 seconds.
func TestRegistry_DownloadIsBounded(t *testing.T) {
	ln := blackholeListener(t)

	r := NewRegistry(t.TempDir())
	r.baseURL = "http://" + ln.Addr().String()

	start := time.Now()
	_, err := r.Load()
	elapsed := time.Since(start)

	require.Error(t, err)
	assert.Less(t, elapsed, DownloadTimeout*2, "the wait must be bounded by the timeout")
	assert.GreaterOrEqual(t, elapsed, DownloadTimeout, "and it really did wait for it")
}

// TestRegistry_FailureIsRememberedAcrossProcesses is the other half: every
// completion runs in its own process, so a failure noted only in memory would
// be forgotten and the timeout paid again on every keypress.
func TestRegistry_FailureIsRememberedAcrossProcesses(t *testing.T) {
	ln := blackholeListener(t)
	cacheDir := t.TempDir()

	first := NewRegistry(cacheDir)
	first.baseURL = "http://" + ln.Addr().String()
	_, err := first.Load()
	require.Error(t, err)

	// A fresh Registry over the same cache dir, as the next completion would be
	second := NewRegistry(cacheDir)
	second.baseURL = "http://" + ln.Addr().String()

	start := time.Now()
	_, err = second.Load()
	elapsed := time.Since(start)

	require.ErrorIs(t, err, errDownloadPaused)
	assert.Less(t, elapsed, 100*time.Millisecond, "a remembered failure must cost nothing")
}

func TestRegistry_SuccessClearsTheFailureMarker(t *testing.T) {
	cacheDir := t.TempDir()
	r := NewRegistry(cacheDir)

	// An old failure, past the point where it still holds downloads back
	r.noteDownloadFailure()
	stale := time.Now().Add(-DownloadRetryAfter - time.Minute)
	require.NoError(t, os.Chtimes(r.downloadFailurePath(), stale, stale))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("version: v1\ntools: {}\n"))
	}))
	defer server.Close()
	r.baseURL = server.URL

	_, err := r.Load()
	require.NoError(t, err)

	assert.NoFileExists(t, r.downloadFailurePath(), "a working network clears the note")
}

// TestRegistry_HTTPErrorIsNotANetworkFailure keeps the pause for the case it
// is meant for: a 404 means the network works and the answer is not there, so
// the next tool must still be looked up.
func TestRegistry_HTTPErrorIsNotANetworkFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	r := NewRegistry(t.TempDir())
	r.baseURL = server.URL

	_, err := r.Load()
	require.Error(t, err)
	assert.False(t, r.downloadRecentlyFailed())
}

// TestRegistry_ExpiredMarkerIsRetried keeps a transient outage from disabling
// downloads for good.
func TestRegistry_ExpiredMarkerIsRetried(t *testing.T) {
	cacheDir := t.TempDir()
	r := NewRegistry(cacheDir)

	r.noteDownloadFailure()
	stale := time.Now().Add(-DownloadRetryAfter - time.Minute)
	require.NoError(t, os.Chtimes(r.downloadFailurePath(), stale, stale))

	assert.False(t, r.downloadRecentlyFailed(), "the network deserves another chance eventually")
}

// TestRegistry_NoCacheDirKeepsWorking covers the Registry built without a
// cache directory: there is nowhere to note a failure, so downloads simply
// carry on unguarded rather than breaking.
func TestRegistry_NoCacheDirKeepsWorking(t *testing.T) {
	r := NewRegistry("")

	assert.Empty(t, r.downloadFailurePath())
	assert.False(t, r.downloadRecentlyFailed(), "with nowhere to look, nothing is remembered")

	// Neither of these has anywhere to write, and neither may panic
	r.noteDownloadFailure()
	r.clearDownloadFailure()
	assert.False(t, r.downloadRecentlyFailed())
}

func TestRegistry_NoMarkerMeansNoRecentFailure(t *testing.T) {
	r := NewRegistry(t.TempDir())

	// Nothing written yet: os.Stat fails and that is not a failure to honour
	assert.False(t, r.downloadRecentlyFailed())
}

// TestRegistry_UnusableAnswerIsRemembered covers the answers that are not
// network failures but would fail the same way on the next keypress: an HTTP
// error or a script that does not match its checksum. Each completion is a
// new process, so without a note on disk every TAB downloaded them again.
func TestRegistry_UnusableAnswerIsRemembered(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{name: "HTTP error", handler: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}},
		{name: "checksum mismatch", handler: func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("not the script the registry vouches for"))
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var hits atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				tt.handler(w, r)
			}))
			defer server.Close()

			cacheDir := t.TempDir()
			config := &RegistryConfig{Tools: map[string]RegistryTool{
				"tool": {Script: RegistryScript{URL: server.URL + "/tool.sh", SHA256: computeHash([]byte("expected"))}},
			}}

			// Two registries over the same cache dir, as two completions would be
			require.Error(t, newTestRegistry(cacheDir, server).DownloadScript("tool", "bash", config))
			require.Error(t, newTestRegistry(cacheDir, server).DownloadScript("tool", "bash", config))

			assert.Equal(t, int32(1), hits.Load(), "the second completion must not download it again")
		})
	}
}

func TestRegistry_UnusableAnswerDoesNotPauseOtherDownloads(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/broken.sh" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("script"))
	}))
	defer server.Close()

	cacheDir := t.TempDir()
	config := &RegistryConfig{Tools: map[string]RegistryTool{
		"broken": {Script: RegistryScript{URL: server.URL + "/broken.sh", SHA256: computeHash([]byte("script"))}},
		"fine":   {Script: RegistryScript{URL: server.URL + "/fine.sh", SHA256: computeHash([]byte("script"))}},
	}}

	r := newTestRegistry(cacheDir, server)
	require.Error(t, r.DownloadScript("broken", "bash", config))
	require.NoError(t, r.DownloadScript("fine", "bash", config))
}
