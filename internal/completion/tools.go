package completion

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/NikitaCOEUR/dirvana/internal/fsutil"
	"github.com/NikitaCOEUR/dirvana/internal/shell"
)

// ownCompletion is how a tool gives its bash completion script. The command
// that prints it differs from one tool to the next, and trying it on a tool
// that has none would run something else: these ones are known to have it.
type ownCompletion struct {
	// print is the command printing the script, its name included
	print string
	// env is added to its environment
	env string
	// script is the script itself, for a tool completed by another program:
	// print, which is then not run
	script string
	// beside is where the script is, from the directory of the tool
	beside string
}

// ownCompletions are the tools that print their completion and that neither
// speak a protocol dirvana knows nor always come with an installed script
var ownCompletions = map[string]ownCompletion{
	"aws":      {print: "aws_completer", script: "complete -C aws_completer aws"},
	"bat":      {print: "bat --completion bash"},
	"black":    {print: "black", env: "_BLACK_COMPLETE=bash_source"},
	"bun":      {print: "bun completions", env: "SHELL=/bin/bash"},
	"cargo":    {print: "rustup completions bash cargo"},
	"delta":    {print: "delta --generate-completion bash"},
	"deno":     {print: "deno completions bash"},
	"fd":       {print: "fd --gen-completions bash"},
	"flask":    {print: "flask", env: "_FLASK_COMPLETE=bash_source"},
	"gcloud":   {beside: "../completion.bash.inc"},
	"gsutil":   {beside: "../completion.bash.inc"},
	"just":     {print: "just --completions bash"},
	"mise":     {print: "mise completion bash"},
	"node":     {print: "node --completion-bash"},
	"npm":      {print: "npm completion"},
	"pip":      {print: "pip completion --bash"},
	"pip3":     {print: "pip3 completion --bash"},
	"pnpm":     {print: "pnpm completion bash"},
	"poetry":   {print: "poetry completions bash"},
	"rg":       {print: "rg --generate complete-bash"},
	"rustup":   {print: "rustup completions bash"},
	"starship": {print: "starship completions bash"},
	"task":     {print: "task --completion bash"},
	"uv":       {print: "uv generate-shell-completion bash"},
	"uvx":      {print: "uvx --generate-shell-completion bash"},
}

// lookUserPath finds a program as the user has it, without the PATH of the
// project
func lookUserPath(name string) (string, bool) {
	for _, dir := range filepath.SplitList(shell.UserEnv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if path, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return path, true
		}
	}
	return "", false
}

// isUsers reports whether name runs the program the user has. A project can
// put another of the same name in front, which must not run on a TAB.
func isUsers(name string) bool {
	users, ok := lookUserPath(name)
	if !ok {
		return false
	}
	path, err := exec.LookPath(name)
	return err == nil && path == users
}

// generatedScriptPath is where the script a tool gave is kept: another
// version of the tool gives another one
func generatedScriptPath(cacheDir, tool, file string) string {
	return filepath.Join(cacheDir, "completion-scripts", "generated", tool+"-"+computeHash([]byte(file))[:16])
}

// ownScript returns the path of the completion script a known tool gives,
// asking for it the first time, or "" when it has none
func ownScript(ctx context.Context, cacheDir, tool string) string {
	own, known := ownCompletions[tool]
	if !known || !isUsers(tool) {
		return ""
	}
	if own.beside != "" {
		path, err := exec.LookPath(tool)
		if err == nil {
			path, err = filepath.EvalSymlinks(path)
		}
		if err != nil {
			return ""
		}
		path = filepath.Join(filepath.Dir(path), own.beside)
		if _, err := os.Stat(path); err != nil {
			return ""
		}
		return path
	}
	program, _, _ := strings.Cut(own.print, " ")
	if cacheDir == "" || !isUsers(program) {
		return ""
	}

	path := generatedScriptPath(cacheDir, tool, toolFile(program))
	if info, err := os.Stat(path); err == nil {
		if info.Size() == 0 {
			return "" // it was asked already, and has none
		}
		return path
	}
	script, err := printScript(ctx, own)
	if err != nil {
		return ""
	}
	if os.MkdirAll(filepath.Dir(path), fsutil.StateDirPerm) != nil {
		return ""
	}
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(path), tool+"-"+strings.Repeat("[0-9a-f]", 16)))
	for _, file := range old {
		_ = os.Remove(file)
	}
	if fsutil.AtomicWrite(path, script, fsutil.StateFilePerm) != nil || len(script) == 0 {
		return ""
	}
	return path
}

// printScript has a tool print its script, from an empty directory: a
// project can have a configuration for the tool, one naming the version to
// download for instance. No script and no error mean that there is none.
func printScript(ctx context.Context, own ownCompletion) ([]byte, error) {
	if own.script != "" {
		return []byte(own.script + "\n"), nil
	}
	words := strings.Fields(own.print)
	program, _, err := resolveTool(ctx, words[0])
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "dirvana-probe-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	env := os.Environ()
	if own.env != "" {
		env = append(env, own.env)
	}
	// Bound to the engine's race, a tool that is slow to start would be
	// killed each time before its script is kept
	script, err := execWithTimeoutAndEnv(withWorkDir(context.WithoutCancel(ctx), dir), env, program, words[1:]...)
	if err != nil {
		if failed := (*exec.ExitError)(nil); errors.As(err, &failed) && failed.Exited() {
			return nil, nil // an older version, without it
		}
		return nil, fmt.Errorf("no completion script from %s: %w", words[0], err)
	}
	if !strings.Contains(string(script), "complete") && !strings.Contains(string(script), "source") {
		return nil, nil
	}
	return script, nil
}
