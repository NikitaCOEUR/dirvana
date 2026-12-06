// Package setup provides shell hook installation strategies for dirvana.
package setup

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/NikitaCOEUR/dirvana/internal/shell"
)

// DropInStrategy implements hook installation using shell drop-in directories
// This is the cleanest approach when supported (e.g., .bashrc.d on Ubuntu/Debian)
type DropInStrategy struct {
	shell      string
	dropInDir  string
	dropInFile string
	rcFile     string
	message    string
}

// NewDropInStrategy creates a new drop-in strategy
func NewDropInStrategy(shell string) (*DropInStrategy, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}

	dropInDir := filepath.Join(home, fmt.Sprintf(".%src.d", shell))
	dropInFile := filepath.Join(dropInDir, "dirvana.sh")

	rcFile, err := GetRCFilePath(shell)
	if err != nil {
		return nil, err
	}

	return &DropInStrategy{
		shell:      shell,
		dropInDir:  dropInDir,
		dropInFile: dropInFile,
		rcFile:     rcFile,
	}, nil
}

// IsSupported reports whether the RC file loads the drop-in directory in a
// way that reaches dirvana's file. Mentioning the directory is not enough -
// in a comment, or in a [ -d ] test - and neither is a loop over *.zsh, which
// skips dirvana.sh: the hook would be written and never run.
func (s *DropInStrategy) IsSupported() bool {
	data, err := os.ReadFile(s.rcFile)
	if err != nil {
		return false
	}

	dirName, fileName := filepath.Base(s.dropInDir), filepath.Base(s.dropInFile)
	for _, line := range strings.Split(string(data), "\n") {
		if loadsDropInFile(line, dirName, fileName) {
			return true
		}
	}
	return false
}

var (
	shellComment = regexp.MustCompile(`(^|\s)#.*`)
	// source, its . spelling, or a for loop handing each file to one of them
	loadCommand = regexp.MustCompile(`(^|[\s;&|({])(source|\.|for)\s`)
	unquote     = strings.NewReplacer(`"`, "", "'", "")
)

// loadsDropInFile reports whether a line of shell sources, or loops over, a
// path in dirName whose pattern matches fileName.
func loadsDropInFile(line, dirName, fileName string) bool {
	code := shellComment.ReplaceAllString(line, "")
	if !loadCommand.MatchString(code) {
		return false
	}

	for _, word := range strings.Fields(unquote.Replace(code)) {
		_, pattern, found := strings.Cut(word, dirName+"/")
		if !found {
			continue
		}
		pattern = strings.TrimRight(pattern, ";")
		// A zsh glob qualifier such as (N) filters by file type, not by name
		if i := strings.IndexByte(pattern, '('); i >= 0 {
			pattern = pattern[:i]
		}
		if matched, _ := filepath.Match(pattern, fileName); matched {
			return true
		}
	}
	return false
}

// Install installs the hook using drop-in directory
func (s *DropInStrategy) Install() error {
	// Create drop-in directory if needed
	if err := os.MkdirAll(s.dropInDir, 0o755); err != nil {
		return fmt.Errorf("failed to create drop-in directory: %w", err)
	}

	hookCode, err := shell.GenerateHookCode(s.shell, shell.BinaryPath())
	if err != nil {
		return fmt.Errorf("failed to generate hook code: %w", err)
	}
	if err := atomicWrite(s.dropInFile, []byte(hookCode)); err != nil {
		return fmt.Errorf("failed to create drop-in file: %w", err)
	}

	warning := checkDirenvConflict(s.rcFile)
	s.message = fmt.Sprintf("✓ Hook installed to %s\n✓ No modification to %s needed!%s",
		s.dropInFile, s.rcFile, warning)

	return nil
}

// Uninstall removes the drop-in file
func (s *DropInStrategy) Uninstall() error {
	if err := os.Remove(s.dropInFile); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove drop-in file: %w", err)
	}

	s.message = fmt.Sprintf("✓ Removed %s", s.dropInFile)
	return nil
}

// IsInstalled checks if the drop-in file exists
func (s *DropInStrategy) IsInstalled() bool {
	_, err := os.Stat(s.dropInFile)
	return err == nil
}

// NeedsUpdate checks if the hook needs to be updated
func (s *DropInStrategy) NeedsUpdate() bool {
	// Check if hook file content matches current version
	currentHook, err := os.ReadFile(s.dropInFile)
	if err != nil {
		return true
	}

	expectedHook, err := shell.GenerateHookCode(s.shell, shell.BinaryPath())
	if err != nil {
		return true
	}
	return string(currentHook) != expectedHook
}

// GetMessage returns a user-friendly message
func (s *DropInStrategy) GetMessage() string {
	if s.message == "" {
		return MsgHookUpToDate
	}
	return s.message
}

// GetRCFile returns the RC file path
func (s *DropInStrategy) GetRCFile() string {
	return s.rcFile
}

// HookFile returns the drop-in file, which is where the hook code lives; the
// RC file is untouched by this strategy.
func (s *DropInStrategy) HookFile() string {
	return s.dropInFile
}
