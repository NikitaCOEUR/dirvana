package setup

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/NikitaCOEUR/dirvana/internal/shell"
)

// FishHookStrategy implements hook installation for Fish shell
// Fish requires special handling because the hook must be inside the `if status is-interactive` block
type FishHookStrategy struct {
	hookPath string
	rcFile   string
	message  string
}

// NewFishHookStrategy creates a new Fish hook strategy
func NewFishHookStrategy() (*FishHookStrategy, error) {
	configDir, err := config.Dir()
	if err != nil {
		return nil, err
	}
	hookPath := filepath.Join(configDir, "hook-fish.sh")

	rcFile, err := GetRCFilePath(shell.Fish)
	if err != nil {
		return nil, err
	}

	return &FishHookStrategy{
		hookPath: hookPath,
		rcFile:   rcFile,
	}, nil
}

// Install installs the hook for Fish shell
func (s *FishHookStrategy) Install() error {
	// Step 1: Create hook file
	hookCode, err := shell.GenerateHookCode(shell.Fish, shell.BinaryPath())
	if err != nil {
		return fmt.Errorf("failed to generate hook code: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(s.hookPath), 0o755); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	if err := atomicWrite(s.hookPath, []byte(hookCode)); err != nil {
		return fmt.Errorf("failed to create hook file: %w", err)
	}

	// Step 2: Add source line to config.fish inside is-interactive block
	hookWord := shell.CommandWord(shell.Fish, s.hookPath)
	sourceLine := fmt.Sprintf("    test -f %s; and source %s", hookWord, hookWord)

	// Check if RC file exists
	data, err := os.ReadFile(s.rcFile)
	if err != nil {
		if os.IsNotExist(err) {
			// Create config.fish with proper structure
			content := fmt.Sprintf(`if status is-interactive
    # Commands to run in interactive sessions can go here
    %s
%s
end
`, DirvanaComment, sourceLine)
			if err := os.MkdirAll(filepath.Dir(s.rcFile), 0o755); err != nil {
				return fmt.Errorf("failed to create fish config directory: %w", err)
			}
			if err := atomicWrite(s.rcFile, []byte(content)); err != nil {
				return fmt.Errorf("failed to create config file: %w", err)
			}
			s.message = fmt.Sprintf("✓ Hook created at %s\n✓ Created %s with Dirvana hook", s.hookPath, s.rcFile)
			return nil
		}
		return fmt.Errorf("failed to read config file: %w", err)
	}

	content := string(data)

	// Check if already present - look for both the source line and the hook path reference
	if hasActiveLine(content, s.hookPath) {
		s.message = fmt.Sprintf("✓ Hook file updated at %s\n✓ Config file already configured", s.hookPath)
		return nil
	}

	// Insert source line inside is-interactive block
	newContent, err := s.insertIntoInteractiveBlock(content, sourceLine)
	if err != nil {
		return fmt.Errorf("failed to insert hook: %w", err)
	}

	if err := atomicWrite(s.rcFile, []byte(newContent)); err != nil {
		return fmt.Errorf("failed to update config file: %w", err)
	}

	s.message = fmt.Sprintf("✓ Hook created at %s\n✓ Added to %s inside is-interactive block", s.hookPath, s.rcFile)
	return nil
}

// insertIntoInteractiveBlock inserts the source line inside the `if status is-interactive` block
func (s *FishHookStrategy) insertIntoInteractiveBlock(content, sourceLine string) (string, error) {
	var result bytes.Buffer
	scanner := bufio.NewScanner(strings.NewReader(content))

	insertedHook := false

	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		result.WriteString(line + "\n")

		// Right after the opening line, and nowhere else: the block's first
		// "end" may close a nested if or function, and an else branch may sit
		// before its own
		if !insertedHook && opensInteractiveBlock(trimmed) {
			result.WriteString("    " + DirvanaComment + "\n")
			result.WriteString(sourceLine + "\n")
			insertedHook = true
		}
	}

	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("failed to scan file: %w", err)
	}

	// If no is-interactive block found, create one at the end
	if !insertedHook {
		if !strings.HasSuffix(result.String(), "\n\n") {
			if !strings.HasSuffix(result.String(), "\n") {
				result.WriteString("\n")
			}
			result.WriteString("\n")
		}
		result.WriteString("if status is-interactive\n")
		result.WriteString("    # Commands to run in interactive sessions can go here\n")
		result.WriteString("    " + DirvanaComment + "\n")
		result.WriteString(sourceLine + "\n")
		result.WriteString("end\n")
	}

	return result.String(), nil
}

// opensInteractiveBlock reports whether a line opens a block run by every
// interactive shell: one with another condition would not always run the
// hook, and one closed on the same line has no inside.
func opensInteractiveBlock(line string) bool {
	code := strings.TrimSpace(shellComment.ReplaceAllString(line, ""))
	code = strings.Join(strings.Fields(strings.TrimSuffix(code, ";")), " ")
	return code == "if status is-interactive" || code == "if status --is-interactive"
}

// Uninstall removes the hook
func (s *FishHookStrategy) Uninstall() error {
	message, err := uninstallSourcedHook(s.hookPath, s.rcFile, "config file")
	if err != nil {
		return err
	}
	s.message = message
	return nil
}

// IsInstalled checks if the hook file exists and the config file sources it
func (s *FishHookStrategy) IsInstalled() bool {
	return sourcedHookInstalled(s.hookPath, s.rcFile)
}

// NeedsUpdate checks if the hook needs to be updated
func (s *FishHookStrategy) NeedsUpdate() bool {
	return hookNeedsUpdate(shell.Fish, s.hookPath)
}

// GetMessage returns a user-friendly message
func (s *FishHookStrategy) GetMessage() string {
	return messageOrUpToDate(s.message)
}

// GetRCFile returns the config file path
func (s *FishHookStrategy) GetRCFile() string {
	return s.rcFile
}

// HookFile returns the hook file config.fish sources
func (s *FishHookStrategy) HookFile() string {
	return s.hookPath
}
