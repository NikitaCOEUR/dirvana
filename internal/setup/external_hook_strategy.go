package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/NikitaCOEUR/dirvana/internal/shell"
)

// ExternalHookStrategy implements hook installation using an external hook file
type ExternalHookStrategy struct {
	shell    string
	hookPath string
	rcFile   string
	message  string
}

// NewExternalHookStrategy creates a new external hook strategy
func NewExternalHookStrategy(shell string) (*ExternalHookStrategy, error) {
	configDir, err := config.Dir()
	if err != nil {
		return nil, err
	}
	return newExternalHookStrategy(shell, configDir)
}

// newExternalHookStrategy creates an external hook strategy keeping its hook
// file in configDir.
func newExternalHookStrategy(shell, configDir string) (*ExternalHookStrategy, error) {
	hookPath := filepath.Join(configDir, fmt.Sprintf("hook-%s.sh", shell))

	rcFile, err := GetRCFilePath(shell)
	if err != nil {
		return nil, err
	}

	return &ExternalHookStrategy{
		shell:    shell,
		hookPath: hookPath,
		rcFile:   rcFile,
	}, nil
}

// Install installs the hook using external file strategy
func (s *ExternalHookStrategy) Install() error {
	// Step 1: Create hook file with all logic
	hookCode, err := shell.GenerateHookCode(s.shell, shell.BinaryPath())
	if err != nil {
		return fmt.Errorf("failed to generate hook code: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(s.hookPath), 0o755); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	if err := atomicWrite(s.hookPath, []byte(hookCode)); err != nil {
		return fmt.Errorf("failed to create hook file: %w", err)
	}

	// Step 2: Add single source line to RC file (if not present)
	hookWord := shell.CommandWord(s.shell, s.hookPath)
	sourceLine := fmt.Sprintf("[ -f %s ] && source %s", hookWord, hookWord)

	data, err := os.ReadFile(s.rcFile)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to read RC file: %w", err)
	}

	content := string(data)

	// Check if already present by looking for the source line
	if strings.Contains(content, sourceLine) {
		s.message = fmt.Sprintf("✓ Hook file updated at %s\n✓ RC file already configured", s.hookPath)
		return nil
	}

	// Append single line with comment
	newContent := content
	if len(newContent) > 0 && !strings.HasSuffix(newContent, "\n") {
		newContent += "\n"
	}
	newContent += fmt.Sprintf("\n%s\n%s\n", DirvanaComment, sourceLine)

	if err := atomicWrite(s.rcFile, []byte(newContent)); err != nil {
		return fmt.Errorf("failed to update RC file: %w", err)
	}

	warning := checkDirenvConflict(s.rcFile)
	s.message = fmt.Sprintf("✓ Hook created at %s\n✓ Added single line to %s%s",
		s.hookPath, s.rcFile, warning)

	return nil
}

// Uninstall removes the hook
func (s *ExternalHookStrategy) Uninstall() error {
	message, err := uninstallSourcedHook(s.hookPath, s.rcFile, "RC file")
	if err != nil {
		return err
	}
	s.message = message
	return nil
}

// IsInstalled checks if the hook file exists and the RC file sources it
func (s *ExternalHookStrategy) IsInstalled() bool {
	return sourcedHookInstalled(s.hookPath, s.rcFile)
}

// NeedsUpdate checks if the hook needs to be updated
func (s *ExternalHookStrategy) NeedsUpdate() bool {
	return hookNeedsUpdate(s.shell, s.hookPath)
}

// GetMessage returns a user-friendly message
func (s *ExternalHookStrategy) GetMessage() string {
	return messageOrUpToDate(s.message)
}

// GetRCFile returns the RC file path
func (s *ExternalHookStrategy) GetRCFile() string {
	return s.rcFile
}

// HookFile returns the external hook file the RC file sources
func (s *ExternalHookStrategy) HookFile() string {
	return s.hookPath
}
