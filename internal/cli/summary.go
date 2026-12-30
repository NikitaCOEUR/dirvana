package cli

import (
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/NikitaCOEUR/dirvana/internal/auth"
	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/NikitaCOEUR/dirvana/internal/logger"
	"github.com/NikitaCOEUR/dirvana/internal/tui"
)

// noConfig is recorded as the content seen in a directory without a config
const noConfig = "none"

// maxChangesTold keeps a rewritten config from filling the terminal
const maxChangesTold = 10

// shellBuiltins are commands no search of $PATH finds everywhere, and that a
// config could take the place of
var shellBuiltins = []string{
	"alias", "bg", "cd", "command", "echo", "eval", "exec", "exit", "export", "fg", "history", "jobs", "kill",
	"popd", "printf", "pushd", "pwd", "read", "set", "source", "test", "trap", "type", "ulimit", "umask", "unset",
}

// replacesCommand reports whether name is a command without dirvana
func replacesCommand(name string) bool {
	if slices.Contains(shellBuiltins, name) {
		return true
	}
	_, err := exec.LookPath(name)
	return err == nil
}

// describe shows what the config of a directory defines, so that it is known
// when allowed, and records it as seen
func describe(dir string, authMgr *auth.Auth, log *logger.Logger) {
	path := config.FindConfigInDir(dir)
	if path == "" {
		recordSeen(dir, noConfig, nil, authMgr, log)
		return
	}
	loader := config.New()
	cfg, err := loader.Load(path)
	if err != nil {
		first, _, _ := strings.Cut(err.Error(), "\n")
		fmt.Printf("⚠️  Nothing will be loaded: %s\n", tui.Escape(first))
		// All it defines once mended is still to be told
		recordSeen(dir, noConfig, nil, authMgr, log)
		return
	}

	list := func(label string, names []string) {
		if len(names) > 0 {
			fmt.Printf("  %-10s %s\n", label, tui.Escape(strings.Join(names, ", ")))
		}
	}
	list("aliases", slices.Sorted(maps.Keys(cfg.Aliases)))
	list("functions", slices.Sorted(maps.Keys(cfg.Functions)))
	list("variables", slices.Sorted(maps.Keys(cfg.Env)))

	// The names whose meaning changes for someone who does not know the project
	for _, name := range slices.Sorted(maps.Keys(cfg.Aliases)) {
		if replacesCommand(name) {
			command := cfg.Aliases[name].Command
			if otherwise := cfg.Aliases[name].Else; otherwise != "" {
				command += ", or else " + otherwise
			}
			fmt.Printf("  ⚠️  %s will run: %s\n", tui.Escape(name), tui.Escape(command))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Functions)) {
		if replacesCommand(name) {
			fmt.Printf("  ⚠️  %s will run the function of the config\n", tui.Escape(name))
		}
	}

	hash, err := loader.Hash(path)
	if err != nil {
		return
	}
	if definitions, err := config.Definitions(path); err == nil {
		recordSeen(dir, hash, definitions, authMgr, log)
	}
}

func recordSeen(dir, file string, definitions map[string]string, authMgr *auth.Auth, log *logger.Logger) {
	if err := authMgr.RecordSeen(dir, file, definitions); err != nil {
		log.Debug().Err(err).Str("dir", dir).Msg("Failed to record what the config defines")
	}
}

// tellChanges tells what changed in the configs of these directories since
// the user allowed them or was last told: allowing a directory is allowing
// whatever its config becomes, by a git pull for instance. It does not stop
// anything.
func tellChanges(configDirs []string, authMgr *auth.Auth, loader *config.Loader, log *logger.Logger) {
	for _, dir := range configDirs {
		entry, path := authMgr.GetAuth(dir), config.FindConfigInDir(dir)
		if entry == nil || path == "" {
			continue
		}
		hash, err := loader.Hash(path)
		if err != nil || hash == entry.SeenFile {
			continue
		}
		definitions, err := config.Definitions(path)
		if err != nil {
			continue // loading it says why
		}
		if changes := config.Changes(entry.Seen, definitions); entry.SeenFile != "" && len(changes) > 0 {
			if !notifyUser(changeNotice(path, changes)) {
				continue // nobody saw it: said again next time
			}
		}
		recordSeen(dir, hash, definitions, authMgr, log)
	}
}

func changeNotice(path string, changes []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "dirvana: %s changed since you last saw it:\n", tui.Escape(path))
	shown := changes
	if len(shown) > maxChangesTold {
		// Those that take the place of a command are never left out
		slices.SortStableFunc(shown, func(a, b string) int {
			return note(b) - note(a)
		})
		shown = shown[:maxChangesTold]
	}
	for _, change := range shown {
		fmt.Fprintf(&b, "  %s", tui.Escape(change))
		if note(change) > 0 {
			b.WriteString("  ⚠️  takes the place of a command")
		}
		b.WriteString("\n")
	}
	if more := len(changes) - len(shown); more > 0 {
		fmt.Fprintf(&b, "  and %d more\n", more)
	}
	b.WriteString("  Not expected? Run: dirvana revoke " + tui.Escape(filepath.Dir(path)) + "\n")
	return b.String()
}

// note is 1 for a change that gives a command another meaning, 0 otherwise
func note(change string) int {
	kind, name, _ := strings.Cut(change[2:], "/")
	if change[0] != '-' && (kind == "aliases" || kind == "functions") && replacesCommand(name) {
		return 1
	}
	return 0
}
