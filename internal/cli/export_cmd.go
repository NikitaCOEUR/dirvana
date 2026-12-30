package cli

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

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
	// PrevDir is the directory the shell left, which installed hooks pass.
	// None means a shell that has nothing yet - its environment may still
	// carry the records of the one it was started from - or a manual reload.
	// What to undo comes from the session state, which knows what was
	// actually defined.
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
func checkUnauthorizedConfig(currentDir string, authorizedDirs []string, log *logger.Logger) {
	if !config.HasLocalConfig(currentDir) {
		return
	}

	if !slices.Contains(authorizedDirs, currentDir) {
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
	return shell.NextState(shell.State{}, mapKeys(cfg.Aliases), mapKeys(cfg.Functions), nil).
		WithUnknownOrigins(mergeTwoKeyLists(staticEnv, shellEnv)).
		WithLists(cfg.Lists())
}

// cacheMergedConfig caches the merged configuration of the current directory
// for the exec and completion hot paths
func cacheMergedConfig(currentDir string, hierarchyHash string, mergedConfig *config.Config, dctx *core.Context, comps *components, log *logger.Logger) {
	if err := core.StoreMerged(comps.cache, currentDir, hierarchyHash, dctx, mergedConfig.LocalOnly); err != nil {
		log.Debug().Err(err).Str("dir", currentDir).Msg("Failed to cache merged config")
	}
}

// approveShellEnv asks for the consent the env commands need, unless they
// have it. False means that they must not run, and only that: failing the
// export instead would leave the hook with nothing to eval. What the session
// had would stay defined, and since the hook does not record the move, bash
// would ask again at every prompt.
func approveShellEnv(approvalDir string, shellEnv map[string]string, comps *components) bool {
	if !comps.auth.RequiresShellApproval(approvalDir, shellEnv) {
		return true
	}
	displayShellCommandsForApproval(shellEnv)
	if approved, err := promptShellApproval(); err != nil || !approved {
		notifyUser("⚠️  Shell commands not approved - skipped; you will be asked again on the next cd\n")
		return false
	}
	if err := comps.auth.ApproveShellCommands(approvalDir, shellEnv); err != nil {
		// Approved all the same, this once
		notifyUser("⚠️  Approval not saved, you will be asked again on the next cd: " + tui.Escape(err.Error()) + "\n")
		return true
	}
	notifyUser("\n✓ Shell commands approved and cached\n\n")
	return true
}

// location is a directory and the configuration that applies there, told
// without reading what the config files mean
type location struct {
	dir           string
	configDirs    []string // authorized, from root to leaf
	hierarchyHash string
	loaded        shell.Loaded // what a session given it all has
}

func locate(dir string, comps *components, log *logger.Logger) location {
	at := location{dir: dir, configDirs: core.AuthorizedConfigDirs(dir, comps.auth, comps.config)}
	// Hashed over the same directories exec and completion check it against
	hash, err := core.HierarchyHash(at.configDirs, comps.config)
	if err != nil {
		log.Debug().Err(err).Msg("Failed to compute hierarchy hash")
		return at
	}
	at.hierarchyHash = hash
	at.loaded.Fingerprint = core.Fingerprint(at.configDirs, hash, shell.BinaryPath())
	return at
}

// moveWithin generates the code for a cd to a place the same configuration
// applies to, which the session has already. It reports false when
// everything must be loaded, or undone: where no config applies nothing is
// ever skipped, and a cd to the same place asks for a reload.
func moveWithin(prevDir string, to location, state shell.State, targetShell string, comps *components, log *logger.Logger) (string, bool) {
	session := shell.SessionLoaded()
	if len(to.configDirs) == 0 || !session.Has(to.loaded) || !state.Recorded() || prevDir == "" || prevDir == to.dir {
		return "", false
	}
	code, ok := recompute(to.dir, session, state, targetShell, comps)
	if !ok {
		return "", false
	}
	if err := core.ShareMerged(comps.cache, prevDir, to.dir, to.hierarchyHash); err != nil {
		log.Debug().Err(err).Msg("Failed to share the merged config")
	}
	return code, true
}

// recompute generates the code for a cd that changed no config file: it runs
// the env commands again, whose result may depend on the directory. It
// reports false when that is not enough: the templates now give something
// else, or the commands need a consent they do not have.
func recompute(currentDir string, session shell.Loaded, state shell.State, targetShell string, comps *components) (string, bool) {
	if session.Digest == "" {
		return "", true
	}

	// Loaded as for a full load, from the environment before dirvana, which
	// a full load must then find as the session has it
	_, undoLists := state.TakeBackLists(targetShell)
	next, reset, undo := state.ResetEnv()
	cfg, _, err := comps.config.LoadHierarchyWithAuth(currentDir, comps.auth)
	undo()
	undoLists()
	if err != nil || cfg == nil || cfg.Digest() != session.Digest {
		return "", false
	}

	_, shellEnv := cfg.GetEnvVars()
	if len(shellEnv) == 0 {
		return "", true
	}
	approvalDir := core.ShellApprovalDir(core.ActiveConfigChain(currentDir, comps.auth, comps.config))
	if comps.auth.RequiresShellApproval(approvalDir, shellEnv) {
		return "", false
	}

	maps.DeleteFunc(shellEnv, func(name, _ string) bool {
		return shell.RefusesVariable(targetShell, name) || shell.NeedsNumber(targetShell, name)
	})

	// Templates have their value already: only the commands start over
	again := slices.Sorted(maps.Keys(shellEnv))
	if len(reset) > 0 {
		next, reset, _ = state.ResetEnv(again...)
	}
	comps.shell.WithShell(targetShell).WithSelfReferencing(cfg.SelfReferencingEnv()).WithShPrefixes(cfg.ShPrefixes())
	return shell.GenerateEnvReset(next, reset, targetShell) +
		shell.GenerateCleanupCode(state, next, targetShell) + comps.shell.GenerateShellEnv(shellEnv), true
}

// leaveOutRefused removes, and tells, the variables the shell keeps for itself
// and those it would work out rather than take
func leaveOutRefused(targetShell string, static, sh map[string]string, lists map[string][]string) {
	leaveOut := func(names []string, refused func(name string) bool, drop func(name string)) {
		slices.Sort(names)
		for _, name := range names {
			switch {
			case shell.RefusesVariable(targetShell, name):
				notifyUser("dirvana: variable " + tui.Escape(name) + " left out: the shell keeps it for itself\n")
			case refused(name):
				notifyUser("dirvana: variable " + tui.Escape(name) + " left out: the shell only takes a plain number there\n")
			default:
				continue
			}
			drop(name)
		}
	}
	number := func(name string) bool { return shell.NeedsNumber(targetShell, name) }
	leaveOut(mapKeys(static), func(name string) bool { return shell.RefusesValue(targetShell, name, static[name]) },
		func(name string) { delete(static, name) })
	leaveOut(mapKeys(sh), number, func(name string) { delete(sh, name) })
	leaveOut(mapKeys(lists), number, func(name string) { delete(lists, name) })
}

// leaveOutLong removes, and tells, what would keep every program from starting
func leaveOutLong(env map[string]string, lists map[string][]string) {
	total := 0
	tooMuch := func(length int) bool {
		if length > shell.MaxValue || total+length > shell.MaxTotal {
			return true
		}
		total += length
		return false
	}
	tell := func(name string) {
		notifyUser("dirvana: variable " + tui.Escape(name) + " left out: no program starts with values that long\n")
	}
	for _, name := range slices.Sorted(maps.Keys(env)) {
		if tooMuch(len(env[name])) {
			tell(name)
			delete(env, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(lists)) {
		if tooMuch(len(strings.Join(lists[name], ":"))) {
			tell(name)
			delete(lists, name)
		}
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
	prevState = prevState.Usable(targetShell)

	place := locate(currentDir, comps, log)

	// Check if current directory has a local config but is not authorized.
	// Must run before the early returns below: the most common case (nothing
	// authorized yet) is exactly a directory where nothing applies.
	checkUnauthorizedConfig(currentDir, place.configDirs, log)

	if code, ok := moveWithin(params.PrevDir, place, prevState, targetShell, comps, log); ok {
		log.Debug().Dur("total_ms", timer.Elapsed()).Msg("Configuration already loaded")
		fmt.Print(code)
		return nil
	}

	// Before any config is loaded: templates read the environment
	prevState, reset, _ := prevState.ResetEnv()
	takenBack, _ := prevState.TakeBackLists(targetShell)
	takenBack += shell.GenerateEnvReset(prevState, reset, targetShell)

	activeChain := core.ActiveConfigChain(currentDir, comps.auth, comps.config)
	timer.Mark("calc_chain")

	var mergedConfig *config.Config
	if len(activeChain) > 0 {
		mergedConfig, _, err = comps.config.LoadHierarchyWithAuth(currentDir, comps.auth)
		if err != nil {
			// The hook discards stderr: a log line alone would leave the
			// user with aliases gone and no idea why
			notifyUser("dirvana: " + tui.EscapeLines(err.Error()) + "\n")
			log.Debug().Err(err).Msg("Failed to load config hierarchy")
		}
	}
	if mergedConfig == nil {
		// Nothing applies here: undo whatever the session still has
		fmt.Print(shell.GenerateUnloaded(targetShell) + takenBack + shell.GenerateCleanupCode(prevState, shell.State{}, targetShell))
		return nil
	}
	timer.Mark("load_configs")

	// Cache the merged configuration for fast completion/exec access
	dctx := core.NewContext(mergedConfig.Aliases, mergedConfig.Functions)

	// Cache the merged result for the current directory
	cacheMergedConfig(currentDir, place.hierarchyHash, mergedConfig, dctx, comps, log)
	timer.Mark("cache_merged")

	tellChanges(place.configDirs, comps.auth, comps.config, log)

	// Get environment variables and aliases
	staticEnv, shellEnv := mergedConfig.GetEnvVars()

	lists := mergedConfig.Lists()
	leaveOutLong(staticEnv, lists)

	if !approveShellEnv(core.ShellApprovalDir(activeChain), shellEnv, comps) {
		shellEnv = nil
		place.loaded = shell.Loaded{} // for the next cd to ask again
	}
	// Once approved: what is asked for is all that the config has
	leaveOutRefused(targetShell, staticEnv, shellEnv, lists)

	// Configure shell generator
	if targetShell != "" {
		comps.shell.WithShell(targetShell)
	}
	comps.shell.WithBinary(shell.BinaryPath())
	comps.shell.WithSelfReferencing(mergedConfig.SelfReferencingEnv()).WithShPrefixes(mergedConfig.ShPrefixes())

	// The cleanup comes first and records the new state before anything is
	// defined: interrupted halfway, the session still knows everything it
	// may have been given
	nextState := shell.NextState(prevState, mapKeys(dctx.Aliases), mapKeys(dctx.Functions), mergeTwoKeyLists(staticEnv, shellEnv)).WithLists(lists)
	if len(nextState.Value()) > shell.MaxValue {
		notifyUser("dirvana: nothing loaded: the configuration has too many names for the shell to remember\n")
		fmt.Print(shell.GenerateUnloaded(targetShell) + takenBack + shell.GenerateCleanupCode(prevState, shell.State{}, targetShell))
		return nil
	}
	shellCode := shell.GenerateUnloaded(targetShell) + takenBack + shell.GenerateCleanupCode(prevState, nextState, targetShell) +
		shell.GenerateLists(prevState, nextState.Lists, targetShell) +
		comps.shell.Generate(dctx.Aliases, dctx.Functions, staticEnv, shellEnv, dctx.CompletionMap())
	if loaded := place.loaded; loaded.Fingerprint != "" {
		if mergedConfig.Templated || len(shellEnv) > 0 {
			loaded.Digest = mergedConfig.Digest()
		}
		shellCode += shell.GenerateLoaded(loaded, targetShell)
	}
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
