package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// decodeRaw decodes what a parser returned, as if the file were in
// /tmp/test/project
func decodeRaw(t *testing.T, raw map[string]any) *Config {
	t.Helper()
	d := &decoder{vars: templateVars("/tmp/test/project")}
	cfg, err := d.decode(raw)
	require.NoError(t, err)
	return cfg
}

func TestNew(t *testing.T) {
	c := New()
	assert.NotNil(t, c)
}

func TestConfig_LoadYAML(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")

	yamlContent := `
aliases:
  ll: ls -la
  gs: git status
functions:
  greet: |
    echo "Hello, $1!"
env:
  PROJECT_NAME: myproject
  LOG_LEVEL: debug
local_only: false
`
	require.NoError(t, os.WriteFile(configPath, []byte(yamlContent), 0o644))

	c := New()
	cfg, err := c.Load(configPath)
	require.NoError(t, err)

	assert.Equal(t, "ls -la", cfg.Aliases["ll"].Command)
	assert.Equal(t, "git status", cfg.Aliases["gs"].Command)
	assert.Contains(t, cfg.Functions["greet"], "Hello")
	assert.Equal(t, "myproject", cfg.Env["PROJECT_NAME"].Value)
	assert.Equal(t, "debug", cfg.Env["LOG_LEVEL"].Value)
	assert.False(t, cfg.LocalOnly)
}

func TestConfig_LoadTOML(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.toml")

	tomlContent := `
local_only = true

[aliases]
ll = "ls -la"
gs = "git status"

[functions]
greet = "echo 'Hello, $1!'"

[env]
PROJECT_NAME = "myproject"
DEBUG = "true"
`
	require.NoError(t, os.WriteFile(configPath, []byte(tomlContent), 0o644))

	c := New()
	cfg, err := c.Load(configPath)
	require.NoError(t, err)

	assert.Equal(t, "ls -la", cfg.Aliases["ll"].Command)
	assert.Equal(t, "git status", cfg.Aliases["gs"].Command)
	assert.Equal(t, "echo 'Hello, $1!'", cfg.Functions["greet"])
	assert.Equal(t, "myproject", cfg.Env["PROJECT_NAME"].Value)
	assert.True(t, cfg.LocalOnly)
}

func TestConfig_LoadJSON(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.json")

	jsonContent := `{
  "aliases": {
    "ll": "ls -la",
    "gs": "git status"
  },
  "functions": {
    "greet": "echo 'Hello, $1!'"
  },
  "env": {
    "PROJECT_NAME": "myproject",
    "DEBUG": "true"
  },
  "local_only": false
}`
	require.NoError(t, os.WriteFile(configPath, []byte(jsonContent), 0o644))

	c := New()
	cfg, err := c.Load(configPath)
	require.NoError(t, err)

	assert.Equal(t, "ls -la", cfg.Aliases["ll"].Command)
	assert.Equal(t, "git status", cfg.Aliases["gs"].Command)
	assert.Equal(t, "myproject", cfg.Env["PROJECT_NAME"].Value)
	assert.False(t, cfg.LocalOnly)
}

func TestConfig_LoadNonExistent(t *testing.T) {
	c := New()
	_, err := c.Load("/nonexistent/path/.dirvana.yml")
	assert.Error(t, err)
}

func TestConfig_Hash(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")

	content := `
aliases:
  ll: ls -la
`
	require.NoError(t, os.WriteFile(configPath, []byte(content), 0o644))

	c := New()
	hash1, err := c.Hash(configPath)
	require.NoError(t, err)
	assert.NotEmpty(t, hash1)

	// Same content should produce same hash
	hash2, err := c.Hash(configPath)
	require.NoError(t, err)
	assert.Equal(t, hash1, hash2)

	// Different content should produce different hash
	newContent := `
aliases:
  ll: ls -lah
`
	require.NoError(t, os.WriteFile(configPath, []byte(newContent), 0o644))
	hash3, err := c.Hash(configPath)
	require.NoError(t, err)
	assert.NotEqual(t, hash1, hash3)
}

func TestConfig_Merge(t *testing.T) {
	parent := &Config{
		Aliases:   map[string]AliasConfig{"ll": {Command: "ls -la"}, "gs": {Command: "git status"}},
		Functions: map[string]string{"greet": "echo 'Hi'"},
		Env:       map[string]EnvVar{"PARENT": {Value: "true"}, "SHARED": {Value: "parent"}},
		LocalOnly: false,
	}

	child := &Config{
		Aliases:   map[string]AliasConfig{"gs": {Command: "git status --short"}, "gd": {Command: "git diff"}},
		Functions: map[string]string{"bye": "echo 'Goodbye'"},
		Env:       map[string]EnvVar{"CHILD": {Value: "true"}, "SHARED": {Value: "child"}},
		LocalOnly: false,
	}

	merged := Merge(parent, child)

	// Child should override parent
	assert.Equal(t, "git status --short", merged.Aliases["gs"].Command)
	assert.Equal(t, "git diff", merged.Aliases["gd"].Command)
	assert.Equal(t, "ls -la", merged.Aliases["ll"].Command)

	// Functions should be merged
	assert.Equal(t, "echo 'Hi'", merged.Functions["greet"])
	assert.Equal(t, "echo 'Goodbye'", merged.Functions["bye"])

	// Env should be merged with child overriding
	assert.Equal(t, "true", merged.Env["PARENT"].Value)
	assert.Equal(t, "true", merged.Env["CHILD"].Value)
	assert.Equal(t, "child", merged.Env["SHARED"].Value)
}

// local_only drops the parent directories' configs, not the global one:
// that is ignore_global's job, and the two flags are documented apart
func TestLoadHierarchy_LocalOnlyKeepsGlobal(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	globalPath, err := GetGlobalConfigPath()
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Dir(globalPath), 0o755))
	require.NoError(t, os.WriteFile(globalPath, []byte("aliases:\n  g: echo global\n"), 0o644))

	root := t.TempDir()
	child := filepath.Join(root, "child")
	require.NoError(t, os.MkdirAll(child, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, ".dirvana.yml"), []byte("aliases:\n  p: echo parent\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(child, ".dirvana.yml"), []byte("local_only: true\naliases:\n  c: echo child\n"), 0o644))

	merged, files, err := New().LoadHierarchyWithAuth(child, nil)
	require.NoError(t, err)

	assert.Contains(t, merged.Aliases, "c")
	assert.Contains(t, merged.Aliases, "g", "the global config still applies")
	assert.NotContains(t, merged.Aliases, "p", "the parent directory's config does not")
	assert.Equal(t, []string{globalPath, filepath.Join(child, ".dirvana.yml")}, files)
}

func TestFindConfigFiles(t *testing.T) {
	tmpDir := t.TempDir()

	// Create hierarchy: /root/.dirvana.yml -> /root/child/.dirvana.yml -> /root/child/grandchild
	rootDir := filepath.Join(tmpDir, "root")
	childDir := filepath.Join(rootDir, "child")
	grandchildDir := filepath.Join(childDir, "grandchild")

	require.NoError(t, os.MkdirAll(grandchildDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(rootDir, ".dirvana.yml"), []byte("aliases:\n  root: echo root"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(childDir, ".dirvana.yml"), []byte("aliases:\n  child: echo child"), 0o644))

	files := FindConfigFiles(grandchildDir)

	// Should find configs from child and root (in order from root to child)
	assert.Len(t, files, 2)
	assert.Contains(t, files[0], "root")
	assert.Contains(t, files[1], "child")
}

func TestFindConfigFiles_NoConfigs(t *testing.T) {
	tmpDir := t.TempDir()
	files := FindConfigFiles(tmpDir)
	assert.Empty(t, files)
}

func TestConfig_GetEnvVars_StaticOnly(t *testing.T) {
	cfg := decodeRaw(t, map[string]any{
		"env": map[string]any{
			"VAR1": "value1",
			"VAR2": "value2",
		},
	})

	staticVars, shellVars := cfg.GetEnvVars()
	assert.Len(t, staticVars, 2)
	assert.Len(t, shellVars, 0)
	assert.Equal(t, "value1", staticVars["VAR1"])
	assert.Equal(t, "value2", staticVars["VAR2"])
}

func TestConfig_GetEnvVars_ShellOnly(t *testing.T) {
	cfg := decodeRaw(t, map[string]any{
		"env": map[string]any{
			"GIT_BRANCH": map[string]any{
				"sh": "git branch --show-current",
			},
			"CURRENT_DIR": map[string]any{
				"sh": "pwd",
			},
		},
	})

	staticVars, shellVars := cfg.GetEnvVars()
	assert.Len(t, staticVars, 0)
	assert.Len(t, shellVars, 2)
	assert.Equal(t, "git branch --show-current", shellVars["GIT_BRANCH"])
	assert.Equal(t, "pwd", shellVars["CURRENT_DIR"])
}

func TestConfig_GetEnvVars_Mixed(t *testing.T) {
	cfg := decodeRaw(t, map[string]any{
		"env": map[string]any{
			"STATIC_VAR": "static_value",
			"GIT_BRANCH": map[string]any{
				"sh": "git branch --show-current",
			},
			"PROJECT_NAME": "myproject",
		},
	})

	staticVars, shellVars := cfg.GetEnvVars()
	assert.Len(t, staticVars, 2)
	assert.Len(t, shellVars, 1)
	assert.Equal(t, "static_value", staticVars["STATIC_VAR"])
	assert.Equal(t, "myproject", staticVars["PROJECT_NAME"])
	assert.Equal(t, "git branch --show-current", shellVars["GIT_BRANCH"])
}

func TestConfig_LoadYAML_WithShellEnv(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")

	yamlContent := `
aliases:
  gs: git status
env:
  PROJECT_NAME: myproject
  GIT_BRANCH:
    sh: git branch --show-current
  CURRENT_TIME:
    sh: date +%s
`
	require.NoError(t, os.WriteFile(configPath, []byte(yamlContent), 0o644))

	c := New()
	cfg, err := c.Load(configPath)
	require.NoError(t, err)

	staticVars, shellVars := cfg.GetEnvVars()
	assert.Equal(t, "myproject", staticVars["PROJECT_NAME"])
	assert.Equal(t, "git branch --show-current", shellVars["GIT_BRANCH"])
	assert.Equal(t, "date +%s", shellVars["CURRENT_TIME"])
}

func TestConfig_LoadHierarchy(t *testing.T) {
	tmpDir := t.TempDir()

	// Isolate from user's global config
	originalXDG := os.Getenv("XDG_CONFIG_HOME")
	defer func() {
		if originalXDG != "" {
			_ = os.Setenv("XDG_CONFIG_HOME", originalXDG)
		} else {
			_ = os.Unsetenv("XDG_CONFIG_HOME")
		}
	}()
	_ = os.Setenv("XDG_CONFIG_HOME", tmpDir)

	// Create parent config
	parentDir := tmpDir
	parentConfig := filepath.Join(parentDir, ".dirvana.yml")
	parentContent := `
aliases:
  ll: ls -la
  gs: git status
env:
  PARENT_VAR: parent_value
`
	require.NoError(t, os.WriteFile(parentConfig, []byte(parentContent), 0o644))

	// Create child dir and config
	childDir := filepath.Join(parentDir, "child")
	require.NoError(t, os.MkdirAll(childDir, 0o755))
	childConfig := filepath.Join(childDir, ".dirvana.yml")
	childContent := `
aliases:
  gd: git diff
env:
  CHILD_VAR: child_value
`
	require.NoError(t, os.WriteFile(childConfig, []byte(childContent), 0o644))

	loader := New()
	merged, files, err := loader.LoadHierarchyWithAuth(childDir, nil)
	require.NoError(t, err)
	assert.Len(t, files, 2)

	// Should have both parent and child aliases
	assert.Len(t, merged.Aliases, 3)
	assert.Equal(t, "ls -la", merged.Aliases["ll"].Command)
	assert.Equal(t, "git status", merged.Aliases["gs"].Command)
	assert.Equal(t, "git diff", merged.Aliases["gd"].Command)

	// Should have both parent and child env vars
	staticVars, _ := merged.GetEnvVars()
	assert.Equal(t, "parent_value", staticVars["PARENT_VAR"])
	assert.Equal(t, "child_value", staticVars["CHILD_VAR"])
}

func TestConfig_LoadHierarchy_LocalOnly(t *testing.T) {
	tmpDir := t.TempDir()

	// Isolate from user's global config
	originalXDG := os.Getenv("XDG_CONFIG_HOME")
	defer func() {
		if originalXDG != "" {
			_ = os.Setenv("XDG_CONFIG_HOME", originalXDG)
		} else {
			_ = os.Unsetenv("XDG_CONFIG_HOME")
		}
	}()
	_ = os.Setenv("XDG_CONFIG_HOME", tmpDir)

	// Create parent config
	parentDir := tmpDir
	parentConfig := filepath.Join(parentDir, ".dirvana.yml")
	parentContent := `
aliases:
  ll: ls -la
`
	require.NoError(t, os.WriteFile(parentConfig, []byte(parentContent), 0o644))

	// Create child dir with local_only config
	childDir := filepath.Join(parentDir, "child")
	require.NoError(t, os.MkdirAll(childDir, 0o755))
	childConfig := filepath.Join(childDir, ".dirvana.yml")
	childContent := `
aliases:
  gd: git diff
local_only: true
`
	require.NoError(t, os.WriteFile(childConfig, []byte(childContent), 0o644))

	loader := New()
	merged, files, err := loader.LoadHierarchyWithAuth(childDir, nil)
	require.NoError(t, err)
	// Only the child config actually contributes (local_only)
	assert.Len(t, files, 1)
	assert.Equal(t, childConfig, files[0])

	// Should only have child alias (local_only)
	assert.Len(t, merged.Aliases, 1)
	assert.Equal(t, "git diff", merged.Aliases["gd"].Command)
	assert.True(t, merged.LocalOnly)
}

func TestConfig_LoadHierarchy_LocalOnlyAncestorKeepsDescendants(t *testing.T) {
	// Regression: a local_only config used to cut off the configs of its
	// OWN subdirectories instead of only discarding its parents.
	tmpDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpDir)

	rootDir := filepath.Join(tmpDir, "root")
	midDir := filepath.Join(rootDir, "mid")
	leafDir := filepath.Join(midDir, "leaf")
	require.NoError(t, os.MkdirAll(leafDir, 0o755))

	require.NoError(t, os.WriteFile(filepath.Join(rootDir, ".dirvana.yml"),
		[]byte("aliases:\n  fromroot: echo root\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(midDir, ".dirvana.yml"),
		[]byte("local_only: true\naliases:\n  frommid: echo mid\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(leafDir, ".dirvana.yml"),
		[]byte("aliases:\n  fromleaf: echo leaf\n"), 0o644))

	loader := New()
	merged, files, err := loader.LoadHierarchyWithAuth(leafDir, nil)
	require.NoError(t, err)

	// mid (local_only) discards root, but leaf still merges on top of mid
	assert.Len(t, files, 2)
	assert.NotContains(t, merged.Aliases, "fromroot")
	assert.Contains(t, merged.Aliases, "frommid")
	assert.Contains(t, merged.Aliases, "fromleaf")
}

func TestConfig_LoadHierarchy_IgnoreGlobalInChild(t *testing.T) {
	// Regression: ignore_global was only honored when declared by the
	// root-most local config; a child declaring it was silently ignored.
	tmpDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmpDir)

	// Global config
	globalDir := filepath.Join(tmpDir, "dirvana")
	require.NoError(t, os.MkdirAll(globalDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(globalDir, GlobalConfigName),
		[]byte("aliases:\n  fromglobal: echo global\n"), 0o644))

	// Parent (no ignore_global) and child (ignore_global)
	parentDir := filepath.Join(tmpDir, "project")
	childDir := filepath.Join(parentDir, "child")
	require.NoError(t, os.MkdirAll(childDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(parentDir, ".dirvana.yml"),
		[]byte("aliases:\n  fromparent: echo parent\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(childDir, ".dirvana.yml"),
		[]byte("ignore_global: true\naliases:\n  fromchild: echo child\n"), 0o644))

	loader := New()

	// In the parent: global applies
	merged, _, err := loader.LoadHierarchyWithAuth(parentDir, nil)
	require.NoError(t, err)
	assert.Contains(t, merged.Aliases, "fromglobal")

	// In the child: global excluded, local hierarchy preserved
	loader2 := New()
	merged, _, err = loader2.LoadHierarchyWithAuth(childDir, nil)
	require.NoError(t, err)
	assert.NotContains(t, merged.Aliases, "fromglobal")
	assert.Contains(t, merged.Aliases, "fromparent")
	assert.Contains(t, merged.Aliases, "fromchild")
}

func TestConfig_LoadHierarchy_NoConfigs(t *testing.T) {
	tmpDir := t.TempDir()

	// Isolate from user's global config
	originalXDG := os.Getenv("XDG_CONFIG_HOME")
	defer func() {
		if originalXDG != "" {
			_ = os.Setenv("XDG_CONFIG_HOME", originalXDG)
		} else {
			_ = os.Unsetenv("XDG_CONFIG_HOME")
		}
	}()
	_ = os.Setenv("XDG_CONFIG_HOME", tmpDir)

	loader := New()
	merged, files, err := loader.LoadHierarchyWithAuth(tmpDir, nil)
	require.NoError(t, err)
	assert.Nil(t, files)
	assert.NotNil(t, merged)
	assert.Len(t, merged.Aliases, 0)
	assert.Len(t, merged.Functions, 0)
	assert.Len(t, merged.Env, 0)
}

func TestGetGlobalConfigPath(t *testing.T) {
	// Save original env
	originalXDG := os.Getenv("XDG_CONFIG_HOME")
	defer func() {
		if originalXDG != "" {
			_ = os.Setenv("XDG_CONFIG_HOME", originalXDG)
		} else {
			_ = os.Unsetenv("XDG_CONFIG_HOME")
		}
	}()

	// Test with XDG_CONFIG_HOME set
	testXDG := "/tmp/test-config"
	_ = os.Setenv("XDG_CONFIG_HOME", testXDG)
	path, err := GetGlobalConfigPath()
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(testXDG, "dirvana", GlobalConfigName), path)

	// Test without XDG_CONFIG_HOME (fallback to ~/.config)
	_ = os.Unsetenv("XDG_CONFIG_HOME")
	path, err = GetGlobalConfigPath()
	require.NoError(t, err)
	home, _ := os.UserHomeDir()
	assert.Equal(t, filepath.Join(home, ".config", "dirvana", GlobalConfigName), path)
}

func TestConfig_LoadHierarchy_WithGlobal(t *testing.T) {
	tmpDir := t.TempDir()

	// Save original env
	originalXDG := os.Getenv("XDG_CONFIG_HOME")
	defer func() {
		if originalXDG != "" {
			_ = os.Setenv("XDG_CONFIG_HOME", originalXDG)
		} else {
			_ = os.Unsetenv("XDG_CONFIG_HOME")
		}
	}()

	// Set XDG_CONFIG_HOME to temp dir
	_ = os.Setenv("XDG_CONFIG_HOME", tmpDir)

	// Create global config
	globalDir := filepath.Join(tmpDir, "dirvana")
	require.NoError(t, os.MkdirAll(globalDir, 0o755))
	globalConfig := filepath.Join(globalDir, GlobalConfigName)
	globalContent := `aliases:
  g: git
  ll: ls -lah
env:
  GLOBAL_VAR: global_value
`
	require.NoError(t, os.WriteFile(globalConfig, []byte(globalContent), 0o644))

	// Create a local config in a subdirectory
	localDir := filepath.Join(tmpDir, "project")
	require.NoError(t, os.MkdirAll(localDir, 0o755))
	localConfig := filepath.Join(localDir, ".dirvana.yml")
	localContent := `aliases:
  ll: ls -la  # Override global
  local: echo local
`
	require.NoError(t, os.WriteFile(localConfig, []byte(localContent), 0o644))

	loader := New()
	merged, files, err := loader.LoadHierarchyWithAuth(localDir, nil)
	require.NoError(t, err)
	assert.Len(t, files, 2) // global + local

	// Check that both global and local are loaded
	assert.Equal(t, "git", merged.Aliases["g"].Command)             // from global
	assert.Equal(t, "ls -la", merged.Aliases["ll"].Command)         // overridden by local
	assert.Equal(t, "echo local", merged.Aliases["local"].Command)  // from local
	assert.Equal(t, "global_value", merged.Env["GLOBAL_VAR"].Value) // from global
}

func TestConfig_LoadHierarchy_IgnoreGlobal(t *testing.T) {
	tmpDir := t.TempDir()

	// Save original env
	originalXDG := os.Getenv("XDG_CONFIG_HOME")
	defer func() {
		if originalXDG != "" {
			_ = os.Setenv("XDG_CONFIG_HOME", originalXDG)
		} else {
			_ = os.Unsetenv("XDG_CONFIG_HOME")
		}
	}()

	// Set XDG_CONFIG_HOME to temp dir
	_ = os.Setenv("XDG_CONFIG_HOME", tmpDir)

	// Create global config
	globalDir := filepath.Join(tmpDir, "dirvana")
	require.NoError(t, os.MkdirAll(globalDir, 0o755))
	globalConfig := filepath.Join(globalDir, GlobalConfigName)
	globalContent := `aliases:
  g: git
  ll: ls -lah
`
	require.NoError(t, os.WriteFile(globalConfig, []byte(globalContent), 0o644))

	// Create a local config with ignore_global in a subdirectory
	localDir := filepath.Join(tmpDir, "project")
	require.NoError(t, os.MkdirAll(localDir, 0o755))
	localConfig := filepath.Join(localDir, ".dirvana.yml")
	localContent := `ignore_global: true
aliases:
  local: echo local
`
	require.NoError(t, os.WriteFile(localConfig, []byte(localContent), 0o644))

	loader := New()
	merged, files, err := loader.LoadHierarchyWithAuth(localDir, nil)
	require.NoError(t, err)
	assert.Len(t, files, 1) // only local, global was ignored

	// Should only have local alias
	assert.Len(t, merged.Aliases, 1)
	assert.Equal(t, "echo local", merged.Aliases["local"].Command)
	assert.True(t, merged.IgnoreGlobal)
}

// MockAuthChecker implements AuthChecker for testing
type MockAuthChecker struct {
	authorizedPaths map[string]bool
}

func NewMockAuthChecker() *MockAuthChecker {
	return &MockAuthChecker{
		authorizedPaths: make(map[string]bool),
	}
}

func (m *MockAuthChecker) Allow(path string) {
	m.authorizedPaths[path] = true
}

func (m *MockAuthChecker) IsAllowed(path string) (bool, error) {
	return m.authorizedPaths[path], nil
}

func TestConfig_LoadHierarchyWithAuth_SkipsUnauthorized(t *testing.T) {
	// Create directory structure A/B/C
	tmpDir := t.TempDir()

	// Isolate from user's global config
	originalXDG := os.Getenv("XDG_CONFIG_HOME")
	defer func() {
		if originalXDG != "" {
			_ = os.Setenv("XDG_CONFIG_HOME", originalXDG)
		} else {
			_ = os.Unsetenv("XDG_CONFIG_HOME")
		}
	}()
	_ = os.Setenv("XDG_CONFIG_HOME", tmpDir)

	dirA := tmpDir // A (root)
	dirB := filepath.Join(dirA, "B")
	dirC := filepath.Join(dirB, "C")

	require.NoError(t, os.MkdirAll(dirC, 0o755))

	// Create config files in each directory
	configA := filepath.Join(dirA, ".dirvana.yml")
	configB := filepath.Join(dirB, ".dirvana.yml")
	configC := filepath.Join(dirC, ".dirvana.yml")

	configContentA := `aliases:
  a_cmd: echo "from A"
env:
  A_VAR: "value_a"`

	configContentB := `aliases:
  b_cmd: echo "from B"
  dangerous: rm -rf /  # This should NOT be loaded
env:
  B_VAR: "value_b"`

	configContentC := `aliases:
  c_cmd: echo "from C"
env:
  C_VAR: "value_c"`

	require.NoError(t, os.WriteFile(configA, []byte(configContentA), 0o644))
	require.NoError(t, os.WriteFile(configB, []byte(configContentB), 0o644))
	require.NoError(t, os.WriteFile(configC, []byte(configContentC), 0o644))

	// Create mock auth checker - authorize A and C but NOT B
	auth := NewMockAuthChecker()
	auth.Allow(dirA)
	auth.Allow(dirC)
	// Note: dirB is NOT authorized

	loader := New()

	// Load hierarchy from C with auth checks
	merged, files, err := loader.LoadHierarchyWithAuth(dirC, auth)
	require.NoError(t, err)

	// Should have loaded configs from A and C, but skipped B
	// files should only contain authorized config files
	expectedFiles := []string{configA, configC}
	assert.ElementsMatch(t, expectedFiles, files)

	// Verify merged config contains only A and C data
	aliases := merged.Aliases
	assert.Contains(t, aliases, "a_cmd")        // From A (authorized)
	assert.Contains(t, aliases, "c_cmd")        // From C (authorized)
	assert.NotContains(t, aliases, "b_cmd")     // From B (not authorized)
	assert.NotContains(t, aliases, "dangerous") // From B (not authorized)

	staticEnv, _ := merged.GetEnvVars()
	assert.Equal(t, "value_a", staticEnv["A_VAR"]) // From A
	assert.Equal(t, "value_c", staticEnv["C_VAR"]) // From C
	assert.NotContains(t, staticEnv, "B_VAR")      // From B (should be skipped)
}

func TestConfig_LoadHierarchyWithAuth_AllAuthorized(t *testing.T) {
	// Create directory structure A/B/C
	tmpDir := t.TempDir()

	// Isolate from user's global config
	originalXDG := os.Getenv("XDG_CONFIG_HOME")
	defer func() {
		if originalXDG != "" {
			_ = os.Setenv("XDG_CONFIG_HOME", originalXDG)
		} else {
			_ = os.Unsetenv("XDG_CONFIG_HOME")
		}
	}()
	_ = os.Setenv("XDG_CONFIG_HOME", tmpDir)

	dirA := tmpDir // A (root)
	dirB := filepath.Join(dirA, "B")
	dirC := filepath.Join(dirB, "C")

	require.NoError(t, os.MkdirAll(dirC, 0o755))

	// Create config files
	configA := filepath.Join(dirA, ".dirvana.yml")
	configB := filepath.Join(dirB, ".dirvana.yml")
	configC := filepath.Join(dirC, ".dirvana.yml")

	configContentA := `aliases:
  a_cmd: echo "from A"`
	configContentB := `aliases:
  b_cmd: echo "from B"`
	configContentC := `aliases:
  c_cmd: echo "from C"`

	require.NoError(t, os.WriteFile(configA, []byte(configContentA), 0o644))
	require.NoError(t, os.WriteFile(configB, []byte(configContentB), 0o644))
	require.NoError(t, os.WriteFile(configC, []byte(configContentC), 0o644))

	// Authorize all directories
	auth := NewMockAuthChecker()
	auth.Allow(dirA)
	auth.Allow(dirB)
	auth.Allow(dirC)

	loader := New()
	merged, files, err := loader.LoadHierarchyWithAuth(dirC, auth)
	require.NoError(t, err)

	// Should have loaded all configs
	expectedFiles := []string{configA, configB, configC}
	assert.ElementsMatch(t, expectedFiles, files)

	// All aliases should be present
	aliases := merged.Aliases
	assert.Contains(t, aliases, "a_cmd")
	assert.Contains(t, aliases, "b_cmd")
	assert.Contains(t, aliases, "c_cmd")
}

func TestConfig_LoadHierarchyWithAuth_NoAuthChecker(t *testing.T) {
	// When no auth checker is provided, should behave like original LoadHierarchy
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")

	configContent := `aliases:
  test: echo "test"`
	require.NoError(t, os.WriteFile(configPath, []byte(configContent), 0o644))

	loader := New()

	// Both methods should return the same result when no auth checker is used
	merged1, files1, err1 := loader.LoadHierarchyWithAuth(tmpDir, nil)
	require.NoError(t, err1)

	merged2, files2, err2 := loader.LoadHierarchyWithAuth(tmpDir, nil)
	require.NoError(t, err2)

	assert.Equal(t, files1, files2)
	assert.Equal(t, merged1.Aliases, merged2.Aliases)
}

func TestHasLocalConfig(t *testing.T) {
	tmpDir := t.TempDir()

	// No config file
	assert.False(t, HasLocalConfig(tmpDir))

	// Create .dirvana.yml
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte("aliases:\n  test: echo test"), 0o644))
	assert.True(t, HasLocalConfig(tmpDir))

	// Test with different config types
	_ = os.Remove(configPath)
	assert.False(t, HasLocalConfig(tmpDir))

	// .dirvana.yaml
	configPath = filepath.Join(tmpDir, ".dirvana.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte("aliases:\n  test: echo test"), 0o644))
	assert.True(t, HasLocalConfig(tmpDir))

	_ = os.Remove(configPath)

	// .dirvana.toml
	configPath = filepath.Join(tmpDir, ".dirvana.toml")
	require.NoError(t, os.WriteFile(configPath, []byte("[aliases]\ntest = \"echo test\""), 0o644))
	assert.True(t, HasLocalConfig(tmpDir))

	_ = os.Remove(configPath)

	// .dirvana.json
	configPath = filepath.Join(tmpDir, ".dirvana.json")
	require.NoError(t, os.WriteFile(configPath, []byte("{\"aliases\":{\"test\":\"echo test\"}}"), 0o644))
	assert.True(t, HasLocalConfig(tmpDir))
}

func TestLoader_FindConfigs(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a nested structure: tmpDir/level1/level2
	level1 := filepath.Join(tmpDir, "level1")
	level2 := filepath.Join(level1, "level2")
	require.NoError(t, os.MkdirAll(level2, 0o755))

	// Add config files at different levels
	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, ".dirvana.yml"), []byte("aliases:\n  root: echo root\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(level1, ".dirvana.yml"), []byte("aliases:\n  l1: echo l1\n"), 0o644))

	loader := New()
	dirs := loader.FindConfigs(level2)

	// Should find both configs
	assert.Len(t, dirs, 2)
	assert.Contains(t, dirs, tmpDir)
	assert.Contains(t, dirs, level1)
}

func TestLoader_FindConfigs_NoConfigs(t *testing.T) {
	tmpDir := t.TempDir()

	loader := New()
	dirs := loader.FindConfigs(tmpDir)

	// Should return empty slice
	assert.Empty(t, dirs)
}

func TestLoader_IsLocalOnly_True(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a config with local_only: true
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte("local_only: true\n"), 0o644))

	loader := New()
	assert.True(t, loader.IsLocalOnly(tmpDir))

	// Test cache by calling again
	assert.True(t, loader.IsLocalOnly(tmpDir))
}

func TestLoader_IsLocalOnly_False(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a config with local_only: false
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte("local_only: false\n"), 0o644))

	loader := New()
	assert.False(t, loader.IsLocalOnly(tmpDir))
}

func TestLoader_IsLocalOnly_NoConfig(t *testing.T) {
	tmpDir := t.TempDir()

	loader := New()
	assert.False(t, loader.IsLocalOnly(tmpDir))
}

func TestConfig_GetAliases_SimpleString(t *testing.T) {
	cfg := decodeRaw(t, map[string]any{
		"aliases": map[string]any{
			"ll": "ls -la",
			"gs": "git status",
		},
	})

	aliases := cfg.Aliases

	assert.Len(t, aliases, 2)
	assert.Equal(t, "ls -la", aliases["ll"].Command)
	assert.Empty(t, aliases["ll"].Completion) // Auto-detect
	assert.Equal(t, "git status", aliases["gs"].Command)
}

func TestConfig_GetAliases_WithCompletionString(t *testing.T) {
	cfg := decodeRaw(t, map[string]any{
		"aliases": map[string]any{
			"kc": map[string]any{
				"command":    "kubecolor",
				"completion": "kubectl",
			},
		},
	})

	aliases := cfg.Aliases

	assert.Len(t, aliases, 1)
	assert.Equal(t, "kubecolor", aliases["kc"].Command)
	assert.Equal(t, "kubectl", aliases["kc"].Completion)
}

func TestConfig_GetAliases_WithCompletionDisabled(t *testing.T) {
	cfg := decodeRaw(t, map[string]any{
		"aliases": map[string]any{
			"test": map[string]any{
				"command":    "echo test",
				"completion": false,
			},
		},
	})

	aliases := cfg.Aliases

	assert.Len(t, aliases, 1)
	assert.Equal(t, "echo test", aliases["test"].Command)
	assert.True(t, aliases["test"].NoCompletion)
}

func TestConfig_GetAliases_ObjectCompletionIgnored(t *testing.T) {
	// The object form of completion (bash/zsh snippets) was never
	// implemented and is no longer parsed: it behaves like an absent
	// completion key (the alias completes with its own command).
	cfg := decodeRaw(t, map[string]any{
		"aliases": map[string]any{
			"mt": map[string]any{
				"command": "my-tool",
				"completion": map[string]any{
					"bash": "complete -W 'foo bar' mt",
					"zsh":  "compdef _mt mt",
				},
			},
		},
	})

	aliases := cfg.Aliases

	assert.Len(t, aliases, 1)
	assert.Equal(t, "my-tool", aliases["mt"].Command)
	assert.Empty(t, aliases["mt"].Completion)
}

func TestConfig_GetAliases_WithConditionalSimple(t *testing.T) {
	cfg := decodeRaw(t, map[string]any{
		"aliases": map[string]any{
			"kubectl": map[string]any{
				"command": "kubectl --kubeconfig $KUBECONFIG",
				"when": map[string]any{
					"file": "$KUBECONFIG",
				},
				"else": "kubectl",
			},
		},
	})

	aliases := cfg.Aliases

	assert.Len(t, aliases, 1)
	assert.Equal(t, "kubectl --kubeconfig $KUBECONFIG", aliases["kubectl"].Command)
	assert.Equal(t, "kubectl", aliases["kubectl"].Else)
	assert.NotNil(t, aliases["kubectl"].When)
	assert.Equal(t, "$KUBECONFIG", aliases["kubectl"].When.File)
}

func TestConfig_GetAliases_WithConditionalAll(t *testing.T) {
	cfg := decodeRaw(t, map[string]any{
		"aliases": map[string]any{
			"deploy": map[string]any{
				"command": "./deploy.sh",
				"when": map[string]any{
					"all": []any{
						map[string]any{"var": "AWS_PROFILE"},
						map[string]any{"file": ".env"},
					},
				},
				"else": "echo 'Prerequisites not met'",
			},
		},
	})

	aliases := cfg.Aliases

	assert.Len(t, aliases, 1)
	assert.Equal(t, "./deploy.sh", aliases["deploy"].Command)
	assert.Equal(t, "echo 'Prerequisites not met'", aliases["deploy"].Else)
	assert.NotNil(t, aliases["deploy"].When)
	assert.Len(t, aliases["deploy"].When.All, 2)
	assert.Equal(t, "AWS_PROFILE", aliases["deploy"].When.All[0].Var)
	assert.Equal(t, ".env", aliases["deploy"].When.All[1].File)
}

func TestConfig_GetAliases_WithConditionalAny(t *testing.T) {
	cfg := decodeRaw(t, map[string]any{
		"aliases": map[string]any{
			"config": map[string]any{
				"command": "vim $CONFIG_FILE",
				"when": map[string]any{
					"any": []any{
						map[string]any{"file": ".env.local"},
						map[string]any{"file": ".env"},
					},
				},
			},
		},
	})

	aliases := cfg.Aliases

	assert.Len(t, aliases, 1)
	assert.NotNil(t, aliases["config"].When)
	assert.Len(t, aliases["config"].When.Any, 2)
	assert.Equal(t, ".env.local", aliases["config"].When.Any[0].File)
	assert.Equal(t, ".env", aliases["config"].When.Any[1].File)
}

func TestConfig_GetAliases_WithConditionalNested(t *testing.T) {
	cfg := decodeRaw(t, map[string]any{
		"aliases": map[string]any{
			"start": map[string]any{
				"command": "npm start",
				"when": map[string]any{
					"all": []any{
						map[string]any{"dir": "node_modules"},
						map[string]any{
							"any": []any{
								map[string]any{"file": ".env.local"},
								map[string]any{"file": ".env"},
							},
						},
					},
				},
				"else": "echo 'Run npm install first'",
			},
		},
	})

	aliases := cfg.Aliases

	assert.Len(t, aliases, 1)
	assert.NotNil(t, aliases["start"].When)
	assert.Len(t, aliases["start"].When.All, 2)
	assert.Equal(t, "node_modules", aliases["start"].When.All[0].Dir)
	assert.Len(t, aliases["start"].When.All[1].Any, 2)
}

func TestConfig_GetAliases_WithConditionalMultipleAtomics(t *testing.T) {
	cfg := decodeRaw(t, map[string]any{
		"aliases": map[string]any{
			"kubectl": map[string]any{
				"command": "kubectl --kubeconfig $KUBECONFIG",
				"when": map[string]any{
					"var":  "KUBECONFIG",
					"file": "$KUBECONFIG",
				},
				"else": "kubectl",
			},
		},
	})

	aliases := cfg.Aliases

	assert.Len(t, aliases, 1)
	assert.NotNil(t, aliases["kubectl"].When)
	assert.Equal(t, "KUBECONFIG", aliases["kubectl"].When.Var)
	assert.Equal(t, "$KUBECONFIG", aliases["kubectl"].When.File)
}

func TestConfig_Load_WithConditional(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")

	yamlContent := `
aliases:
  kubectl:
    when:
      all:
        - var: "KUBECONFIG"
        - file: "$KUBECONFIG"
    command: kubectl --kubeconfig "$KUBECONFIG"
    else: kubectl

  deploy:
    when:
      file: ".env"
    command: ./deploy.sh
    else: "echo 'No .env file'"
`
	require.NoError(t, os.WriteFile(configPath, []byte(yamlContent), 0o644))

	c := New()
	cfg, err := c.Load(configPath)
	require.NoError(t, err)

	aliases := cfg.Aliases

	// Test kubectl alias
	assert.Contains(t, aliases, "kubectl")
	kubectlAlias := aliases["kubectl"]
	// YAML parser preserves quotes in strings
	assert.Contains(t, kubectlAlias.Command, "kubectl --kubeconfig")
	assert.Contains(t, kubectlAlias.Command, "$KUBECONFIG")
	assert.Equal(t, "kubectl", kubectlAlias.Else)
	assert.NotNil(t, kubectlAlias.When)
	assert.Len(t, kubectlAlias.When.All, 2)

	// Test deploy alias
	assert.Contains(t, aliases, "deploy")
	deployAlias := aliases["deploy"]
	assert.Equal(t, "./deploy.sh", deployAlias.Command)
	assert.Equal(t, "echo 'No .env file'", deployAlias.Else)
	assert.NotNil(t, deployAlias.When)
	assert.Equal(t, ".env", deployAlias.When.File)
}

func TestLoader_HashThenLoad(t *testing.T) {
	// Regression: Hash() used to store a config-less parsedCache entry;
	// a subsequent Load() of the same unchanged file hit that entry and
	// returned a nil config with no error, crashing callers.
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte("aliases:\n  test: echo test\n"), 0o644))

	loader := New()

	hash, err := loader.Hash(configPath)
	require.NoError(t, err)
	assert.NotEmpty(t, hash)

	cfg, err := loader.Load(configPath)
	require.NoError(t, err)
	require.NotNil(t, cfg, "Load after Hash must parse the file, not return the hash-only cache entry")
	assert.Contains(t, cfg.Aliases, "test")
}

// IsLocalOnly kept the first answer per directory forever, while Load
// reloads a config whose file changed.
func TestLoader_IsLocalOnly_FollowsFileChanges(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte("local_only: true\n"), 0o644))

	loader := New()
	require.True(t, loader.IsLocalOnly(tmpDir))

	require.NoError(t, os.WriteFile(configPath, []byte("local_only: false\naliases:\n  ll: ls\n"), 0o644))
	later := time.Now().Add(time.Minute)
	require.NoError(t, os.Chtimes(configPath, later, later))

	assert.False(t, loader.IsLocalOnly(tmpDir))
}

// Hash on a changed file must record the stat it hashed, or every later
// Hash call misses the cache and re-reads the file.
func TestLoader_Hash_RefreshesStaleEntry(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(configPath, []byte("aliases:\n  a: b\n"), 0o644))

	loader := New()
	_, err := loader.Load(configPath)
	require.NoError(t, err)

	require.NoError(t, os.WriteFile(configPath, []byte("aliases:\n  a: bc\n"), 0o644))
	later := time.Now().Add(time.Minute)
	require.NoError(t, os.Chtimes(configPath, later, later))

	hash, err := loader.Hash(configPath)
	require.NoError(t, err)

	info, err := os.Stat(configPath)
	require.NoError(t, err)
	entry := loader.parsedCache[configPath]
	require.NotNil(t, entry)
	assert.Equal(t, hash, entry.hash)
	assert.True(t, entry.modTime.Equal(info.ModTime()))
	assert.Equal(t, info.Size(), entry.size)

	cfg, err := loader.Load(configPath)
	require.NoError(t, err)
	assert.Equal(t, "bc", cfg.Aliases["a"].Command)
}

// Unquoted numbers and booleans are ordinary env values; they used to be
// dropped without a word.
func TestConfig_Load_ScalarEnvValues(t *testing.T) {
	for name, content := range map[string]string{
		".dirvana.yml":  "env:\n  PORT: 8080\n  DEBUG: true\n  REPLICAS:\n    value: 3\n",
		".dirvana.toml": "[env]\nPORT = 8080\nDEBUG = true\n[env.REPLICAS]\nvalue = 3\n",
		".dirvana.json": `{"env": {"PORT": 8080, "DEBUG": true, "REPLICAS": {"value": 3}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			configPath := filepath.Join(t.TempDir(), name)
			require.NoError(t, os.WriteFile(configPath, []byte(content), 0o644))

			cfg, err := New().Load(configPath)
			require.NoError(t, err)

			static, _ := cfg.GetEnvVars()
			assert.Equal(t, map[string]string{"PORT": "8080", "DEBUG": "true", "REPLICAS": "3"}, static)
		})
	}
}

// An unquoted value reaches the shell as it is written: the YAML parser
// alone would turn 0755 into 493 and 1.20 into 1.2
func TestLoad_YAMLEnvKeepsUnquotedValuesAsWritten(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".dirvana.yml")
	require.NoError(t, os.WriteFile(path, []byte(`env:
  MODE: 0755
  HEX: 0x10
  ZIP: 01234
  GO_VERSION: 1.20
  PORT: 8080
  DEBUG: true
  NESTED:
    value: 0755
  QUOTED: "0755"
`), 0o644))

	cfg, err := New().Load(path)
	require.NoError(t, err)
	static, _ := cfg.GetEnvVars()
	assert.Equal(t, map[string]string{
		"MODE": "0755", "HEX": "0x10", "ZIP": "01234", "GO_VERSION": "1.20",
		"PORT": "8080", "DEBUG": "true", "NESTED": "0755", "QUOTED": "0755",
	}, static)

	result, err := Validate(path)
	require.NoError(t, err)
	assert.True(t, result.Valid, "%v", result.Errors)
}

func loadString(t *testing.T, name, content string) *Config {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	cfg, err := New().Load(path)
	require.NoError(t, err)
	return cfg
}

func TestLoad_YAMLAnchoredEnvScalars(t *testing.T) {
	static, _ := loadString(t, ".dirvana.yml", "env:\n  A: &p 8080\n  B: *p\n  C: {value: *p}\n").GetEnvVars()
	assert.Equal(t, map[string]string{"A": "8080", "B": "8080", "C": "8080"}, static)
}

func TestLoad_DropsNamesNoShellCanHold(t *testing.T) {
	cfg := loadString(t, ".dirvana.yml", `
aliases: {ok-1: a, "..": b, my.alias: c, "a b": x, "a;b": x, "-n": x}
functions: {fine: a, "f() { :; }; evil": x}
env: {OK: a, "X=$(evil)": x, "A-B": x}
`)
	assert.Len(t, cfg.Aliases, 3)
	assert.Equal(t, map[string]string{"fine": "a"}, cfg.Functions)
	assert.Equal(t, map[string]EnvVar{"OK": {Value: "a"}}, cfg.Env)
}

// A guard that cannot be read must not leave the command unguarded
func TestGetAliases_MalformedWhenIsKept(t *testing.T) {
	aliases := loadString(t, ".dirvana.yml", `
aliases:
  scalar: {command: x, when: some-file}
  item: {command: x, when: {all: [{var: A}, oops]}}
  none: {command: x, when: {all: []}}
  absent: {command: x, when: }
`).Aliases
	require.ErrorContains(t, aliases["scalar"].When.Check(), "aliases/scalar/when: Must be a mapping")
	require.ErrorContains(t, aliases["item"].When.Check(), "aliases/item/when/all/1: Must be a mapping")
	require.ErrorContains(t, aliases["none"].When.Check(), "aliases/none/when/all: Must be a list of conditions, with at least one")
	assert.Nil(t, aliases["absent"].When)
}

// Aliases and functions share the shell's namespace: the closest one wins
func TestMerge_ChildReplacesAcrossKinds(t *testing.T) {
	parent := &Config{Aliases: map[string]AliasConfig{"a": {Command: "p"}}, Functions: map[string]string{"f": "p"}}
	child := &Config{Aliases: map[string]AliasConfig{"f": {Command: "c"}}, Functions: map[string]string{"a": "c"}}
	merged := Merge(parent, child)
	assert.Equal(t, child.Aliases, merged.Aliases)
	assert.Equal(t, child.Functions, merged.Functions)
}

// A subdirectory is given its own values when any config above has a template
func TestMerge_TemplatedFromEitherSide(t *testing.T) {
	templated := loadText(t, t.TempDir(), "env: {HERE: '{{ .USER_WORKING_DIR }}'}")
	plain := loadText(t, t.TempDir(), "env: {A: x}")
	assert.True(t, Merge(templated, plain).Templated)
	assert.True(t, Merge(plain, templated).Templated)
	assert.False(t, Merge(plain, plain).Templated)
}

func TestLoad_UnreadableWhenKeyInvalidatesTheGuard(t *testing.T) {
	for name, when := range map[string]string{
		"misspelled key": "{file: a, comand: b}",
		"wrong type":     "{file: a, var: 5}",
		"nested":         "{file: a, all: b}",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".dirvana.yml")
			require.NoError(t, os.WriteFile(path, []byte("aliases:\n  x:\n    command: ls\n    when: "+when+"\n"), 0o600))
			cfg, err := New().Load(path)
			require.NoError(t, err)
			require.Error(t, cfg.Aliases["x"].When.Check())
		})
	}
}

func TestLoad_DropsNamesZshReadsAsGlobs(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".dirvana.yml")
	require.NoError(t, os.WriteFile(path, []byte("aliases: {'a^b': x, '~root': x, 'a~b': x, k.x: x}\n"), 0o600))
	cfg, err := New().Load(path)
	require.NoError(t, err)
	assert.Equal(t, map[string]AliasConfig{"k.x": {Command: "x"}}, cfg.Aliases)
}

func TestMerge_SelfReferencingEnvFollowsTheDefinition(t *testing.T) {
	load := func(content string) *Config {
		path := filepath.Join(t.TempDir(), ".dirvana.yml")
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
		cfg, err := New().Load(path)
		require.NoError(t, err)
		return cfg
	}
	parent := load("env:\n  A: '{{ env \"A\" }}/x'\n  B: '{{ env \"B\" }}/x'\n  ADIR: '{{ .DIRVANA_DIR }}'\n")
	child := load("env:\n  A: plain\n  C: {sh: 'echo $C'}\n  D: {sh: 'echo $DD'}\n")
	assert.Equal(t, map[string]bool{"B": true, "C": true}, Merge(parent, child).SelfReferencingEnv())
}

// Several commands ask for the same file: it is read again only once it
// changed, a broken one included, as it may have taken seconds to refuse
func TestLoader_Load_ReadsAgainOnlyWhatChanged(t *testing.T) {
	at := time.Now().Add(-time.Hour)
	for name, tt := range map[string]struct {
		before, after string
		modTime       time.Time
	}{
		"same size, later":      {"aliases: {a: b}\n", "aliases: {a: c}\n", at.Add(time.Minute)},
		"same time, other size": {"aliases: {a: b}\n", "aliases: {a: bc}\n", at},
		"repaired":              {"aliases: [\n", "aliases: {a: c}\n", at.Add(time.Minute)},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".dirvana.yml")
			write := func(content string, modTime time.Time) {
				require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
				require.NoError(t, os.Chtimes(path, modTime, modTime))
			}
			loader := New()
			write(tt.before, at)
			first, firstErr := loader.Load(path)
			again, againErr := loader.Load(path)
			assert.Same(t, first, again, "not read twice")
			if firstErr != nil {
				assert.Same(t, firstErr, againErr, "not read twice")
			}

			write(tt.after, tt.modTime)
			changed, err := loader.Load(path)
			require.NoError(t, err)
			assert.Equal(t, loadText(t, t.TempDir(), tt.after).Aliases, changed.Aliases)
		})
	}
}
