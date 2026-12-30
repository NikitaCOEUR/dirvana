package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The hook's own steps, without its test for a terminal
var hookSteps = map[string]string{
	"bash": `shopt -s expand_aliases
go() { cd "$1"; local c; c=$("$DV" export --prev "${P:-}") || echo "export failed"; [[ -n "$c" ]] && eval "$c"; P="$PWD"; }
`,
	"zsh": `go() { cd "$1"; local c; c=$("$DV" export --prev "${P:-}") || echo "export failed"; [[ -n "$c" ]] && eval "$c"; typeset -g P="$PWD"; }
`,
	"fish": `function go
  cd $argv[1]
  set -l c ("$DV" export --prev "$P")
  if test -n "$c"
    printf '%s\n' $c > $HOME/code; source $HOME/code
  end
  set -g P "$PWD"
end
`,
}

// TestSession_LoadsOnlyWhenTheConfigurationChanges walks a real shell
// through projects with the real binary. Each sh: command leaves a line in a
// file when it runs.
func TestSession_LoadsOnlyWhenTheConfigurationChanges(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "dirvana")
	out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput()
	require.NoError(t, err, string(out))

	const config = `aliases: {hi: echo hi}
functions: {fn: echo fn}
env:
  WHERE: "{{.DIRVANA_DIR}}"
  EACH: {sh: "echo each >> $LOG; pwd"}
  GROW: {sh: "echo $PWD:$GROW"}
  FIXED: {sh: "echo /bin:$FIXED"}
`
	for sh, steps := range hookSteps {
		t.Run(sh, func(t *testing.T) {
			t.Parallel()
			shell, err := exec.LookPath(sh)
			if err != nil {
				t.Skipf("%s is not installed", sh)
			}
			root, err := filepath.EvalSymlinks(t.TempDir())
			require.NoError(t, err)
			write := func(path, content string) {
				path = filepath.Join(root, path)
				require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
				require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
			}
			write("home/x", "")
			write("a/.dirvana.yml", config)
			write("a/sub/deep/x", "")
			write("a/child/.dirvana.yml", "aliases: {childonly: echo c}\nenv: {CHILD: yes, HERE: '{{.USER_WORKING_DIR | base}}'}\n")
			write("a/child/in/x", "")
			write("a/denied/.dirvana.yml", "aliases: {no: echo no}\n")
			write("twin/.dirvana.yml", config) // same content, other project

			env := []string{
				"HOME=" + root + "/home", "PATH=" + os.Getenv("PATH"), "DV=" + bin, "LOG=" + root + "/log",
				"ROOT=" + root, "DIRVANA_SHELL=" + sh, "GROW=g", "FIXED=f", "WHERE=mine",
			}
			for _, dir := range []string{"a", "a/child", "twin"} {
				cmd := exec.Command(bin, "allow", "--auto-approve-shell", filepath.Join(root, dir))
				cmd.Env = env
				out, err := cmd.CombinedOutput()
				require.NoError(t, err, string(out))
			}

			show := `s() { echo "$1 where=${WHERE:-} here=${HERE:-} each=${EACH:-} grow=${GROW:-} fixed=${FIXED:-} child=${CHILD:-} ran=$(cat "$LOG" 2>/dev/null | tr '\n' ' ')"; rm -f "$LOG"; }
has() { for n in hi fn childonly no; do type $n >/dev/null 2>&1 && echo "has $n"; done; }
`
			truncate, edit := `eval 'unset -f fn'`, `echo 'env: {WHERE: edited}' > "$ROOT/a/.dirvana.yml"`
			if sh == "fish" {
				show = `function s; set -l ran (cat $LOG 2>/dev/null); set -q ran[1]; and set -a ran ""; echo "$argv[1] where=$WHERE here=$HERE each=$EACH grow=$GROW fixed=$FIXED child=$CHILD ran=$ran"; rm -f $LOG; end
function has; for n in hi fn childonly no; type -q $n; and echo "has $n"; end; end
`
				truncate = `functions -e fn`
			}
			script := steps + show + strings.Join([]string{
				`go "$ROOT/a"`, "s load", "has",
				truncate, // a full load would bring it back
				`go "$ROOT/a/sub"`, "s sub", "has",
				`go "$ROOT/a/sub/deep"`, "s deep",
				`go "$ROOT/a/denied"`, "s denied", "has",
				`go "$ROOT/a/child"`, "s child", "has",
				`go "$ROOT/a/child/in"`, "s inner",
				`go "$ROOT/a"`, "s back", "has",
				`go "$ROOT/twin"`, "s twin",
				`go "$ROOT"`, "s left", "has",
				`go "$ROOT/a/sub"`, "s again",
				// Same config, but its commands lost their approval
				`"$DV" revoke "$ROOT/a" >/dev/null 2>&1; "$DV" allow "$ROOT/a" </dev/null >/dev/null 2>&1`,
				`go "$ROOT/a/sub/deep"`, "s withheld", "has",
				edit,
				`go "$ROOT/a"`, "s edited", "has",
				`go /`, "s out", "has",
			}, "\n") + "\ntrue\n"
			write("home/script", script)

			args := map[string][]string{"bash": {"--norc", "--noprofile"}, "zsh": {"-f"}, "fish": {"--no-config"}}[sh]
			cmd := exec.Command(shell, append(args, filepath.Join(root, "home/script"))...)
			cmd.Env = env
			// Without the terminal of whoever runs the tests, nobody is asked
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			got, err := cmd.CombinedOutput()
			require.NoError(t, err, string(got))

			want := `load where=/a here= each=/a grow=/a:g fixed=/bin:f child= ran=each
has hi
has fn
sub where=/a here= each=/a/sub grow=/a/sub:g fixed=/bin:f child= ran=each
has hi
deep where=/a here= each=/a/sub/deep grow=/a/sub/deep:g fixed=/bin:f child= ran=each
denied where=/a here= each=/a/denied grow=/a/denied:g fixed=/bin:f child= ran=each
has hi
child where=/a here=child each=/a/child grow=/a/child:g fixed=/bin:f child=yes ran=each
has hi
has fn
has childonly
inner where=/a here=in each=/a/child/in grow=/a/child/in:g fixed=/bin:f child=yes ran=each
back where=/a here= each=/a grow=/a:g fixed=/bin:f child= ran=each
has hi
has fn
twin where=/twin here= each=/twin grow=/twin:g fixed=/bin:f child= ran=each
left where=mine here= each= grow=g fixed=f child= ran=
again where=/a here= each=/a/sub grow=/a/sub:g fixed=/bin:f child= ran=each
withheld where=/a here= each= grow=g fixed=f child= ran=
has hi
has fn
edited where=edited here= each= grow=g fixed=f child= ran=
out where=mine here= each= grow=g fixed=f child= ran=
`
			var lines []string
			for _, line := range strings.Split(strings.ReplaceAll(string(got), root, ""), "\n") {
				// What dirvana says goes to stderr when there is no terminal
				if regexp.MustCompile(`^(s|has|load|sub|deep|denied|child|inner|back|twin|left|again|withheld|edited|out) `).MatchString(line) {
					lines = append(lines, strings.TrimRight(line, " "))
				}
			}
			assert.Equal(t, want, strings.Join(lines, "\n")+"\n", string(got))
		})
	}
}
