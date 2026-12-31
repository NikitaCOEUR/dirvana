package completion

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// nativeCase is a command line typed twice: with the tool and the completion
// its authors ship, then with an alias dirvana completes. Both must offer the
// same.
type nativeCase struct {
	alias   string // what the alias runs
	typed   string // typed after it, up to the cursor
	differs string // why dirvana offers something else, when it should; "zsh: why" in that shell only
}

// officialScripts are the commands that print the completion of a tool for
// bash. Those of the other tools come with the system.
var officialScripts = map[string]string{
	"kubectl":       "kubectl completion bash",
	"helm":          "helm completion bash",
	"argocd":        "argocd completion bash",
	"flux":          "flux completion bash",
	"gh":            "gh completion -s bash",
	"aqua":          "aqua completion bash",
	"task":          "task --completion bash",
	"just":          "just --completions bash",
	"uv":            "uv generate-shell-completion bash",
	"rustup":        "rustup completions bash",
	"cargo":         "rustup completions bash cargo",
	"poetry":        "poetry completions bash",
	"npm":           "npm completion",
	"pnpm":          "pnpm completion bash",
	"pip":           "pip completion --bash",
	"rg":            "rg --generate complete-bash",
	"node":          "node --completion-bash",
	"black":         "_BLACK_COMPLETE=bash_source black",
	"flask":         "_FLASK_COMPLETE=bash_source flask",
	"golangci-lint": "golangci-lint completion bash",
	"terraform":     `echo "complete -C terraform terraform"`,
	"aws":           `echo "complete -C aws_completer aws"`,
	"gcloud":        `cat "$(dirname "$(readlink -f "$(command -v gcloud)")")/../completion.bash.inc"`,
}

var nativeCases = []nativeCase{
	{alias: "kubectl", typed: ""},
	{alias: "kubectl", typed: "get --out"},
	{alias: "kubectl", typed: "get --output="},
	{alias: "kubectl", typed: "get --output=js"},
	{alias: "kubectl", typed: "apply -f "},
	{alias: "kubectl", typed: "completion "},
	{alias: "kubectl", typed: "completion bash "},
	{alias: "kubectl", typed: "--kubeconfig "},
	{alias: "kubectl get", typed: "--output=wi"},
	{alias: "KUBECONFIG=/dev/null kubectl", typed: "config vi"},
	{alias: "argocd", typed: "", differs: "dirvana also has help, which argocd itself lists"},
	{alias: "argocd", typed: "version "},
	{alias: "flux", typed: "get "},
	{alias: "gh", typed: "pr "},
	{alias: "gh", typed: "pr list --state "},
	{alias: "golangci-lint", typed: ""},
	{alias: "golangci-lint", typed: "run --conf"},
	{alias: "terraform", typed: ""},
	{alias: "terraform", typed: "workspace "},
	{alias: "terraform", typed: "plan -var-f"},
	{alias: "docker", typed: ""},
	{alias: "docker", typed: "run --netw"},
	{alias: "docker compose", typed: ""},
	{alias: "git", typed: "check"},
	{alias: "git", typed: "checkout "},
	{alias: "git", typed: "checkout fea"},
	{alias: "git", typed: "log --form"},
	{alias: "git", typed: "log --pretty="},
	{alias: "git", typed: "push "},
	{alias: "git", typed: "push origin fi"},
	{alias: "git", typed: "-C "},
	{alias: "git", typed: "add "},
	{alias: "git checkout", typed: "fi"},
	{alias: "make", typed: ""},
	{alias: "make", typed: "-C "},
	{alias: "make", typed: "-C s"},
	{alias: "task", typed: ""},
	{alias: "task", typed: "db"},
	{alias: "just", typed: ""},
	{alias: "just", typed: "--li"},
	{alias: "uv", typed: ""},
	{alias: "uv", typed: "pip "},
	{alias: "rustup", typed: ""},
	{alias: "cargo", typed: "", differs: "not asked, as it can run code of the project"},
	{alias: "cargo", typed: "build --re", differs: "not asked, as it can run code of the project"},
	{alias: "poetry", typed: ""},
	{alias: "npm", typed: ""},
	{alias: "npm", typed: "run "},
	{alias: "npm run", typed: ""},
	{alias: "pnpm", typed: "", differs: "not asked, as it can run code of the project"},
	{alias: "pip", typed: "", differs: "zsh: it adds files, where a command is expected"},
	{alias: "pip", typed: "inst"},
	{alias: "rg", typed: "--ignore-"},
	{alias: "node", typed: "--insp"},
	{alias: "black", typed: "--li"},
	{alias: "flask", typed: "r", differs: "not asked, as it can run code of the project"},
	{alias: "aws", typed: "s3", differs: "aws gives what follows s3, which would replace it"},
	{alias: "aws", typed: "s3 "},
	{alias: "gcloud", typed: "comp"},
	{alias: "systemctl", typed: "sta"},
	{alias: "tar", typed: ""},
	{alias: "curl", typed: "--da"},
	{alias: "chmod", typed: "--re"},
	{alias: "jq", typed: ""},
}

// terminal is an interactive shell in a pseudo-terminal, whose command line
// is typed and read back as a person would
type terminal struct {
	t     *testing.T
	keys  io.Writer
	line  string // the file the shell writes its command line to
	shell string
}

// lineKeys bind Ctrl-G to writing the command line to $LINE, and Ctrl-O to
// putting every candidate in it
var lineKeys = map[string]string{
	"bash": `bind 'set bell-style none'; bind 'set completion-query-items 0'; bind 'set page-completions off'
bind 'set enable-bracketed-paste off'; bind '"\C-o": insert-completions'
__line() { printf %s "$READLINE_LINE" >"$LINE.new"; mv -f "$LINE.new" "$LINE"; }; bind -x '"\C-g": __line'
`,
	"zsh": `unsetopt beep prompt_sp; bindkey -e
__line() { print -rn -- "$BUFFER" >"$LINE.new"; command mv -f "$LINE.new" "$LINE"; }; zle -N __line; bindkey '^G' __line
__all_fn() { _main_complete; compstate[insert]=all; compstate[list]=; }; zle -C __all complete-word __all_fn; bindkey '^O' __all
zstyle ':completion:*' insert-tab false
`,
	"fish": `function fish_prompt; end; set -g fish_autosuggestion_enabled 0
function __line; commandline >$LINE.new; command mv -f $LINE.new $LINE; end; bind \cg __line
function __all; complete -C(commandline) | string replace -r '\t.*' '' >$LINE.new; command mv -f $LINE.new $LINE; end; bind \co __all
`,
}

func openTerminal(t *testing.T, sh, dir string, env []string, rc string) *terminal {
	t.Helper()
	home := t.TempDir()
	term := &terminal{t: t, line: filepath.Join(home, "line"), shell: sh}
	rcFile := filepath.Join(home, "rc")
	args := map[string]string{
		"bash": "bash --noprofile --rcfile " + rcFile + " -i",
		"zsh":  "zsh -i",
		"fish": "fish -C 'source " + rcFile + "' -i",
	}
	if sh == "zsh" {
		rcFile = filepath.Join(home, ".zshrc")
	}
	require.NoError(t, os.WriteFile(rcFile, []byte(rc+"\n"+lineKeys[sh]), 0o600))
	cmd := exec.Command("script", "-qec", args[sh], "/dev/null")
	cmd.Dir = dir
	cmd.Env = append(slices.Clone(env), "LINE="+term.line, "ZDOTDIR="+home, "TERM=dumb", "SHELL=/bin/sh", "COLUMNS=200", "fish_features=no-query-term")
	keys, err := cmd.StdinPipe()
	require.NoError(t, err)
	cmd.Stdout = io.Discard
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = keys.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() })
	term.keys = keys
	// Keys typed before the shell reads them are lost in fish, and late in the
	// others: a line of its own tells the answers to them from what follows
	try := 0
	require.Eventually(t, func() bool {
		try++
		got := term.press(fmt.Sprintf("\x15ready%d\x07", try), time.Second)
		return got != nil && strings.TrimSpace(*got) == fmt.Sprintf("ready%d", try)
	}, 40*time.Second, time.Millisecond, "%s does not start", sh)
	return term
}

// press types keys the last of which writes the command line, and returns it
func (s *terminal) press(keys string, wait time.Duration) *string {
	_ = os.Remove(s.line)
	_, _ = io.WriteString(s.keys, keys)
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(3 * time.Millisecond) {
		if got, err := os.ReadFile(s.line); err == nil {
			line := string(got)
			return &line
		}
	}
	return nil
}

// complete returns what Tab makes of a line, and all the candidates, without
// the command itself
func (s *terminal) complete(command, typed string) (line string, all []string) {
	s.t.Helper()
	clean := func(got *string) string {
		require.NotNil(s.t, got, "%s does not answer for %s %s", s.shell, command, typed)
		return strings.TrimPrefix(*got, command+" ")
	}
	line = strings.TrimSuffix(clean(s.press("\x15"+command+" "+typed+"\t\x07", 20*time.Second)), "\n")
	keys := "\x0f\x07"
	if s.shell == "fish" {
		_, _ = io.WriteString(s.keys, "\x1b") // closes the list of candidates
		// Any key that follows at once would be taken for Alt and that key
		time.Sleep(100 * time.Millisecond)
		keys = "\x0f"
	}
	if s.shell == "zsh" {
		// Interrupting drops the keys that are not read yet
		_, _ = io.WriteString(s.keys, "\x03")
		time.Sleep(50 * time.Millisecond)
	}
	list := clean(s.press("\x15"+command+" "+typed+keys, 20*time.Second))
	if s.shell == "fish" {
		all = strings.Split(strings.TrimSpace(list), "\n")
	} else {
		// What was typed before the word stays in front
		before := typed[:strings.LastIndex(typed, " ")+1]
		all = strings.Fields(strings.TrimPrefix(list, before))
	}
	slices.Sort(all)
	return line, slices.Compact(all)
}

// nativeWorkspace is a project with something to complete for each tool
func nativeWorkspace(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for name, content := range map[string]string{
		"src/lib/a.c": "", "docs/x.md": "", "values.yaml": "", "d.json": "{}", "play.yml": "",
		"Makefile":     "build:\n\techo b\ntest:\n\techo t\n",
		"justfile":     "build:\n    echo b\ndeploy env:\n    echo d\n",
		"Taskfile.yml": "version: '3'\ntasks:\n  lint: {desc: Run lint, cmds: [echo l]}\n  db:migrate: {desc: Migrate, cmds: [echo m]}\n",
		"package.json": `{"name":"x","scripts":{"dev":"echo d","test:unit":"echo t"}}`,
		"main.tf":      `resource "null_resource" "a" {}`,
	} {
		path := filepath.Join(dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	out, err := exec.Command("bash", "-c", `cd "$0" && git init -q -b main && git -c user.name=t -c user.email=t@t.invalid commit -q --allow-empty -m init &&
git branch feature/login && git branch fix-1 && git remote add origin https://example.invalid/x && git update-ref refs/remotes/origin/main HEAD`, dir).CombinedOutput()
	require.NoError(t, err, string(out))
	return dir
}

// TestNativeCompletion compares dirvana with the completion tools ship, in
// real terminals. It takes the tools of the machine as they are, so it only runs
// when DIRVANA_NATIVE_SHELLS names shells: task test-completion-native.
func TestNativeCompletion(t *testing.T) {
	shells := strings.Fields(os.Getenv("DIRVANA_NATIVE_SHELLS"))
	if len(shells) == 0 {
		t.Skip("DIRVANA_NATIVE_SHELLS is not set")
	}
	for _, needed := range []string{"script", "bash", "git"} {
		if _, err := exec.LookPath(needed); err != nil {
			t.Skipf("%s is not installed", needed)
		}
	}
	dir := nativeWorkspace(t)
	home := t.TempDir()
	bin := filepath.Join(home, "dirvana")
	out, err := exec.Command("go", "build", "-o", bin, "../../cmd/dirvana").CombinedOutput()
	require.NoError(t, err, string(out))
	env := []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8"}

	config := "aliases:\n"
	names := map[string]string{}
	official := "source /usr/share/bash-completion/bash_completion 2>/dev/null\n"
	loaded := map[string]bool{}
	var cases []nativeCase
	for _, c := range nativeCases {
		words := strings.Fields(c.alias)
		if strings.Contains(words[0], "=") {
			words = words[1:]
		}
		if only := os.Getenv("DIRVANA_NATIVE_TOOL"); only != "" && only != words[0] {
			continue
		}
		if _, err := exec.LookPath(words[0]); err != nil {
			continue
		}
		cases = append(cases, c)
		if names[c.alias] == "" {
			names[c.alias] = fmt.Sprintf("x%d", len(names))
			config += fmt.Sprintf("  %s: %q\n", names[c.alias], c.alias)
		}
		if script := officialScripts[words[0]]; script != "" && !loaded[words[0]] {
			loaded[words[0]] = true
			official += "source <(" + script + " 2>/dev/null)\n"
		}
	}
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".dirvana.yml"), []byte(config), 0o600))
	allow := exec.Command(bin, "allow", dir)
	allow.Env = env
	out, err = allow.CombinedOutput()
	require.NoError(t, err, string(out))

	native := make([]completed, len(cases))
	reference := openTerminal(t, "bash", dir, env, official)
	for i, c := range cases {
		native[i].line, native[i].all = reference.complete(c.alias, c.typed)
	}

	load := map[string]string{
		"bash": `source /usr/share/bash-completion/bash_completion 2>/dev/null; eval "$(DIRVANA_SHELL=bash ` + bin + ` export)"`,
		"zsh":  `autoload -Uz compinit; compinit -u -D; eval "$(DIRVANA_SHELL=zsh ` + bin + ` export)"`,
		"fish": `DIRVANA_SHELL=fish ` + bin + ` export | source`,
	}
	for _, sh := range shells {
		t.Run(sh, func(t *testing.T) {
			term := openTerminal(t, sh, dir, env, load[sh])
			for i, c := range cases {
				t.Run(strings.TrimSpace(c.alias+" "+c.typed), func(t *testing.T) {
					start := time.Now()
					line, all := term.complete(names[c.alias], c.typed)
					took := time.Since(start)
					if shell, _, one := strings.Cut(c.differs, ": "); c.differs != "" && (!one || shell == sh) {
						return
					}
					own := func() completed {
						line, all := term.complete(c.alias, c.typed)
						return completed{line, all}
					}
					compareAnswers(t, sh, c.typed, native[i], completed{line, all}, own)
					t.Logf("%d candidates, %v", len(all), took.Round(time.Millisecond))
				})
			}
		})
	}
}

// normalized returns the candidates without what is only a matter of form: a
// value alone or with the --flag= before it, the slash after a directory, an
// escaped character. Hidden files are offered once a dot is typed.
func normalized(candidates []string, typed string) []string {
	word := typed[strings.LastIndexByte(typed, ' ')+1:]
	flag, _, hasValue := strings.Cut(word, "=")
	var out []string
	for _, s := range candidates {
		if hasValue {
			s = strings.TrimPrefix(s, flag+"=")
		}
		s = strings.TrimSuffix(strings.ReplaceAll(s, `\`, ""), "/")
		if s != "" && (s[0] != '.' || strings.HasPrefix(word, ".")) {
			out = append(out, s)
		}
	}
	if len(out) == 1 && out[0] == word {
		return nil // the word as typed: nothing was found
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// completed is what Tab gives
type completed struct {
	line string
	all  []string
}

// compareAnswers fails when dirvana got less than the tool's own completion.
// Zsh and fish have theirs for many commands, which dirvana leaves in charge:
// what the command itself gives there, asked with own, is right as well.
func compareAnswers(t *testing.T, sh, typed string, want, got completed, own func() completed) {
	t.Helper()
	wanted, offered := normalized(want.all, typed), normalized(got.all, typed)
	same := slices.Equal(wanted, offered)
	if sh == "bash" || same {
		assert.Equal(t, want.line, got.line, "what Tab leaves on the line")
	}
	// The other shells have completions of their own, which can
	// know more than that of the tool for bash
	missing := slices.ContainsFunc(wanted, func(s string) bool { return !slices.Contains(offered, s) })
	if missing && sh != "bash" {
		itself := normalized(own().all, typed)
		missing = !slices.Equal(offered, itself)
		t.Logf("the command itself: %.300q", itself)
	}
	if missing || sh == "bash" && !same {
		assert.Fail(t, "other candidates", "native %d: %.300q\ndirvana %d: %.300q", len(want.all), want.all, len(got.all), got.all)
	}
}
