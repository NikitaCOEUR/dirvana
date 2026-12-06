package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/NikitaCOEUR/dirvana/internal/shell"
)

// Result represents the result of a setup operation
type Result struct {
	RCFile  string
	Updated bool
	Message string
}

// GetRCFilePath returns the RC file the given shell actually reads, which is
// not always in the home directory: zsh looks in $ZDOTDIR and fish under
// $XDG_CONFIG_HOME when they are set, and a hook written elsewhere never runs.
func GetRCFilePath(shellName string) (string, error) {
	switch shellName {
	case shell.Bash:
		return homeFile(".bashrc")
	case shell.Zsh:
		if zdotdir := os.Getenv("ZDOTDIR"); zdotdir != "" {
			return filepath.Join(zdotdir, ".zshrc"), nil
		}
		return homeFile(".zshrc")
	case shell.Fish:
		configHome, err := config.UserConfigHome()
		if err != nil {
			return "", err
		}
		return filepath.Join(configHome, "fish", "config.fish"), nil
	default:
		return "", fmt.Errorf("unsupported shell: %s (use bash, zsh, or fish)", shellName)
	}
}

// homeFile returns the path of name in the user's home directory.
func homeFile(name string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get home directory: %w", err)
	}
	return filepath.Join(home, name), nil
}

// checkDirenvConflict checks if direnv is installed and warns the user
func checkDirenvConflict(rcFile string) string {
	// Read RC file to check for direnv
	data, err := os.ReadFile(rcFile)
	if err != nil {
		return ""
	}

	content := string(data)
	if strings.Contains(content, "direnv") {
		return "\n⚠️  Warning: direnv detected in your shell configuration.\n" +
			"   Dirvana and direnv may conflict. Consider using only one of them.\n" +
			"   If you experience issues, remove direnv hooks from your shell config."
	}

	return ""
}

// InstallHook installs or updates the Dirvana hook using the best strategy
func InstallHook(shell string) (*Result, error) {
	// Upgrade path: strip the inline hook block that old releases wrote
	// directly into the RC file, so upgraded users don't end up with two
	// hooks. Done before strategy selection so it sees the cleaned file.
	legacyNote := ""
	rcFile, err := GetRCFilePath(shell)
	if err != nil {
		return nil, err
	}
	removed, err := cleanupLegacyHook(rcFile)
	if err != nil {
		return nil, fmt.Errorf("failed to remove legacy inline hook: %w", err)
	}
	if removed {
		legacyNote = "✓ Removed legacy inline hook from " + rcFile + "\n"
	}

	strategies, err := allStrategies(shell)
	if err != nil {
		return nil, err
	}
	strategy := strategies[0]

	updated := removed
	if !strategy.IsInstalled() || strategy.NeedsUpdate() {
		if err := strategy.Install(); err != nil {
			return nil, fmt.Errorf("failed to install hook: %w", err)
		}
		updated = true
	}
	message := legacyNote + strategy.GetMessage()

	// A hook another strategy installed earlier - before the RC file started
	// loading a drop-in directory, say - would stay behind: run at startup
	// alongside this one, and survive --uninstall
	others, err := uninstallAll(strategies[1:])
	if err != nil {
		return nil, err
	}
	if others != "" {
		message += "\n" + others
		updated = true
	}

	return &Result{
		RCFile:  strategy.GetRCFile(),
		Updated: updated,
		Message: message + "\n✓ Shell completion is up to date",
	}, nil
}

// uninstallAll removes the hook of every strategy that has one installed,
// returning their messages, one per line.
func uninstallAll(strategies []InstallStrategy) (string, error) {
	var messages []string
	for _, strategy := range strategies {
		if !strategy.IsInstalled() {
			continue
		}
		if err := strategy.Uninstall(); err != nil {
			return "", fmt.Errorf("failed to uninstall: %w", err)
		}
		messages = append(messages, strategy.GetMessage())
	}
	return strings.Join(messages, "\n"), nil
}

// IsHookInstalled checks if the Dirvana hook is installed, whichever strategy
// installed it
func IsHookInstalled(shell string) (bool, error) {
	state, err := InspectHook(shell)
	if err != nil {
		return false, err
	}
	return state.Installed, nil
}

// UninstallHook removes the Dirvana hook
func UninstallHook(shell string) (*Result, error) {
	rcFile, err := GetRCFilePath(shell)
	if err != nil {
		return nil, err
	}

	// Also strip the inline hook block left by old releases
	legacyRemoved, err := cleanupLegacyHook(rcFile)
	if err != nil {
		return nil, fmt.Errorf("failed to remove legacy inline hook: %w", err)
	}
	legacyNote := ""
	if legacyRemoved {
		legacyNote = "✓ Removed legacy inline hook from " + rcFile + "\n"
	}

	// Every strategy, not just today's: the hook may have been installed
	// another way, and leaving it would keep it running
	strategies, err := allStrategies(shell)
	if err != nil {
		return nil, err
	}
	removed, err := uninstallAll(strategies)
	if err != nil {
		return nil, err
	}

	if removed == "" {
		return &Result{
			RCFile:  rcFile,
			Updated: legacyRemoved,
			Message: legacyNote + "✓ Dirvana is not installed",
		}, nil
	}

	return &Result{
		RCFile:  rcFile,
		Updated: true,
		Message: legacyNote + removed,
	}, nil
}
