package cli

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/NikitaCOEUR/dirvana/internal/auth"
	"github.com/NikitaCOEUR/dirvana/internal/cache"
	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/NikitaCOEUR/dirvana/internal/core"
	"github.com/NikitaCOEUR/dirvana/internal/logger"
	"github.com/NikitaCOEUR/dirvana/internal/shell"
	"github.com/NikitaCOEUR/dirvana/internal/tui"
)

// AllowParams contains parameters for the Allow command
type AllowParams struct {
	AuthPath         string
	PathToAllow      string
	CachePath        string
	LogLevel         string
	AutoApproveShell bool
}

// Allow authorizes a directory and optionally loads the environment
func Allow(params AllowParams) error {
	log := logger.New(params.LogLevel, os.Stderr)

	authMgr, err := auth.New(params.AuthPath)
	if err != nil {
		return fmt.Errorf("failed to initialize auth: %w", err)
	}

	alreadyAllowed, err := authMgr.IsAllowed(params.PathToAllow)
	if err != nil {
		return fmt.Errorf("failed to check authorization: %w", err)
	}
	if alreadyAllowed {
		// Still settle the sh: commands: rerunning allow is how a declined
		// or since-changed set gets approved, and what the decline message
		// tells the user to do
		fmt.Printf("Already authorized: %s\n", tui.Escape(params.PathToAllow))
		describe(params.PathToAllow, authMgr, log)
		warnOthersCanWrite(params.PathToAllow)
		return handleShellApproval(params.PathToAllow, authMgr, params.AutoApproveShell, log)
	}

	if err := authMgr.Allow(params.PathToAllow); err != nil {
		return fmt.Errorf("failed to authorize: %w", err)
	}

	// Invalidate cache for the authorized directory
	// This ensures the config will be reloaded with proper authorization
	if params.CachePath != "" {
		cacheStorage, err := cache.New(params.CachePath)
		if err == nil {
			if err := cacheStorage.Delete(params.PathToAllow); err != nil {
				// Log but don't fail - cache invalidation is not critical
				fmt.Fprintf(os.Stderr, "Warning: failed to invalidate cache: %v\n", err)
			}
		}
	}

	fmt.Printf("Authorized: %s\n", tui.Escape(params.PathToAllow))
	describe(params.PathToAllow, authMgr, log)
	warnOthersCanWrite(params.PathToAllow)

	// Handle the env sh: commands consent in the same interaction instead
	// of surprising the user with a prompt in the middle of the next cd
	if err := handleShellApproval(params.PathToAllow, authMgr, params.AutoApproveShell, log); err != nil {
		return err
	}

	// If we're in the authorized directory, suggest loading the environment
	currentDir, err := os.Getwd()
	if err == nil && currentDir == params.PathToAllow && config.HasLocalConfig(currentDir) {
		fmt.Println("\n💡 Tip: Run 'eval \"$(dirvana export)\"' to load the environment in your current shell")
		fmt.Println("\tOr run 'cd ..' then 'cd -' to reload the environment")
	}

	return nil
}

// pathArgument writes a path so that it can be pasted after a command
func pathArgument(path string) string {
	return tui.Escape(shell.CommandWord(detectTargetShell(), path))
}

// warnOthersCanWrite tells when another user of the machine could change the
// config of dir: what is authorized is the directory, whatever it then holds
func warnOthersCanWrite(dir string) {
	path := config.FindConfigInDir(dir)
	if path == "" {
		return
	}
	for _, p := range []string{path, dir} {
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		// Not for the group: with a umask of 002, it is the user alone
		if info.Mode().Perm()&0o002 != 0 {
			fmt.Printf("⚠️  Any user of this machine can change %s, and so what runs in your shell\n   Run: chmod o-w %s\n", tui.Escape(p), pathArgument(p))
		}
		if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Uid != 0 && int(stat.Uid) != os.Getuid() {
			fmt.Printf("⚠️  Another user (id %d) owns %s, and can change what runs in your shell\n", stat.Uid, tui.Escape(p))
		}
	}
}

// handleShellApproval settles the consent for the env sh: commands that
// will run automatically, without being typed. The commands are taken from the
// MERGED hierarchy (inherited ones included), because that is exactly what
// the export gate hashes and checks.
func handleShellApproval(path string, authMgr *auth.Auth, autoApprove bool, log *logger.Logger) error {
	shellEnv, err := mergedShellEnv(path, authMgr)
	if err != nil {
		return err // names the file
	}

	if len(shellEnv) == 0 {
		log.Debug().Msg("No shell commands found in config hierarchy")
		return nil
	}

	// Recorded where the export gate looks for it, which is not
	// necessarily path: allowing a directory without a config of its own
	// settles the commands of the config above it
	approvalDir := core.ShellApprovalDir(core.ActiveConfigChain(path, authMgr, config.New()))
	if !authMgr.RequiresShellApproval(approvalDir, shellEnv) {
		return nil
	}

	if autoApprove {
		if err := authMgr.ApproveShellCommands(approvalDir, shellEnv); err != nil {
			return fmt.Errorf("failed to auto-approve shell commands: %w", err)
		}
		fmt.Println("✓ Shell commands auto-approved")
		return nil
	}

	// Interactive consent, right now
	displayShellCommandsForApproval(shellEnv)
	approved, err := promptShellApproval()
	if err != nil || !approved {
		// Not fatal: aliases and functions are usable, and the export
		// gate will ask again on the next cd
		fmt.Println("⚠️  Shell commands not approved - you will be asked again on the next cd")
		fmt.Println("   (or rerun with: dirvana allow --auto-approve-shell)")
		return nil
	}
	if err := authMgr.ApproveShellCommands(approvalDir, shellEnv); err != nil {
		return fmt.Errorf("failed to approve shell commands: %w", err)
	}
	fmt.Println("✓ Shell commands approved")
	return nil
}

// mergedShellEnv returns the env sh: commands effective in path, i.e. the
// merged hierarchy as the export gate sees it
func mergedShellEnv(path string, authMgr *auth.Auth) (map[string]string, error) {
	merged, _, err := config.New().LoadHierarchyWithAuth(path, authMgr)
	if err != nil {
		return nil, err
	}
	if merged == nil {
		return nil, nil
	}
	_, shellEnv := merged.GetEnvVars()
	return shellEnv, nil
}

// RevokeParams contains parameters for the Revoke command
type RevokeParams struct {
	AuthPath     string
	PathToRevoke string
	CachePath    string
	LogLevel     string
}

// Revoke removes authorization and optionally unloads the environment
func Revoke(params RevokeParams) error {
	currentDir, _ := os.Getwd()

	authMgr, err := auth.New(params.AuthPath)
	if err != nil {
		return fmt.Errorf("failed to initialize auth: %w", err)
	}

	wasAllowed, err := authMgr.IsAllowed(params.PathToRevoke)
	if err != nil {
		return fmt.Errorf("failed to check authorization: %w", err)
	}

	if err := authMgr.Revoke(params.PathToRevoke); err != nil {
		return fmt.Errorf("failed to revoke: %w", err)
	}

	// Invalidate cache for the revoked directory and all its subdirectories
	// This ensures configs are no longer accessible without re-authorization
	if params.CachePath != "" {
		cacheStorage, err := cache.New(params.CachePath)
		if err == nil {
			if err := cacheStorage.DeleteWithSubdirs(params.PathToRevoke); err != nil {
				// Log but don't fail - cache invalidation is not critical
				fmt.Fprintf(os.Stderr, "Warning: failed to invalidate cache: %v\n", err)
			}
		}
	}

	if wasAllowed {
		fmt.Printf("Revoked: %s\n", tui.Escape(params.PathToRevoke))
	} else {
		fmt.Printf("Nothing to revoke: %s was not authorized\n", tui.Escape(params.PathToRevoke))
	}
	// What applies there may come from above, and still does
	for _, path := range config.FindConfigFiles(filepath.Dir(params.PathToRevoke)) {
		if allowed, err := authMgr.IsAllowed(filepath.Dir(path)); err == nil && allowed {
			fmt.Printf("  %s is still authorized. To revoke it: dirvana revoke %s\n", tui.Escape(path), pathArgument(filepath.Dir(path)))
		}
	}

	// Show cleanup tip if we're in the revoked directory
	if wasAllowed && currentDir == params.PathToRevoke {
		fmt.Println("\n💡 Tip: Run 'cd ..' then 'cd -' to unload the Dirvana environment")
		fmt.Println("   Or run: 'eval \"$(dirvana export)\"' to reload the environment if you have parent configs")
	}

	return nil
}

// Display dynamic shell commands for approval. The message goes through
// notifyUser so it reaches the terminal even inside $(dirvana export).
func displayShellCommandsForApproval(shellEnv map[string]string) {
	if len(shellEnv) == 0 {
		return
	}

	var b strings.Builder
	b.WriteString("\n⚠️  This configuration contains dynamic shell commands:\n\n")
	for _, key := range slices.Sorted(maps.Keys(shellEnv)) {
		// Escaped: what is approved must be what is seen
		lines := strings.Split(strings.TrimRight(shellEnv[key], "\n"), "\n")
		for i := range lines {
			lines[i] = tui.Escape(lines[i])
		}
		lines = countEmpty(lines)
		fmt.Fprintf(&b, "   • %s: %s\n", tui.Escape(key), strings.Join(lines, "\n       "))
	}
	b.WriteString("\nThese commands will execute to set environment variables.\n")
	notifyUser(b.String())
}

// maxEmpty is how many empty lines in a row are shown
const maxEmpty = 3

// countEmpty replaces long runs of empty lines, which would push the start of
// a command out of the screen, by their number
func countEmpty(lines []string) []string {
	var shown []string
	for i := 0; i < len(lines); {
		end := i
		for end < len(lines) && strings.TrimSpace(lines[end]) == "" {
			end++
		}
		switch {
		case end-i > maxEmpty:
			shown = append(shown, fmt.Sprintf("[%d empty lines]", end-i))
			i = end
		default:
			end = max(end, i+1)
			shown = append(shown, lines[i:end]...)
			i = end
		}
	}
	return shown
}

// promptShellApproval asks the user to approve the dynamic shell commands.
// The prompt goes to the terminal so it stays visible inside
// $(dirvana export), and falls back to stderr/stdin when there is none.
func promptShellApproval() (bool, error) {
	tty, err := openTTY(os.O_RDWR)
	if err != nil {
		return readApproval(os.Stderr, os.Stdin)
	}
	defer func() { _ = tty.Close() }()

	return readApproval(tty, tty)
}

// readApproval writes the prompt to out and reads the answer from in.
// Anything but an explicit yes is a refusal.
func readApproval(out io.Writer, in io.Reader) (bool, error) {
	_, _ = fmt.Fprintf(out, "Approve execution? [y/N]: ")

	response, err := bufio.NewReader(in).ReadString('\n')
	if err != nil {
		return false, err
	}

	response = strings.TrimSpace(strings.ToLower(response))
	return response == "y" || response == "yes", nil
}

// List displays all authorized directories
func List(authPath string) error {
	authMgr, err := auth.New(authPath)
	if err != nil {
		return fmt.Errorf("failed to initialize auth: %w", err)
	}

	paths := authMgr.List()
	if len(paths) == 0 {
		fmt.Println("No authorized projects")
		return nil
	}

	fmt.Println("Authorized projects:")
	for _, path := range paths {
		fmt.Printf("  %s\n", tui.Escape(path))
	}

	return nil
}
