package setup

import (
	"strings"

	"github.com/NikitaCOEUR/dirvana/internal/fsutil"
	"github.com/NikitaCOEUR/dirvana/internal/shell"
)

// InstallStrategy defines the interface for different hook installation strategies
type InstallStrategy interface {
	// Install installs the hook using the strategy
	Install() error
	// Uninstall removes the hook
	Uninstall() error
	// IsInstalled checks if the hook is currently installed
	IsInstalled() bool
	// NeedsUpdate checks if the hook needs to be updated
	NeedsUpdate() bool
	// GetMessage returns a user-friendly message about the installation
	GetMessage() string
	// GetRCFile returns the RC file path (if applicable)
	GetRCFile() string
	// HookFile returns the file holding the hook code itself, which is not
	// the RC file whenever the strategy keeps it separate.
	HookFile() string
}

// Common messages used across strategies
const (
	MsgHookUpToDate = "✓ Dirvana hook is up to date"
)

// SelectInstallStrategy selects the best installation strategy for the given shell
func SelectInstallStrategy(shellName string) (InstallStrategy, error) {
	// Fish requires special handling due to is-interactive block
	if shellName == shell.Fish {
		return NewFishHookStrategy()
	}

	// Try drop-in strategy first (cleanest approach)
	dropIn, err := NewDropInStrategy(shellName)
	if err == nil && dropIn.IsSupported() {
		return dropIn, nil
	}

	// Fallback to external hook strategy
	return NewExternalHookStrategy(shellName)
}

// atomicWrite writes an RC or hook file atomically (0644: shell config
// files are conventionally world-readable)
func atomicWrite(filename string, data []byte) error {
	return fsutil.AtomicWrite(filename, data, 0o644)
}

// removeSourcedHook drops the comment and source line Install added for
// hookPath, and the blank line Install puts before them so that cycles of
// install and uninstall do not grow the file. A comment not followed by that
// source line belongs to the user and stays.
func removeSourcedHook(content, hookPath string) string {
	lines := strings.Split(content, "\n")
	kept := make([]string, 0, len(lines))

	for i := 0; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == DirvanaComment && i+1 < len(lines) && strings.Contains(lines[i+1], hookPath) {
			if n := len(kept); n > 0 && strings.TrimSpace(kept[n-1]) == "" {
				kept = kept[:n-1]
			}
			i++
			continue
		}
		kept = append(kept, lines[i])
	}

	return strings.Join(kept, "\n")
}
