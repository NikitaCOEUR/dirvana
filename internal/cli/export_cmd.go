package cli

import (
	"fmt"
	"os"
	"slices"

	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/NikitaCOEUR/dirvana/internal/core"
	"github.com/NikitaCOEUR/dirvana/internal/logger"
	"github.com/NikitaCOEUR/dirvana/internal/shell"
	"github.com/NikitaCOEUR/dirvana/internal/timing"
	"github.com/NikitaCOEUR/dirvana/internal/tui"
)

// ExportParams contains parameters for the Export command
type ExportParams struct {
	LogLevel string
	// PrevDir is the directory the shell left. Installed hooks pass it, but
	// it is only logged: what to undo comes from the session state, which
	// knows what was actually defined.
	PrevDir   string
	CachePath string
	AuthPath  string
}

// detectTargetShell determines the target shell for code generation.
// Returns "" when no shell could actually be detected; the generators then
// write bash, the syntax the cleanup code uses in that case too.
func detectTargetShell() string {
	return shell.DetectRaw("auto")
}

// checkUnauthorizedConfig tells the user when the current directory has a
// config that is not authorized. The message goes straight to /dev/tty:
// the hook captures stdout and discards stderr, so a regular log line
// would never be seen.
func checkUnauthorizedConfig(currentDir string, currentActiveChain []string, log *logger.Logger) {
	if !config.HasLocalConfig(currentDir) {
		return
	}

	if !slices.Contains(currentActiveChain, currentDir) {
		// Current directory has local config but is not authorized
		notifyUser("dirvana: config found in " + tui.Escape(currentDir) + " but not authorized. Run: dirvana allow\n")
		log.Debug().
			Str("dir", currentDir).
			Msg("Local dirvana config found but directory not authorized")
	}
}

// stateFromConfig rebuilds what a session that carries no state was given in
// prevDir, from the config that applies there. Such a session predates the
// state, or lost it (env -u, a tool resetting the environment): without
// this, leaving the project would undo nothing, and coming back would take
// the project's values for the user's own. No variable gets an original
// value, since what the shell had before cannot be known any more.
func stateFromConfig(prevDir string, comps *components) shell.State {
	if len(core.ActiveConfigChain(prevDir, comps.auth, comps.config)) == 0 {
		return shell.State{}
	}
	cfg, _, err := comps.config.LoadHierarchyWithAuth(prevDir, comps.auth)
	if err != nil {
		return shell.State{}
	}
	staticEnv, shellEnv := cfg.GetEnvVars()
	return shell.NextState(shell.State{}, mapKeys(cfg.GetAliases()), mapKeys(cfg.Functions), nil).
		WithUnknownOrigins(mergeTwoKeyLists(staticEnv, shellEnv))
}

// cacheMergedConfig caches the merged configuration of the current directory
// for the exec and completion hot paths
func cacheMergedConfig(currentDir string, hierarchyHash string, mergedConfig *config.Config, dctx *core.Context, comps *components, log *logger.Logger) {
	if err := core.StoreMerged(comps.cache, currentDir, hierarchyHash, dctx, mergedConfig.LocalOnly); err != nil {
		log.Debug().Err(err).Str("dir", currentDir).Msg("Failed to cache merged config")
	}
}

// Export generates and outputs shell code for the current directory
func Export(params ExportParams) error {
	// Check if Dirvana is disabled via environment variable
	if os.Getenv("DIRVANA_ENABLED") == "false" {
		// No output and no error: the shell hook succeeds silently
		return nil
	}

	timer := timing.NewTimer()
	log := logger.New(params.LogLevel, os.Stderr)

	// Get current directory
	currentDir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get current directory: %w", err)
	}

	log.Debug().Str("dir", currentDir).Str("prev", params.PrevDir).Msg("Exporting shell code")

	// Initialize components
	comps, err := initializeComponents(params.CachePath, params.AuthPath)
	if err != nil {
		return err
	}
	if err := comps.cache.Discarded(); err != nil {
		log.Debug().Err(err).Msg("Starting over with an empty cache")
	}
	timer.Mark("init")

	// Detect current shell early (for cleanup and shell-specific code generation)
	targetShell := detectTargetShell()

	// What the previous export gave this shell session: the hook runs us
	// as a child of that shell, which exported it
	prevState, err := shell.ParseState(os.Getenv(shell.StateVar))
	if err != nil {
		log.Debug().Err(err).Msg("Ignoring the session state")
	}
	if !prevState.Recorded() && params.PrevDir != "" {
		prevState = stateFromConfig(params.PrevDir, comps)
	}

	// Before any config is loaded: templates read the environment
	selfReset := shell.GenerateSelfReferenceReset(prevState, prevState.ResetSelfReferences(), targetShell)

	activeChain := core.ActiveConfigChain(currentDir, comps.auth, comps.config)
	timer.Mark("calc_chain")

	// Check if current directory has a local config but is not in the
	// active chain. Must run before the empty-chain early return: the most
	// common case (nothing authorized yet) is exactly an empty chain.
	checkUnauthorizedConfig(currentDir, activeChain, log)

	var mergedConfig *config.Config
	if len(activeChain) > 0 {
		mergedConfig, _, err = comps.config.LoadHierarchyWithAuth(currentDir, comps.auth)
		if err != nil {
			// The hook discards stderr: a log line alone would leave the
			// user with aliases gone and no idea why
			notifyUser("dirvana: " + err.Error() + "\n")
			log.Debug().Err(err).Msg("Failed to load config hierarchy")
		}
	}
	if mergedConfig == nil {
		// Nothing applies here: undo whatever the session still has
		fmt.Print(selfReset + shell.GenerateCleanupCode(prevState, shell.State{}, targetShell))
		return nil
	}
	timer.Mark("load_configs")

	// Cache the merged configuration for fast completion/exec access
	dctx := core.NewContext(mergedConfig.GetAliases(), mergedConfig.Functions)

	// Hashed over the same directories exec and completion check it against
	hierarchyHash, err := core.HierarchyHash(core.AuthorizedConfigDirs(currentDir, comps.auth, comps.config), comps.config)
	if err != nil {
		log.Debug().Err(err).Msg("Failed to compute hierarchy hash")
	}

	// Cache the merged result for the current directory
	cacheMergedConfig(currentDir, hierarchyHash, mergedConfig, dctx, comps, log)
	timer.Mark("cache_merged")

	// Get environment variables and aliases
	staticEnv, shellEnv := mergedConfig.GetEnvVars()

	// Shell command approval logic
	approvalDir := core.ShellApprovalDir(activeChain)
	if comps.auth.RequiresShellApproval(approvalDir, shellEnv) {
		// Show shell commands for approval
		displayShellCommandsForApproval(shellEnv)
		approved, err := promptShellApproval()
		if err != nil || !approved {
			// Only the commands are withheld. Failing the export instead
			// would leave the hook with nothing to eval: what the session
			// had would stay defined, and since the hook does not record
			// the move, bash would ask again at every prompt
			notifyUser("⚠️  Shell commands not approved - skipped; you will be asked again on the next cd\n")
			shellEnv = nil
		} else {
			if err := comps.auth.ApproveShellCommands(approvalDir, shellEnv); err != nil {
				return err
			}
			notifyUser("\n✓ Shell commands approved and cached\n\n")
		}
	}

	// Configure shell generator
	if targetShell != "" {
		comps.shell.WithShell(targetShell)
	}
	comps.shell.WithBinary(shell.BinaryPath())
	comps.shell.WithSelfReferencing(mergedConfig.SelfReferencingEnv())

	// The cleanup comes first and records the new state before anything is
	// defined: interrupted halfway, the session still knows everything it
	// may have been given
	nextState := shell.NextState(prevState, mapKeys(dctx.Aliases), mapKeys(dctx.Functions), mergeTwoKeyLists(staticEnv, shellEnv))
	shellCode := selfReset + shell.GenerateCleanupCode(prevState, nextState, targetShell) +
		comps.shell.Generate(dctx.Aliases, dctx.Functions, staticEnv, shellEnv, dctx.CompletionMap())
	timer.Mark("generate_shell")

	// Log timing information in debug mode
	totalDur := timer.Elapsed()
	log.Debug().
		Int("active_configs", len(activeChain)).
		Int("aliases", len(dctx.Aliases)).
		Int("functions", len(dctx.Functions)).
		Int("static_env", len(staticEnv)).
		Int("shell_env", len(shellEnv)).
		Dur("total_ms", totalDur).
		Str("timing", timer.Summary()).
		Msg("Generated shell code")

	fmt.Print(shellCode)
	return nil
}
