package main

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/NikitaCOEUR/dirvana/internal/shell"
	"github.com/goccy/go-yaml"
	"github.com/pelletier/go-toml/v2"
	"github.com/stretchr/testify/require"
)

// Random sessions, in the three shells. DIRVANA_FUZZ_SEED replays one, and
// DIRVANA_FUZZ_TIME (such as 60s) goes on with others for that long.
func forRandomSeeds(t *testing.T, run func(t *testing.T, sh, bin string, r *rand.Rand)) {
	bin := filepath.Join(t.TempDir(), "dirvana")
	out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput()
	require.NoError(t, err, string(out))
	seed, _ := strconv.ParseUint(os.Getenv("DIRVANA_FUZZ_SEED"), 10, 64)
	if seed == 0 {
		seed = 1
	}
	duration, _ := time.ParseDuration(os.Getenv("DIRVANA_FUZZ_TIME"))
	end := time.Now().Add(duration)
	for sh := range hookSteps {
		if !installed(sh) {
			continue
		}
		t.Run(sh, func(t *testing.T) {
			t.Parallel()
			for s := seed; s < seed+3 || (time.Now().Before(end) && !t.Failed()); s++ {
				t.Run(strconv.FormatUint(s, 10), func(t *testing.T) {
					run(t, sh, bin, rand.New(rand.NewPCG(s, 0)))
				})
			}
		})
	}
}

var shellArgs = map[string][]string{"bash": {"--norc", "--noprofile"}, "zsh": {"-f"}, "fish": {"--no-config"}}

// runShell runs a script file as an interactive shell would read it, without
// a terminal
func runShell(t *testing.T, sh, script string, env []string) string {
	t.Helper()
	cmd := exec.Command(sh, append(slices.Clone(shellArgs[sh]), script)...)
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return string(out)
}

// realHook returns what setup installs, without its test for a terminal, and
// go to move with it
func realHook(t *testing.T, sh, bin string) string {
	t.Helper()
	code, err := shell.GenerateHookCode(sh, bin)
	require.NoError(t, err)
	for _, test := range []string{`[[ ! -t 0 ]]`, "not isatty stdin"} {
		code = strings.Replace(code, test, "false", 1)
	}
	return code + "\n" + map[string]string{
		"bash": "shopt -s expand_aliases\ngo() { cd \"$1\" && __dirvana_hook; }\n",
		"zsh":  "go() { cd \"$1\"; }\n",
		"fish": "function go; cd $argv[1]; end\n",
	}[sh]
}

// oddOptions are settings of the user's shell that change how code is read
var oddOptions = map[string][]string{
	"bash": {"set -u", "set -f", "set -C", "shopt -s nullglob", "shopt -s failglob", "shopt -s extglob", "shopt -s nocasematch", "shopt -s nocaseglob", "IFS=:", "IFS=e", "IFS=", "shopt -s dotglob", "shopt -s xpg_echo", "shopt -s lastpipe 2>/dev/null", "set -o pipefail", "set +B", "set +h", "alias rm='rm -i' mv='mv -i' grep='grep --color'", "shopt -s localvar_inherit 2>/dev/null"},
	"zsh":  {"setopt no_unset", "setopt sh_word_split", "setopt ksh_arrays", "setopt extended_glob", "setopt glob_subst", "setopt ksh_glob", "setopt null_glob", "setopt no_clobber", "setopt rc_quotes", "setopt interactive_comments", "setopt no_nomatch", "setopt csh_null_glob", "setopt sh_file_expansion", "setopt magic_equal_subst", "setopt rc_expand_param", "setopt ignore_braces", "setopt bsd_echo", "setopt sh_glob", "setopt no_glob", "setopt warn_create_global", "setopt posix_builtins", "setopt no_short_loops", "setopt aliases", "setopt pushd_silent auto_pushd", "setopt local_options", "setopt typeset_silent", "IFS=:", "IFS=e", "IFS=", "setopt ksh_typeset", "setopt posix_aliases", "setopt pipe_fail", "setopt no_equals", "setopt posix_identifiers", "setopt no_function_argzero", "setopt posix_strings", "alias -g E=oops", "setopt no_multi_func_def", "setopt no_bare_glob_qual"},
	"fish": {"set -g IFS :", "set -g IFS", "set -g fish_trace ''", "function rm; command rm -i $argv; end", "function ls; end", "set -g fish_color_normal red"},
}

func quoteFor(sh, s string) string {
	if sh == "fish" {
		return "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(s) + "'"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func pick[T any](r *rand.Rand, from ...T) T { return from[r.IntN(len(from))] }

// readEnv reads what env -0 wrote, dirvana's own variables and the shell's aside
func readEnv(t *testing.T, path string) map[string]string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	env := make(map[string]string)
	for _, entry := range strings.Split(string(data), "\x00") {
		name, value, _ := strings.Cut(entry, "=")
		if name == "" || strings.HasPrefix(name, "DIRVANA_") || slices.Contains([]string{"PWD", "OLDPWD", "SHLVL", "_"}, name) {
			continue
		}
		env[name] = value
	}
	return env
}

// TestRandom_HostileConfig loads configs made of what breaks quoting. None of
// their text may run when loaded, each value and argument must arrive as it
// is written, and leaving must bring everything back.
func TestRandom_HostileConfig(t *testing.T) {
	forRandomSeeds(t, func(t *testing.T, sh, bin string, r *rand.Rand) {
		root, err := filepath.EvalSymlinks(t.TempDir())
		require.NoError(t, err)
		pieces := []string{
			"'", `"`, `\`, `\\`, "`touch $CANARY`", "$(touch $CANARY)", "(touch $CANARY)", "; touch $CANARY;", "\ntouch $CANARY\n", "&& touch $CANARY",
			"}", "{", "end\n", "fi", "\nEOF\n", "#", "$", "$HOME", "!", "!!", "*", "?", "~", "%", "%s", "\t", " ", "\r", "é", "\u202e", "\x1b[2J", "-n", "-e", "=", "|", "<", ">", ")", "(", "'\\''", "\\'", "a", "b c", ":", "^", "[", "]", "\\\n", "\x7f",
		}
		hostile := func() string {
			var s strings.Builder
			for range r.IntN(7) {
				s.WriteString(pick(r, pieces...))
			}
			return s.String()
		}
		aliases, functions, env := map[string]any{}, map[string]any{}, map[string]any{}
		want := map[string]string{}
		for i := range 4 {
			name := fmt.Sprintf("V%d", i)
			want[name] = hostile()
			env[name] = want[name]
		}
		for i := range 2 {
			name := fmt.Sprintf("S%d", i)
			// $(...) drops the newlines a value ends with
			want[name] = strings.TrimRight(hostile(), "\n")
			env[name] = map[string]any{"sh": "printf %s " + quoteFor(sh, want[name])}
		}
		entry := strings.ReplaceAll(hostile(), ":", "")
		want["L"] = "/" + entry + ":/was"
		env["L"] = map[string]any{"prepend": []string{"/" + entry}}
		// Never run here, only loaded
		for i := range 5 {
			aliases[fmt.Sprintf("x%d", i)] = map[string]any{"command": "x" + hostile(), "completion": "x" + hostile(), "else": "x" + hostile(), "when": map[string]any{"file": "x" + hostile()}}
			functions[fmt.Sprintf("y%d", i)] = "x" + hostile()
		}
		odd := pick(r, "a.b", "a+b", "a@b", "a:b", "a^b", "a%b", "a,b", "-a", "é", "a!b", "..", "1", "git-x",
			"if", "then", "else", "elif", "fi", "case", "esac", "for", "select", "while", "until", "do", "done", "in", "function", "time", "coproc", "end", "repeat", "foreach",
			"alias", "unalias", "eval", "export", "unset", "complete", "compdef", "builtin", "command", "true", "test", "echo", "source", "local", "return", "shift", "typeset", "set", "cd", "type", "printf", "read", "functions", "begin", "not", "string", "exec", "nocorrect", "noglob", "declare")
		if r.IntN(2) == 0 {
			functions[odd] = "echo odd"
		} else {
			aliases[odd] = "echo odd"
		}
		functions["show"] = map[string]string{"fish": `printf '<%s>' $argv`}[sh]
		if sh != "fish" {
			functions["show"] = `printf '<%s>' "$@"`
		}
		aliases["say"] = "printf '<%s>'"

		format := pick(r, "json", "yml", "yaml", "toml")
		marshal := map[string]func(any) ([]byte, error){"json": json.Marshal, "toml": toml.Marshal}[format]
		if marshal == nil {
			marshal = func(v any) ([]byte, error) { return yaml.MarshalWithOptions(v, yaml.JSON()) }
		}
		data, err := marshal(map[string]any{"aliases": aliases, "functions": functions, "env": env})
		require.NoError(t, err)
		dir := filepath.Join(root, "p"+strings.ReplaceAll(pick(r, "", " x", "'", "$(touch $CANARY)", "`touch $CANARY`", `\`, "é", "\n", ";touch $CANARY;", "-", "*"), "/", ""))
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(root, "home"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".dirvana."+format), data, 0o600))

		canary := filepath.Join(root, "canary")
		environ := []string{"HOME=" + root + "/home", "PATH=" + os.Getenv("PATH"), "DV=" + bin, "DIRVANA_SHELL=" + sh, "CANARY=" + canary, "V0=was", "S0=was", "L=/was", "R=" + root}
		allow := exec.Command(bin, "allow", "--auto-approve-shell", dir)
		allow.Env = environ
		out, err := allow.CombinedOutput()
		require.NoError(t, err, string(out))
		for _, c := range string(out) {
			require.False(t, c == '\x1b' || c == '\r' || c == '\u202e', "allow shows %q in %q", c, out)
		}

		var args []string
		for range r.IntN(4) {
			args = append(args, "a"+hostile())
		}
		quoted, wantArgs := "", "<>"
		if len(args) > 0 {
			wantArgs = "<" + strings.Join(args, "><") + ">"
			for _, arg := range args {
				quoted += " " + quoteFor(sh, arg)
			}
		}
		steps := hookSteps[sh]
		if r.IntN(2) == 0 {
			steps = realHook(t, sh, bin)
		}
		options := ""
		for range r.IntN(4) {
			options += pick(r, oddOptions[sh]...) + "\n"
		}
		t.Logf("OPTIONS=%q hook=%v", options, steps != hookSteps[sh])
		script := options + steps + `env -0 > "$R/before"
go ` + quoteFor(sh, dir) + `
env -0 > "$R/in"
say` + quoted + ` > "$R/said"
show` + quoted + ` > "$R/shown"
go /
env -0 > "$R/after"
true
`
		require.NoError(t, os.WriteFile(filepath.Join(root, "script"), []byte(script), 0o600))
		said := runShell(t, sh, filepath.Join(root, "script"), environ)
		require.Empty(t, said, "%q %s", options, data)
		require.NoFileExists(t, canary, "%s", data)

		before, in, after := readEnv(t, root+"/before"), readEnv(t, root+"/in"), readEnv(t, root+"/after")
		for name, value := range want {
			require.Equal(t, value, in[name], "%s in %s", name, data)
		}
		require.Equal(t, before, after, "%q %s", options, data)
		for _, file := range []string{"said", "shown"} {
			got, err := os.ReadFile(filepath.Join(root, file))
			require.NoError(t, err)
			require.Equal(t, wantArgs, string(got), "%s in %q", file, dir)
		}
	})
}

// randomConfig defines some of the same few names, each time otherwise
func randomConfig(t *testing.T, r *rand.Rand) string {
	t.Helper()
	c := map[string]any{}
	aliases, functions, env := map[string]any{}, map[string]any{}, map[string]any{}
	for _, name := range []string{"n1", "n2", "n3"} {
		id := fmt.Sprintf("%s%d", name, r.IntN(1000))
		switch r.IntN(6) {
		case 0:
			aliases[name] = "echo " + id
		case 1:
			aliases[name] = map[string]any{"command": "echo when-" + id, "else": "echo else-" + id, "when": map[string]any{"var": pick(r, "V1", "V2")}}
		case 2:
			functions[name] = "echo fn-" + id + " $1"
		case 3:
			aliases[name] = "echo {{ .USER_WORKING_DIR }} $V2 " + id
		}
	}
	for _, name := range []string{"V1", "V2"} {
		switch r.IntN(6) {
		case 0:
			env[name] = strconv.Itoa(r.IntN(1000))
		case 1:
			env[name] = pick(r, "{{ .DIRVANA_DIR }}", "{{ .USER_WORKING_DIR | sha256sum | trunc 8 }}", `t{{ env "`+name+`" }}`, `1{{ env "V1" }}2{{ env "V2" }}`)
		case 2:
			env[name] = map[string]any{"sh": pick(r, "pwd", "echo s$"+name, "echo fixed", "exit 3", "echo $V1-$V2", "echo 'broken")}
		}
	}
	switch r.IntN(6) {
	case 0, 1:
		env["LIST"] = map[string]any{"prepend": []string{"bin", "/x" + strconv.Itoa(r.IntN(3))}}
	case 2:
		env["LIST"] = map[string]any{"sh": "echo /s" + strconv.Itoa(r.IntN(3)) + ":$LIST"}
	case 3:
		env["LIST"] = `/t:{{ env "LIST" }}`
	}
	if r.IntN(3) == 0 {
		env["PATH"] = map[string]any{"prepend": []string{"bin"}}
	}
	c["aliases"], c["functions"], c["env"] = aliases, functions, env
	c["local_only"], c["ignore_global"] = r.IntN(6) == 0, r.IntN(6) == 0
	data, err := json.Marshal(c)
	require.NoError(t, err)
	return string(data)
}

func installed(sh string) bool {
	_, err := exec.LookPath(sh)
	return err == nil
}

// lookCode defines look, which writes the environment to a file, and what
// each name does to another
func lookCode(sh string) string {
	if sh == "fish" {
		return `function look
  env -0 > $argv[1]
  for n in n1 n2 n3
    if type -q $n; $n arg; else; echo no $n; end
  end > $argv[1].names 2>/dev/null
end
`
	}
	return `look() { env -0 > "$1"; for n in n1 n2 n3; do if type $n >/dev/null 2>&1; then eval "$n arg"; else echo "no $n"; fi; done > "$1.names" 2>/dev/null; }
`
}

// compareLooks compares what the session saw after every cd of the log with
// what a new shell saw there
func compareLooks(t *testing.T, root string, log []string) {
	t.Helper()
	done := 0
	for i, line := range log {
		if !strings.HasPrefix(line, "cd ") {
			continue
		}
		done++
		story := strings.Join(log[:i+1], "\n")
		look := filepath.Join(root, "look"+strconv.Itoa(done))
		got, want := readEnv(t, look), readEnv(t, look+".fresh")
		for _, env := range []map[string]string{got, want} {
			delete(env, "USER") // fish sets it, as zsh does the next
			delete(env, "LOGNAME")
			delete(env, "OWNPATH")
			delete(env, "XDG_CACHE_HOME")
			// The user's entries may have come before or after dirvana's
			for _, list := range []string{"LIST", "PATH"} {
				entries := strings.Split(env[list], ":")
				slices.Sort(entries)
				env[list] = strings.Join(entries, ":")
			}
		}
		require.Equal(t, want, got, "%s", story)
		gotNames, err := os.ReadFile(look + ".names")
		require.NoError(t, err)
		wantNames, err := os.ReadFile(look + ".fresh.names")
		require.NoError(t, err)
		require.Equal(t, string(wantNames), string(gotNames), "%s", story)
	}
}

// TestRandom_Walk wanders between projects while their configs, approvals and
// the user's own variables change. After every cd, the session must have what
// a shell opened there would.
func TestRandom_Walk(t *testing.T) {
	forRandomSeeds(t, func(t *testing.T, sh, bin string, r *rand.Rand) {
		root, err := filepath.EvalSymlinks(t.TempDir())
		require.NoError(t, err)
		dirs := []string{"a", "a/b", "a/b/c", "a/d", "e", "e/f", ".", "a/b/c/deep", "home", "link", "link/c"}
		for _, dir := range append(slices.Clone(dirs), "home/.config/dirvana", "new") {
			if dir != "link" && dir != "link/c" {
				require.NoError(t, os.MkdirAll(filepath.Join(root, dir), 0o755))
			}
		}
		require.NoError(t, os.Symlink("a/b", filepath.Join(root, "link")))
		environ := []string{"HOME=" + root + "/home", "PATH=" + os.Getenv("PATH"), "DV=" + bin, "DIRVANA_SHELL=" + sh, "R=" + root}
		base := map[string]string{"V1": "u1", "LIST": "/u:/v"}

		hook := realHook(t, sh, bin)
		script := hook + lookCode(sh)
		var log []string
		files := 0
		step := func(what, code string) {
			log = append(log, what)
			script += code + "\n"
		}
		write := func(path string) {
			files++
			content := randomConfig(t, r)
			require.NoError(t, os.WriteFile(filepath.Join(root, "new", strconv.Itoa(files)), []byte(content), 0o600))
			step("write "+path+" "+content, fmt.Sprintf(`cp "$R/new/%d" "$R/%s"`, files, path))
		}
		allow := func(dir string) {
			step("allow "+dir, fmt.Sprintf(`"$DV" allow --auto-approve-shell "$R/%s" </dev/null >/dev/null 2>&1`, dir))
		}
		configDirs := []string{"a", "a/b", "a/b/c", "e", "e/f"}
		write("home/.config/dirvana/global.yml")
		for _, dir := range configDirs {
			write(dir + "/.dirvana.yml")
			allow(dir)
		}
		set := func(name, value string) string {
			if sh == "fish" {
				return "set -gx " + name + " " + value
			}
			return "export " + name + "=" + value
		}

		at, looks := "", 0
		for range 40 {
			switch r.IntN(14) {
			case 0:
				write(pick(r, configDirs...) + "/.dirvana.yml")
			case 1:
				write("home/.config/dirvana/global.yml")
			case 2:
				dir := pick(r, configDirs...)
				step("remove "+dir, fmt.Sprintf(`rm -f "$R/%s/.dirvana.yml"`, dir))
			case 3:
				allow(pick(r, configDirs...))
			case 4:
				dir := pick(r, configDirs...)
				step("revoke "+dir, fmt.Sprintf(`"$DV" revoke "$R/%s" >/dev/null 2>&1`, dir))
			case 5:
				entry := fmt.Sprintf("/user%d", len(log))
				base["LIST"] = entry + ":" + base["LIST"]
				step("user prepends "+entry, set("LIST", `"`+entry+`:$LIST"`))
			case 7:
				// ~/.bashrc again, or a new shell opened from this one
				require.NoError(t, os.WriteFile(filepath.Join(root, "hook"), []byte(hook), 0o600))
				step("source the hook again", `source "$R/hook"`)
			case 6:
				step("clean", `"$DV" clean --all >/dev/null 2>&1`)
			default:
				to := pick(r, dirs...)
				if to == at {
					continue
				}
				looks++
				oracle := sh
				if inner := pick(r, "bash", "zsh", "fish", "", "", "", "", "", ""); inner != "" && installed(inner) {
					step("cd "+to+" in "+inner+", opened from this shell", fmt.Sprintf(`%s %s "$R/fresh.%s" "$R/%s" "$R/look%d"`, inner, strings.Join(shellArgs[inner], " "), inner, to, looks))
					oracle = inner
				} else {
					at = to
					step("cd "+to, fmt.Sprintf(`go "$R/%s"; look "$R/look%d"`, to, looks))
				}
				fresh := `env -i HOME="$HOME" PATH="$OWNPATH" DV="$DV" R="$R" XDG_CACHE_HOME="$R/fresh"`
				for name, value := range base {
					fresh += " " + name + "='" + value + "'"
				}
				script += fmt.Sprintf(`%s %s %s "$R/fresh.%s" "$R/%s" "$R/look%d.fresh"`+"\n", fresh, oracle, strings.Join(shellArgs[oracle], " "), oracle, to, looks)
			}
		}
		for other := range shellArgs {
			argv := map[bool]string{true: "go $argv[1]; look $argv[2]\n", false: `go "$1"; look "$2"` + "\n"}[other == "fish"]
			code := realHook(t, other, bin) + lookCode(other) + argv + "true\n"
			require.NoError(t, os.WriteFile(filepath.Join(root, "fresh."+other), []byte(code), 0o600))
		}
		require.NoError(t, os.WriteFile(filepath.Join(root, "script"), []byte(script+"true\n"), 0o600))
		environ = append(environ, "OWNPATH="+os.Getenv("PATH"), "V1=u1", "LIST=/u:/v")
		runShell(t, sh, filepath.Join(root, "script"), environ)

		compareLooks(t, root, log)
	})
}
