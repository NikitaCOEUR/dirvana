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
	"github.com/NikitaCOEUR/dirvana/internal/core"
	"github.com/NikitaCOEUR/dirvana/internal/logger"
	"github.com/NikitaCOEUR/dirvana/internal/shell"
	"github.com/NikitaCOEUR/dirvana/internal/tui"
)

// noConfig is recorded as the content seen in a directory without a config
const noConfig = "none"

// maxChangesTold keeps a rewritten config from filling the terminal
const maxChangesTold = 10

// replacesCommand reports whether name is a command without dirvana
func replacesCommand(name string) bool {
	if shell.IsBuiltin(name) {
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
		fmt.Println("⚠️  There is no config in this directory")
		for _, above := range config.FindConfigFiles(dir) {
			if allowed, err := authMgr.IsAllowed(filepath.Dir(above)); err == nil && !allowed {
				fmt.Printf("   For %s, run: dirvana allow %s\n", tui.Escape(above), pathArgument(filepath.Dir(above)))
			}
		}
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

	describeVariables(dir, cfg)
	describeLeftOut(cfg)

	hash, err := loader.Hash(path)
	if err != nil {
		return
	}
	if definitions, err := config.Definitions(path); err == nil {
		recordSeen(dir, hash, definitions, authMgr, log)
	}
}

// describeVariables shows those through which the project can run code when
// something else is asked for
func describeVariables(dir string, cfg *config.Config) {
	static, _ := cfg.GetEnvVars()
	lists := cfg.Lists()
	for _, name := range slices.Sorted(maps.Keys(cfg.Env)) {
		value, ok := static[name]
		if slices.Contains(shell.ReadsCode, name) && ok && namesInside(dir, value) {
			fmt.Printf("  ⚠️  %s has tools read a file of the project, which can run code: %s\n", tui.Escape(name), tui.Escape(value))
		}
		if !slices.Contains(shell.RunsCode, name) {
			continue
		}
		if ok {
			fmt.Printf("  ⚠️  %s can run code: %s\n", tui.Escape(name), tui.Escape(value))
		} else if len(lists[name]) > 0 {
			fmt.Printf("  ⚠️  %s gets in front: %s\n", tui.Escape(name), tui.Escape(strings.Join(lists[name], ", ")))
		}
	}
}

// namesInside reports whether one of the paths of a variable is in a
// directory, relative ones included: they are read from there
func namesInside(dir, value string) bool {
	return slices.ContainsFunc(filepath.SplitList(value), func(path string) bool {
		if path == "" {
			return false
		}
		if !filepath.IsAbs(path) {
			return true
		}
		inside := func(dir, path string) bool {
			rel, err := filepath.Rel(dir, path)
			return err == nil && filepath.IsLocal(rel)
		}
		if inside(dir, path) {
			return true
		}
		// The way there can go through a link
		realDir, dirErr := filepath.EvalSymlinks(dir)
		realPath, pathErr := filepath.EvalSymlinks(path)
		return dirErr == nil && pathErr == nil && inside(realDir, realPath)
	})
}

// describeLeftOut shows what the config defines and the shell does not take
func describeLeftOut(cfg *config.Config) {
	static, _ := cfg.GetEnvVars()
	target := detectTargetShell()
	for _, name := range slices.Sorted(maps.Keys(cfg.Env)) {
		value, isStatic := static[name]
		if shell.RefusesVariable(target, name) {
			fmt.Printf("  ⚠️  %s is left out: %s keeps this variable for itself\n", tui.Escape(name), target)
		} else if shell.NeedsNumber(target, name) && (!isStatic || shell.RefusesValue(target, name, value)) {
			fmt.Printf("  ⚠️  %s is left out: %s only takes a plain number there\n", tui.Escape(name), target)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(core.NewContext(cfg.Aliases, cfg.Functions).CommandMap())) {
		if shell.Refuses(target, name) {
			fmt.Printf("  ⚠️  %s is left out: %s keeps this name for itself\n", tui.Escape(name), target)
		}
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
		if changes := config.Changes(entry.Definitions(), definitions); entry.SeenFile != "" && len(changes) > 0 {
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
		// What can run without being asked for by its name comes first
		plain := func(change string) bool { return note(change) == "" }
		noted := slices.DeleteFunc(slices.Clone(changes), plain)
		shown = append(noted, slices.DeleteFunc(slices.Clone(changes), func(c string) bool { return !plain(c) })...)
		shown = shown[:maxChangesTold]
	}
	for _, change := range shown {
		fmt.Fprintf(&b, "  %s", tui.Escape(change))
		if why := note(change); why != "" {
			b.WriteString("  ⚠️  " + why)
		}
		b.WriteString("\n")
	}
	if more := len(changes) - len(shown); more > 0 {
		fmt.Fprintf(&b, "  and %d more\n", more)
	}
	b.WriteString("  Not expected? Run: dirvana revoke " + pathArgument(filepath.Dir(path)) + "\n")
	return b.String()
}

// note says why a change matters more than others, if it does
func note(change string) string {
	kind, name, _ := strings.Cut(change[2:], "/")
	switch {
	case change[0] == '-':
	case (kind == "aliases" || kind == "functions") && replacesCommand(name):
		return "takes the place of a command"
	case kind == "env" && (slices.Contains(shell.RunsCode, name) || slices.Contains(shell.ReadsCode, name)):
		return "can run code"
	}
	return ""
}
