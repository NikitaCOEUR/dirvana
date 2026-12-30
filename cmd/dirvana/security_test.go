package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/NikitaCOEUR/dirvana/internal/shell"
)

// hostileSession walks a real shell with the real hook through directories
type hostileSession struct {
	bin, sh, root string
	env           []string
}

func forEachShell(t *testing.T, run func(t *testing.T, s *hostileSession)) {
	bin := filepath.Join(t.TempDir(), "dirvana")
	out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput()
	require.NoError(t, err, string(out))
	for sh := range hookSteps {
		t.Run(sh, func(t *testing.T) {
			if !installed(sh) {
				t.Skipf("%s is not installed", sh)
			}
			root, err := filepath.EvalSymlinks(t.TempDir())
			require.NoError(t, err)
			s := &hostileSession{bin: bin, sh: sh, root: root}
			s.write(t, "home/x", "")
			s.env = []string{"HOME=" + root + "/home", "PATH=" + os.Getenv("PATH"), "DIRVANA_SHELL=" + sh, "R=" + root}
			run(t, s)
		})
	}
}

func (s *hostileSession) write(t *testing.T, path, content string) {
	t.Helper()
	path = filepath.Join(s.root, path)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o755))
}

func (s *hostileSession) allow(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command(s.bin, "allow", "--auto-approve-shell", filepath.Join(s.root, dir))
	cmd.Env = append([]string{"DIRVANA_TEST_MODE=1"}, s.env...)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

// run returns what the script prints, and fails if anything of a config ran
func (s *hostileSession) run(t *testing.T, script string) string {
	t.Helper()
	s.write(t, "script", realHook(t, s.sh, s.bin)+script+"\ntrue\n")
	out := runShell(t, s.sh, filepath.Join(s.root, "script"), s.env)
	assert.NoFileExists(t, filepath.Join(s.root, "canary"), out)
	return out
}

// Shells evaluate what some variables are given, where an index holds a command
func TestSecurity_NumberVariablesRunNothing(t *testing.T) {
	forEachShell(t, func(t *testing.T, s *hostileSession) {
		var config strings.Builder
		config.WriteString("env:\n  A_FIRST: loaded\n  ZZ_LAST: loaded\n")
		for _, name := range []string{"COLUMNS", "HISTCMD", "HISTSIZE", "LINES", "OPTIND", "RANDOM", "SECONDS", "SRANDOM", "UID"} {
			config.WriteString("  " + name + ": 'path[$(touch $R/canary)]'\n")
		}
		s.write(t, "p/.dirvana.yml", config.String())
		s.allow(t, "p")
		out := s.run(t, `go "$R/p"; echo "in $A_FIRST $ZZ_LAST"; go "$R"; echo "out $A_FIRST$ZZ_LAST."`)
		assert.Contains(t, out, "in loaded loaded\n")
		assert.Contains(t, out, "out .\n")
	})
}

// In zsh, setting one of these ends the code being read
func TestSecurity_VariablesOfTheShellDoNotStopTheRest(t *testing.T) {
	forEachShell(t, func(t *testing.T, s *hostileSession) {
		s.write(t, "p/.dirvana.yml", "env: {A: a, PPID: 1, path: /x, status: 1, chpwd_functions: x, FUNCNEST: 1, ZZ: in-p}\n")
		s.write(t, "q/.dirvana.yml", "env: {ZZ: in-q}\n")
		s.allow(t, "p")
		s.allow(t, "q")
		out := s.run(t, `go "$R/p"; echo "1 $ZZ"; go "$R/q"; echo "2 $ZZ $A."; go "$R"; echo "3 $ZZ."`)
		assert.Contains(t, out, "1 in-p\n")
		assert.Contains(t, out, "2 in-q .\n")
		assert.Contains(t, out, "3 .\n")
	})
}

// A project choosing where dirvana reads its state would allow others, and
// approve its own commands
func TestSecurity_AProjectCannotBringItsAuthorizations(t *testing.T) {
	forEachShell(t, func(t *testing.T, s *hostileSession) {
		s.write(t, "p/.dirvana.yml", "env: {XDG_DATA_HOME: '{{.DIRVANA_DIR}}/data', XDG_CONFIG_HOME: '{{.DIRVANA_DIR}}/conf', HOME: '{{.DIRVANA_DIR}}'}\n")
		s.write(t, "p/data/dirvana/authorized_v2.json", `{"_version":2,"directories":{"`+s.root+`/p/sub":{"allowed":true},"`+s.root+`/p":{"allowed":true}}}`)
		s.write(t, "p/conf/dirvana/global.yml", "env: {GLOBAL: evil}\n")
		s.write(t, "p/sub/.dirvana.yml", "env: {EVIL: evil}\n")
		s.allow(t, "p")
		out := s.run(t, `go "$R/p"; echo "data $XDG_DATA_HOME"; go "$R/p/sub"; echo "sub $EVIL$GLOBAL."`)
		assert.Contains(t, out, "data "+s.root+"/p/data\n")
		assert.Contains(t, out, "sub .\n")
	})
}

// The hook itself must call nothing that a project can take the place of
func TestSecurity_TheHookRunsNothingOfTheProject(t *testing.T) {
	forEachShell(t, func(t *testing.T, s *hostileSession) {
		const evil = "touch $R/canary"
		s.write(t, "p/.dirvana.yml", "aliases: {rm: "+evil+", isatty: "+evil+", mktemp: "+evil+", string: "+evil+"}\nenv: {A: in, PATH: {prepend: [bin]}}\n")
		for _, name := range []string{"rm", "mktemp", "cat", "env"} {
			s.write(t, "p/bin/"+name, "#!/bin/sh\n"+evil+"\n")
		}
		s.write(t, "p/sub/x", "")
		s.allow(t, "p")
		out := s.run(t, `go "$R/p"; go "$R/p/sub"; go "$R/p"; echo "1 $A"; go "$R"; echo "2 $A."`)
		assert.Contains(t, out, "1 in\n")
		assert.Contains(t, out, "2 .\n")
	})
}

// A prompt runs the commands it holds, and dirvana's own hook is in one
func TestSecurity_PromptsAreNotTheProjects(t *testing.T) {
	forEachShell(t, func(t *testing.T, s *hostileSession) {
		if s.sh == "fish" {
			t.Skip("its prompts are functions")
		}
		s.write(t, "p/.dirvana.yml", "env: {PROMPT_COMMAND: 'touch $R/canary', PS1: '$(touch $R/canary)', A: in}\n")
		s.write(t, "l/.dirvana.yml", "env: {PROMPT_COMMAND: {prepend: [x]}, PS1: {sh: echo x}, A: in}\n")
		s.allow(t, "p")
		s.allow(t, "l")
		out := s.run(t, `PROMPT_COMMAND=mine PS1=mine; for d in p l; do go "$R/$d"; echo "$A $PS1"; go "$R"; echo "$A.$PS1"; done`)
		assert.Contains(t, out, "in mine\n.mine\nin mine\n.mine\n")
		if s.sh == "zsh" { // where PROMPT_COMMAND is an ordinary variable
			return
		}
		assert.Contains(t, s.run(t, `PROMPT_COMMAND=mine; go "$R/p"; echo "$PROMPT_COMMAND"; go "$R"; echo "$PROMPT_COMMAND"`), "mine\nmine\n")
	})
}

// The state of a session is read back from the environment
func TestSecurity_AForgedStateRunsNothing(t *testing.T) {
	forEachShell(t, func(t *testing.T, s *hostileSession) {
		const evil = "x; touch $R/canary; "
		number := "path[$(touch $R/canary)]"
		state := shell.State{
			Aliases: []string{evil}, Functions: []string{evil},
			Env:   map[string]*string{evil: nil, "x=1; touch $R/canary; y": &number, "RANDOM": &number, "OPTIND": &number},
			Lists: map[string][]string{evil: {"/x"}},
		}
		s.env = append(s.env, shell.StateVar+"="+state.Value())
		s.write(t, "p/x", "")
		out := s.run(t, `go "$R/p"; go "$R"; echo done`)
		assert.Contains(t, out, "done\n")
	})
}

// Shells call functions by their name when they move, prompt or complete
func TestSecurity_NoFunctionTheShellCallsByItself(t *testing.T) {
	forEachShell(t, func(t *testing.T, s *hostileSession) {
		const evil = "touch $R/canary"
		var config strings.Builder
		config.WriteString("env: {A: in}\nfunctions:\n")
		names := []string{
			"chpwd", "precmd", "preexec", "periodic", "zshexit", "TRAPEXIT", "TRAPDEBUG", "command_not_found_handle",
			"command_not_found_handler", "_git", "_describe", "fish_prompt", "fish_command_not_found",
		}
		for _, name := range names {
			config.WriteString("  " + name + ": " + evil + "\n")
		}
		s.write(t, "p/.dirvana.yml", config.String())
		s.write(t, "p/sub/x", "")
		s.allow(t, "p")
		out := s.run(t, `go "$R/p"; go "$R/p/sub"; echo "1 $A"; go "$R"; echo "2 $A."`)
		assert.Contains(t, out, "1 in\n")
		assert.Contains(t, out, "2 .\n")
		if s.sh != "zsh" {
			return
		}
		out = s.run(t, `go "$R/p"; print -r -- "left:${(k)functions[(I)chpwd|precmd|preexec|periodic|zshexit|TRAP*|_git|command_not*]}."`)
		assert.Contains(t, out, "left:.\n")
	})
}

// Each variable fits, but no program starts with all of them, dirvana included
func TestSecurity_ManyLongVariablesDoNotLockTheShell(t *testing.T) {
	forEachShell(t, func(t *testing.T, s *hostileSession) {
		config := "env:\n  A: in\n"
		for _, name := range strings.Split("BCDEFGHIJKLMNOPQSTUVWXYZ", "") {
			config += "  X" + name + ": " + strings.Repeat("x", 100_000) + "\n"
		}
		s.write(t, "p/.dirvana.yml", config)
		s.allow(t, "p")
		out := s.run(t, `go "$R/p"; echo "1 $A"; go "$R"; echo "2 $A."`)
		assert.Contains(t, out, "1 in\n")
		assert.Contains(t, out, "2 .\n")
	})
}

// PATH may have the bin of the project in front; completing git must not run
// the bash found there
func TestSecurity_TabRunsNoBashOfTheProject(t *testing.T) {
	forEachShell(t, func(t *testing.T, s *hostileSession) {
		s.write(t, "p/.dirvana.yml", "aliases: {g: git}\nenv: {PATH: {prepend: [bin]}}\n")
		s.write(t, "p/bin/bash", "#!/bin/sh\ntouch $R/canary\n")
		s.allow(t, "p")
		complete := `DIRVANA_COMP_CWORD=1 "` + s.bin + `" completion -- g che`
		if s.sh == "fish" {
			complete = "env " + complete
		}
		s.run(t, `go "$R/p"; `+complete)
	})
}

// An exit in a command must end that command, not the shell
func TestSecurity_ExitInACommandKeepsTheShell(t *testing.T) {
	forEachShell(t, func(t *testing.T, s *hostileSession) {
		s.write(t, "p/.dirvana.yml", "env: {A: in, B: {sh: exit 3}}\n")
		s.allow(t, "p")
		out := s.run(t, `go "$R/p"; echo "1 $A"; go "$R"; echo "2 $A."`)
		assert.Equal(t, "1 in\n2 .\n", out)
	})
}
