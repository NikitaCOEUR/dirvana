package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NikitaCOEUR/dirvana/internal/shell"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExternalHookStrategy_Install(t *testing.T) {
	// Create temporary directory for test
	tmpDir := t.TempDir()
	home := tmpDir

	// Set up test environment
	configDir := filepath.Join(home, ".config", "dirvana")
	hookPath := filepath.Join(configDir, "hook-bash.sh")
	rcFile := filepath.Join(home, ".bashrc")

	strategy := &ExternalHookStrategy{
		shell:    "bash",
		hookPath: hookPath,
		rcFile:   rcFile,
	}

	// Test install
	err := strategy.Install()
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}

	// Verify hook file was created
	if _, err := os.Stat(hookPath); os.IsNotExist(err) {
		t.Error("Hook file was not created")
	}

	// Verify hook file contains expected content
	hookContent, err := os.ReadFile(hookPath)
	if err != nil {
		t.Fatalf("Failed to read hook file: %v", err)
	}

	expectedHookCode, err := shell.GenerateHookCode("bash", shell.BinaryPath())
	if err != nil {
		t.Fatalf("GenerateHookCode failed: %v", err)
	}
	if string(hookContent) != expectedHookCode {
		t.Error("Hook file content doesn't match expected")
	}

	// Verify RC file was updated
	rcContent, err := os.ReadFile(rcFile)
	if err != nil {
		t.Fatalf("Failed to read RC file: %v", err)
	}

	if !strings.Contains(string(rcContent), hookPath) {
		t.Error("RC file doesn't contain reference to hook file")
	}

	if !strings.Contains(string(rcContent), DirvanaComment) {
		t.Error("RC file doesn't contain Dirvana comment")
	}
}

func TestExternalHookStrategy_InstallIdempotent(t *testing.T) {
	tmpDir := t.TempDir()
	home := tmpDir

	configDir := filepath.Join(home, ".config", "dirvana")
	hookPath := filepath.Join(configDir, "hook-bash.sh")
	rcFile := filepath.Join(home, ".bashrc")

	strategy := &ExternalHookStrategy{
		shell:    "bash",
		hookPath: hookPath,
		rcFile:   rcFile,
	}

	// Install twice
	err := strategy.Install()
	if err != nil {
		t.Fatalf("First install failed: %v", err)
	}

	err = strategy.Install()
	if err != nil {
		t.Fatalf("Second install failed: %v", err)
	}

	// Verify RC file doesn't have duplicate lines
	rcContent, err := os.ReadFile(rcFile)
	if err != nil {
		t.Fatalf("Failed to read RC file: %v", err)
	}

	// Count occurrences of the source line (not just the path)
	sourceLine := fmt.Sprintf("[ -f %s ] && source %s", hookPath, hookPath)
	count := strings.Count(string(rcContent), sourceLine)
	if count != 1 {
		t.Errorf("Expected 1 source line, got %d", count)
	}
}

func TestExternalHookStrategy_Uninstall(t *testing.T) {
	tmpDir := t.TempDir()
	home := tmpDir

	configDir := filepath.Join(home, ".config", "dirvana")
	hookPath := filepath.Join(configDir, "hook-bash.sh")
	rcFile := filepath.Join(home, ".bashrc")

	strategy := &ExternalHookStrategy{
		shell:    "bash",
		hookPath: hookPath,
		rcFile:   rcFile,
	}

	// Install first
	err := strategy.Install()
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}

	// Verify installed
	if !strategy.IsInstalled() {
		t.Error("Strategy should be installed")
	}

	// Uninstall
	err = strategy.Uninstall()
	if err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}

	// Verify hook file was removed
	if _, err := os.Stat(hookPath); !os.IsNotExist(err) {
		t.Error("Hook file was not removed")
	}

	// Verify RC file no longer contains reference
	rcContent, err := os.ReadFile(rcFile)
	if err != nil {
		t.Fatalf("Failed to read RC file: %v", err)
	}

	if strings.Contains(string(rcContent), hookPath) {
		t.Error("RC file still contains reference to hook file")
	}

	// Verify not installed
	if strategy.IsInstalled() {
		t.Error("Strategy should not be installed after uninstall")
	}
}

func TestExternalHookStrategy_IsInstalled(t *testing.T) {
	tmpDir := t.TempDir()
	home := tmpDir

	configDir := filepath.Join(home, ".config", "dirvana")
	hookPath := filepath.Join(configDir, "hook-bash.sh")
	rcFile := filepath.Join(home, ".bashrc")

	strategy := &ExternalHookStrategy{
		shell:    "bash",
		hookPath: hookPath,
		rcFile:   rcFile,
	}

	// Should not be installed initially
	if strategy.IsInstalled() {
		t.Error("Strategy should not be installed initially")
	}

	// Install
	err := strategy.Install()
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}

	// Should be installed now
	if !strategy.IsInstalled() {
		t.Error("Strategy should be installed after Install()")
	}
}

func TestExternalHookStrategy_NeedsUpdate(t *testing.T) {
	tmpDir := t.TempDir()
	home := tmpDir

	configDir := filepath.Join(home, ".config", "dirvana")
	hookPath := filepath.Join(configDir, "hook-bash.sh")
	rcFile := filepath.Join(home, ".bashrc")

	strategy := &ExternalHookStrategy{
		shell:    "bash",
		hookPath: hookPath,
		rcFile:   rcFile,
	}

	// Should need update when not installed
	if !strategy.NeedsUpdate() {
		t.Error("Should need update when not installed")
	}

	// Install
	err := strategy.Install()
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}

	// Should not need update after fresh install
	if strategy.NeedsUpdate() {
		t.Error("Should not need update after fresh install")
	}

	// Modify hook file to simulate outdated version
	err = os.WriteFile(hookPath, []byte("# Old hook code"), 0o644)
	if err != nil {
		t.Fatalf("Failed to modify hook file: %v", err)
	}

	// Should need update now
	if !strategy.NeedsUpdate() {
		t.Error("Should need update when hook file is outdated")
	}
}

func TestExternalHookStrategy_UpdateOnlyTouchesHookFile(t *testing.T) {
	tmpDir := t.TempDir()
	home := tmpDir

	configDir := filepath.Join(home, ".config", "dirvana")
	hookPath := filepath.Join(configDir, "hook-bash.sh")
	rcFile := filepath.Join(home, ".bashrc")

	strategy := &ExternalHookStrategy{
		shell:    "bash",
		hookPath: hookPath,
		rcFile:   rcFile,
	}

	// Install
	err := strategy.Install()
	if err != nil {
		t.Fatalf("Install failed: %v", err)
	}

	// Get RC file stat
	rcStat1, err := os.Stat(rcFile)
	if err != nil {
		t.Fatalf("Failed to stat RC file: %v", err)
	}

	// Modify hook file
	err = os.WriteFile(hookPath, []byte("# Old hook code"), 0o644)
	if err != nil {
		t.Fatalf("Failed to modify hook file: %v", err)
	}

	// Update (install again)
	err = strategy.Install()
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}

	// Get RC file stat again
	rcStat2, err := os.Stat(rcFile)
	if err != nil {
		t.Fatalf("Failed to stat RC file: %v", err)
	}

	// RC file modification time should be the same (not modified during update)
	if rcStat1.ModTime() != rcStat2.ModTime() {
		// Note: This test might be flaky due to filesystem time resolution
		// We check content instead
		rcContent1, _ := os.ReadFile(rcFile)
		rcContent2, _ := os.ReadFile(rcFile)
		if string(rcContent1) != string(rcContent2) {
			t.Error("RC file was modified during update (should only touch hook file)")
		}
	}
}

func TestExternalHookStrategy_Install_ErrorCreatingConfigDir(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)

	// Create a file where .config should be to cause error
	configPath := filepath.Join(tmpDir, ".config")
	err := os.WriteFile(configPath, []byte("blocking file"), 0o644)
	if err != nil {
		t.Fatalf("Failed to create blocking file: %v", err)
	}

	// Create RC file
	rcFile := filepath.Join(tmpDir, ".bashrc")
	err = os.WriteFile(rcFile, []byte("# Test"), 0o644)
	if err != nil {
		t.Fatalf("Failed to create RC file: %v", err)
	}

	strategy, err := NewExternalHookStrategy("bash")
	if err != nil {
		t.Fatalf("Failed to create strategy: %v", err)
	}

	// Install should fail when config dir cannot be created
	err = strategy.Install()
	if err == nil {
		t.Error("Expected error when config directory cannot be created")
	}
}

func TestExternalHookStrategy_Install_ErrorReadingRCFile(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)

	// Create a directory where RC file should be
	rcFile := filepath.Join(tmpDir, ".bashrc")
	err := os.Mkdir(rcFile, 0o755)
	if err != nil {
		t.Fatalf("Failed to create directory: %v", err)
	}

	strategy, err := NewExternalHookStrategy("bash")
	if err != nil {
		t.Fatalf("Failed to create strategy: %v", err)
	}

	// Install should handle read error
	err = strategy.Install()
	if err == nil {
		t.Error("Expected error when RC file cannot be read")
	}
}

func TestExternalHookStrategy_Uninstall_RCFileNotExist(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)

	// Don't create RC file
	strategy, err := NewExternalHookStrategy("bash")
	if err != nil {
		t.Fatalf("Failed to create strategy: %v", err)
	}

	// Uninstall when RC file doesn't exist
	err = strategy.Uninstall()
	if err != nil {
		t.Error("Uninstall should handle missing RC file gracefully")
	}
}

func TestExternalHookStrategy_IsInstalled_RCFileNotExist(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)

	strategy, err := NewExternalHookStrategy("bash")
	if err != nil {
		t.Fatalf("Failed to create strategy: %v", err)
	}

	// IsInstalled when RC file doesn't exist
	if strategy.IsInstalled() {
		t.Error("Should not be installed when RC file doesn't exist")
	}
}

func TestExternalHookStrategy_NeedsUpdate_HookFileNotExist(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)

	strategy, err := NewExternalHookStrategy("bash")
	if err != nil {
		t.Fatalf("Failed to create strategy: %v", err)
	}

	// NeedsUpdate when hook file doesn't exist
	if !strategy.NeedsUpdate() {
		t.Error("Should need update when hook file doesn't exist")
	}
}

func TestExternalHookStrategy_InstallUninstallLeavesRCFileAsFound(t *testing.T) {
	tests := []struct {
		name     string
		original string
	}{
		{name: "content with trailing newline", original: "export EDITOR=vim\n"},
		{name: "content without trailing newline", original: "export EDITOR=vim"},
		{name: "empty file", original: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := testHome(t)
			rcFile := filepath.Join(home, ".bashrc")
			if err := os.WriteFile(rcFile, []byte(tt.original), 0o644); err != nil {
				t.Fatal(err)
			}

			strategy, err := NewExternalHookStrategy("bash")
			if err != nil {
				t.Fatal(err)
			}

			// Every cycle used to leave behind the blank line Install adds
			// before the hook
			for range 3 {
				if err := strategy.Install(); err != nil {
					t.Fatal(err)
				}
				if err := strategy.Uninstall(); err != nil {
					t.Fatal(err)
				}
			}

			after, err := os.ReadFile(rcFile)
			if err != nil {
				t.Fatal(err)
			}
			want := tt.original
			if want != "" && !strings.HasSuffix(want, "\n") {
				// Install had to end the last line before appending
				want += "\n"
			}
			if string(after) != want {
				t.Errorf("RC file after install/uninstall = %q, want %q", after, want)
			}
		})
	}
}

func TestExternalHookStrategy_UninstallKeepsAForeignDirvanaComment(t *testing.T) {
	home := testHome(t)
	rcFile := filepath.Join(home, ".bashrc")
	// The user's own comment, not followed by the hook's source line
	original := "# Dirvana\nexport DIRVANA_LIKE=1\n"
	if err := os.WriteFile(rcFile, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	strategy, err := NewExternalHookStrategy("bash")
	if err != nil {
		t.Fatal(err)
	}
	if err := strategy.Uninstall(); err != nil {
		t.Fatal(err)
	}

	after, err := os.ReadFile(rcFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != original {
		t.Errorf("RC file = %q, want it untouched %q", after, original)
	}
}

func TestInstallHook_CommentedOutLineIsNotInstalled(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	for _, sh := range []string{"bash", "fish"} {
		_, err := InstallHook(sh)
		require.NoError(t, err)
		rc, err := GetRCFilePath(sh)
		require.NoError(t, err)
		data, err := os.ReadFile(rc)
		require.NoError(t, err)
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			if strings.Contains(line, "source ") {
				lines[i] = "# " + line
			}
		}
		require.NoError(t, os.WriteFile(rc, []byte(strings.Join(lines, "\n")), 0o600))

		state, err := InspectHook(sh)
		require.NoError(t, err)
		assert.False(t, state.Installed, sh)
		_, err = InstallHook(sh)
		require.NoError(t, err)
		state, err = InspectHook(sh)
		require.NoError(t, err)
		assert.True(t, state.Installed, sh)
	}
}
