package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NikitaCOEUR/dirvana/internal/auth"
)

const (
	testConfigA = `aliases:
  cmd_a: echo "from A"
`
	testConfigB = `aliases:
  cmd_b: echo "from B"
`
)

// TestExport_UnauthorizedWarning tests that a warning is shown when in a directory
// with a local config that is not authorized
func TestExport_UnauthorizedWarning(t *testing.T) {
	// Save and restore current directory
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(origDir); err != nil {
			t.Logf("Warning: failed to restore original directory: %v", err)
		}
	}()

	// Setup test directories - resolve symlinks for macOS compatibility
	tmpDir := resolveSymlinks(t, t.TempDir())
	dirA := filepath.Join(tmpDir, "A")
	dirB := filepath.Join(dirA, "B")

	// Create directory structure
	for _, dir := range []string{dirA, dirB} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("Failed to create directory %s: %v", dir, err)
		}
	}

	// Create config files
	configA := testConfigA
	configB := testConfigB

	if err := os.WriteFile(filepath.Join(dirA, ".dirvana.yml"), []byte(configA), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dirB, ".dirvana.yml"), []byte(configB), 0o644); err != nil {
		t.Fatal(err)
	}

	// Setup auth and cache
	authPath := filepath.Join(tmpDir, "auth.json")
	cachePath := filepath.Join(tmpDir, "cache.json")

	authMgr, err := auth.New(authPath)
	if err != nil {
		t.Fatal(err)
	}

	// Only authorize A, not B
	if err := authMgr.Allow(dirA); err != nil {
		t.Fatal(err)
	}

	// Navigate to B (unauthorized)
	if err := os.Chdir(dirB); err != nil {
		t.Fatal(err)
	}

	params := ExportParams{
		LogLevel:  "warn", // Enable warnings
		PrevDir:   dirA,
		CachePath: cachePath,
		AuthPath:  authPath,
	}

	told := watchTerminal(t)
	stdout := captureOutput(t, func() error {
		return Export(params)
	})
	if notice := told(); !strings.Contains(notice, "config found in "+dirB+" but not authorized") {
		t.Errorf("Expected to be told that B is not authorized, got %q", notice)
	}

	// Check that we still get the code from A
	if !strings.Contains(stdout, "cmd_a") {
		t.Errorf("Expected cmd_a from A in output")
	}

	// Check that we don't get code from B (unauthorized)
	if strings.Contains(stdout, "cmd_b") {
		t.Errorf("Should not have cmd_b from unauthorized B")
	}
}
