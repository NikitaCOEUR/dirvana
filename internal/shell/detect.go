package shell

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Supported shells
const (
	// Bash represents the bash shell
	Bash = "bash"
	// Zsh represents the zsh shell
	Zsh = "zsh"
	// Fish represents the fish shell
	Fish = "fish"
)

// Detect determines the shell type based on the flag or environment,
// defaulting to bash when nothing can be detected.
func Detect(shellFlag string) string {
	if s := DetectRaw(shellFlag); s != "" {
		return s
	}
	return Bash
}

// DetectRaw determines the shell type based on the flag or environment.
// Unlike Detect it returns "" when no shell could be identified, letting
// callers distinguish a real detection from the bash fallback.
// Detection priority:
// 1. Explicit shell flag (if not "auto")
// 2. DIRVANA_SHELL env var (set by hook, most reliable)
// 3. Parent process detection (Linux via /proc)
// 4. SHELL env var (login shell, less reliable)
//
// FISH_VERSION, ZSH_VERSION and BASH_VERSION are no help: the shells set
// them without exporting them, so dirvana never sees them.
func DetectRaw(shellFlag string) string {
	if shellFlag != "auto" && shellFlag != "" {
		return shellFlag
	}

	// Try DIRVANA_SHELL env var (set by hook)
	if dirvanaShell := os.Getenv("DIRVANA_SHELL"); dirvanaShell != "" {
		return dirvanaShell
	}

	// Try to detect from parent process (works on Linux)
	if parentShell := detectShellFromParentProcess(); parentShell != "" {
		return parentShell
	}

	// Try SHELL env var (usually set to login shell, less reliable)
	if sh := os.Getenv("SHELL"); sh != "" {
		return parseShellName(sh)
	}

	return ""
}

// parseShellName names the shell a program path runs ("/usr/bin/fish"),
// argv[0] included: a login shell starts it with a dash ("-zsh"). Only the
// program name counts - a directory named fishing says nothing about it.
func parseShellName(path string) string {
	name := strings.TrimPrefix(filepath.Base(strings.ToLower(path)), "-")
	switch name {
	case Bash, Zsh, Fish:
		return name
	}
	return ""
}

// shellFromCmdline names the shell running a process from its
// NUL-separated /proc command line. The arguments are a script path or
// options, which can mention any shell.
func shellFromCmdline(cmdline string) string {
	argv0, _, _ := strings.Cut(cmdline, "\x00")
	return parseShellName(argv0)
}

// detectShellFromParentProcess tries to detect the shell by reading the parent process name
func detectShellFromParentProcess() string {
	// Try to read /proc/$PPID/cmdline (Linux)
	cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", os.Getppid()))
	if err == nil {
		return shellFromCmdline(string(cmdline))
	}

	// On macOS, we could use ps, but that's more complex
	// For now, return empty to fall back to other detection methods
	return ""
}

// BinaryPath returns the path of the running dirvana binary so that
// generated hooks work even when dirvana is not on $PATH. Falls back to
// the bare name if the executable path cannot be resolved.
func BinaryPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "dirvana"
	}
	return binaryPath(os.Args[0], exe)
}

// binaryPath prefers the path dirvana was started by over exe, the file it
// resolves to. Package managers (Homebrew, nix, mise) install a link that
// stays put and point it at a versioned file that the next upgrade and
// cleanup remove: a hook or an alias holding the resolved path would stop
// working then. The started path is only kept if it is the running file.
func binaryPath(arg0, exe string) string {
	started := arg0
	if !strings.ContainsRune(arg0, filepath.Separator) {
		found, err := exec.LookPath(arg0)
		if err != nil {
			return exe
		}
		started = found
	}
	abs, err := filepath.Abs(started)
	if err != nil {
		return exe
	}
	startedInfo, err1 := os.Stat(abs) //nolint:gosec // how this process was started, only compared with the running file
	exeInfo, err2 := os.Stat(exe)
	if err1 != nil || err2 != nil || !os.SameFile(startedInfo, exeInfo) {
		return exe
	}
	return abs
}
