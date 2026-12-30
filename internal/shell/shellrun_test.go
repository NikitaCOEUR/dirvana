package shell

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// dirvanaStub stands in for the dirvana binary the generated wrappers call,
// so a test sees which alias reached it and with which arguments.
var dirvanaStub = map[string]string{
	Bash: `dirvana() { echo "dirvana $*"; }`,
	Zsh:  `dirvana() { echo "dirvana $*"; }`,
	Fish: "function dirvana; echo dirvana $argv; end",
}

// runGenerated loads code into a real shell the way the hook does (eval for
// bash and zsh, source for fish), then runs check in that shell. setup runs
// first and stands for the user's own configuration. The shell runs under
// the strictest options a user may have, since the code runs in their shell.
// Returns what check printed on stdout and everything written on stderr.
func runGenerated(t *testing.T, sh, setup, code, check string) (stdout, stderr string) {
	t.Helper()
	bin, err := exec.LookPath(sh)
	if err != nil {
		t.Skipf("%s is not installed", sh)
	}

	dir := t.TempDir()
	codePath := filepath.Join(dir, "code")
	require.NoError(t, os.WriteFile(codePath, []byte(code), 0o600))

	var script string
	var args []string
	switch sh {
	case Bash:
		// Aliases only expand in a script when asked to, as they do in an
		// interactive shell
		args = []string{"--norc", "--noprofile"}
		script = "set -u\nshopt -s expand_aliases\n" + dirvanaStub[Bash] + "\n" + setup +
			"\neval \"$(cat '" + codePath + "')\"\n"
	case Zsh:
		// Completion registration needs compinit, as in any zsh where
		// completion works at all
		args = []string{"-f"}
		script = "autoload -Uz compinit && compinit -u -D\nsetopt no_unset\n" + dirvanaStub[Zsh] + "\n" + setup +
			"\neval \"$(cat '" + codePath + "')\"\n"
	case Fish:
		args = []string{"--no-config"}
		script = dirvanaStub[Fish] + "\n" + setup + "\nsource '" + codePath + "'\n"
	default:
		t.Fatalf("unsupported shell %q", sh)
	}
	scriptPath := filepath.Join(dir, "script")
	require.NoError(t, os.WriteFile(scriptPath, []byte(script+check+"\n"), 0o600))

	var out, errOut bytes.Buffer
	cmd := exec.Command(bin, append(args, scriptPath)...)
	// The shell keeps its own state (fish writes config.fish and
	// fish_variables) under these: never the real user's
	cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+t.TempDir(), "XDG_DATA_HOME="+t.TempDir())
	cmd.Dir = dir
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	require.NoError(t, cmd.Run(), "stdout:\n%s\nstderr:\n%s", out.String(), errOut.String())
	return out.String(), errOut.String()
}

func TestGenerate_HereDocumentInShellEnv(t *testing.T) {
	for _, sh := range []string{Bash, Zsh} {
		t.Run(sh, func(t *testing.T) {
			code := NewGenerator().WithShell(sh).Generate(nil, nil, nil, map[string]string{"HD": "cat <<EOF\nhello\nEOF"}, nil)
			out, errOut := runGenerated(t, sh, "", code, `echo "[$HD]"`)
			require.Equal(t, "[hello]\n", out)
			require.Empty(t, errOut)
		})
	}
}

// A command that does not parse costs its variable alone, which keeps the
// value it had
func TestGenerate_SyntaxErrorIsContained(t *testing.T) {
	broken := map[string][]string{
		Bash: {"if then (", "echo 'open", "}"},
		Zsh:  {"if then (", "echo 'open", "}}"},
		Fish: {"if (", "echo 'open", "echo (if"},
	}
	for _, sh := range []string{Bash, Zsh, Fish} {
		for _, body := range broken[sh] {
			t.Run(sh+"/"+body, func(t *testing.T) {
				// exit in fish leaves the shell itself, as it always did
				fails := "echo out; exit 3"
				if sh == Fish {
					fails = "echo out; false"
				}
				setup, check := "export KEPT=mine", `good; echo "[$BEFORE][$KEPT][$FAILS]"`
				code := (&Generator{Shell: sh}).Generate(nil,
					map[string]string{"bad": body, "good": "x"}, nil,
					map[string]string{"BEFORE": "echo fine", "KEPT": body, "FAILS": fails}, nil)
				out, errOut := runGenerated(t, sh, setup, code, check)
				require.Equal(t, "dirvana exec good\n[fine][mine][out]\n", out, errOut)
				require.Contains(t, errOut, "variable KEPT not set")
				require.NotContains(t, errOut, "FAILS")
			})
		}
	}
}

// No text of a function is ever code in the user's shell: it only calls
// dirvana, with the arguments as they were
func TestGenerate_FunctionBodyStaysOut(t *testing.T) {
	for _, sh := range []string{Bash, Zsh, Fish} {
		t.Run(sh, func(t *testing.T) {
			code := (&Generator{Shell: sh}).Generate(nil, map[string]string{"f": "echo a\n}\nend\necho ESCAPED"}, nil, nil, nil)
			require.NotContains(t, code, "ESCAPED")
			out, errOut := runGenerated(t, sh, "", code, `f "a b" '$c'`)
			require.Equal(t, "dirvana exec f a b $c\n", out, errOut)
		})
	}
}

// The script running a function gives its body what a function has
func TestCallFunction_BehavesAsWritten(t *testing.T) {
	const posix = `echo "$# $1"
local v=in
shift
cat <<EOF
it's $1 $v
EOF
[ -n "$2" ] && f x y
[ -n "$1" ] && return 7
echo not reached`
	bodies := map[string]string{Bash: posix, Zsh: posix, Fish: `echo (count $argv) $argv[1]
set -l v in
echo "it's $argv[2] $v"
test -n "$argv[3]"; and f x y
test -n "$argv[1]"; and return 7
echo not reached`}
	for sh, body := range bodies {
		t.Run(sh, func(t *testing.T) {
			bin, err := exec.LookPath(sh)
			if err != nil {
				t.Skipf("%s is not installed", sh)
			}
			script := (&Generator{Shell: sh}).CallFunction("f", body)
			argv := BuildScriptArgs(bin, sh, script, []string{"a b", "c", "d"})
			cmd := exec.Command(argv[0], argv[1:]...)
			cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+t.TempDir(), "XDG_DATA_HOME="+t.TempDir())
			out, _ := cmd.Output()
			require.Equal(t, "3 a b\nit's c in\n2 x\nit's y in\n", string(out))
			require.Equal(t, 7, cmd.ProcessState.ExitCode())
		})
	}
}

// Shells read some substitutions only once they run them. The definition
// stands then, and still nothing else is lost.
func TestGenerate_SyntaxErrorFoundWhenRun(t *testing.T) {
	for _, sh := range []string{Bash, Zsh} {
		t.Run(sh, func(t *testing.T) {
			// bash 3.2, the one of macOS, does so for $(...) too
			code := (&Generator{Shell: sh}).Generate(nil,
				map[string]string{"good": "x"}, nil,
				map[string]string{"A": "x=`if; `", "A2": "x=$(if; )", "B": "echo fine"}, nil)
			out, _ := runGenerated(t, sh, "", code, `good; echo "[$B]"`)
			require.Equal(t, "dirvana exec good\n[fine]\n", out)
		})
	}
}
