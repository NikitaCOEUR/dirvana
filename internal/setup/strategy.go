package setup

import (
	"fmt"
	"os"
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

// DirvanaComment marks the line an RC file sources the hook file from
const DirvanaComment = "# Dirvana"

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

// atomicWrite writes an RC or hook file atomically. A new file gets 0644
// (shell config files are conventionally world-readable), an existing one
// keeps its mode: an RC file made private may hold secrets.
func atomicWrite(filename string, data []byte) error {
	perm := os.FileMode(0o644)
	if info, err := os.Stat(filename); err == nil {
		perm = info.Mode().Perm()
	}
	return fsutil.AtomicWrite(filename, data, perm)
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

// hookNeedsUpdate reports whether hookFile differs from the hook this dirvana
// generates for shellName. A file that cannot be read needs writing anyway.
func hookNeedsUpdate(shellName, hookFile string) bool {
	currentHook, err := os.ReadFile(hookFile)
	if err != nil {
		return true
	}

	expectedHook, err := shell.GenerateHookCode(shellName, shell.BinaryPath())
	if err != nil {
		return true
	}
	return string(currentHook) != expectedHook
}

// messageOrUpToDate is the message of the last operation, or the up-to-date
// one when no operation had anything to report.
func messageOrUpToDate(message string) string {
	if message == "" {
		return MsgHookUpToDate
	}
	return message
}

// sourcedHookInstalled reports whether the hook file exists and rcFile
// references it, for the strategies that keep the hook out of the RC file.
func sourcedHookInstalled(hookPath, rcFile string) bool {
	if _, err := os.Stat(hookPath); os.IsNotExist(err) {
		return false
	}

	data, err := os.ReadFile(rcFile)
	if err != nil {
		return false
	}

	return hasActiveLine(string(data), hookPath)
}

// hasActiveLine reports whether a line of an RC file holds text, those the
// user commented out aside: a hook sourced from one never runs
func hasActiveLine(content, text string) bool {
	for _, line := range strings.Split(content, "\n") {
		if strings.Contains(line, text) && !strings.HasPrefix(strings.TrimSpace(line), "#") {
			return true
		}
	}
	return false
}

// uninstallSourcedHook removes the hook file and the lines sourcing it from
// rcFile, returning the message to show. rcLabel names rcFile in errors.
func uninstallSourcedHook(hookPath, rcFile, rcLabel string) (string, error) {
	if err := os.Remove(hookPath); err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("failed to remove hook file: %w", err)
	}

	data, err := os.ReadFile(rcFile)
	if err != nil {
		if os.IsNotExist(err) {
			return "✓ Nothing to uninstall", nil
		}
		return "", fmt.Errorf("failed to read %s: %w", rcLabel, err)
	}

	if err := atomicWrite(rcFile, []byte(removeSourcedHook(string(data), hookPath))); err != nil {
		return "", fmt.Errorf("failed to update %s: %w", rcLabel, err)
	}

	return fmt.Sprintf("✓ Removed hook file: %s\n✓ Removed line from %s", hookPath, rcFile), nil
}
