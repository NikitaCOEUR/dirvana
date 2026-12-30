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

// A definition that does not parse costs itself alone, and is named
func TestGenerate_SyntaxErrorIsContained(t *testing.T) {
	broken := map[string][]string{
		Bash: {"if then (", "x=$(if; )", "echo 'open", "cat <<E\nno end", "}"},
		Zsh:  {"if then (", "echo 'open", "}}"},
		Fish: {"if (", "echo 'open", "echo (if"},
	}
	checks := map[string]string{Fish: `good; echo "[$BEFORE][$KEPT][$FAILS]"; type -q bad; and echo defined; true`}
	for _, sh := range []string{Bash, Zsh, Fish} {
		for _, body := range broken[sh] {
			t.Run(sh+"/"+body, func(t *testing.T) {
				good := "echo $(echo it works)"
				if sh == Fish {
					good = "echo (echo it works)"
				}
				code := (&Generator{Shell: sh}).Generate(nil,
					map[string]string{"bad": body, "good": good}, nil,
					map[string]string{"BEFORE": "echo fine", "KEPT": body, "FAILS": "echo out; exit 3"}, nil)
				check := checks[sh]
				if check == "" {
					check = `good; echo "[$BEFORE][$KEPT][$FAILS]"; ! type bad >/dev/null 2>&1 || echo defined`
				}
				setup := "export KEPT=mine"
				if sh == Fish {
					// exit there leaves the shell itself, as it always did
					code = (&Generator{Shell: sh}).Generate(nil,
						map[string]string{"bad": body, "good": good}, nil,
						map[string]string{"BEFORE": "echo fine", "KEPT": body, "FAILS": "echo out; false"}, nil)
				}
				out, errOut := runGenerated(t, sh, setup, code, check)
				require.Equal(t, "it works\n[fine][mine][out]\n", out, errOut)
				require.Contains(t, errOut, "function bad not loaded")
				require.Contains(t, errOut, "variable KEPT not set")
				require.NotContains(t, errOut, "FAILS")
			})
		}
	}
}

// Shells read some substitutions only once they run them. The definition
// stands then, and still nothing else is lost.
func TestGenerate_SyntaxErrorFoundWhenRun(t *testing.T) {
	for _, sh := range []string{Bash, Zsh} {
		t.Run(sh, func(t *testing.T) {
			code := (&Generator{Shell: sh}).Generate(nil,
				map[string]string{"bad": "x=`if; `", "good": "echo it works"}, nil,
				map[string]string{"A": "x=`if; `", "B": "echo fine"}, nil)
			out, _ := runGenerated(t, sh, "", code, `good; echo "[$B]"`)
			require.Equal(t, "it works\n[fine]\n", out)
		})
	}
}
