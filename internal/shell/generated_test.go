package shell

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A user alias of the same name must not break loading: oh-my-zsh defines
// gst, most distributions define ll. The generated definitions replace them.
func TestGenerated_ReplacesUserAliases(t *testing.T) {
	aliases := map[string]config.AliasConfig{"gst": {Command: "git status"}}
	functions := map[string]string{"ll": "echo dirvana-ll"}
	userAliases := map[string]string{
		Bash: "alias gst='echo user-gst'\nalias ll='echo user-ll'",
		Zsh:  "alias gst='echo user-gst'\nalias ll='echo user-ll'",
		Fish: "alias gst 'echo user-gst'\nalias ll 'echo user-ll'",
	}

	for _, sh := range []string{Bash, Zsh, Fish} {
		t.Run(sh, func(t *testing.T) {
			code := NewGenerator().WithShell(sh).Generate(aliases, functions, nil, nil, testCompletionMap(aliases))
			stdout, stderr := runGenerated(t, sh, userAliases[sh], code, "gst x\nll")
			assert.Empty(t, stderr)
			assert.Equal(t, "dirvana exec gst x\ndirvana exec ll\n", stdout)
		})
	}
}

// zsh has no complete builtin: each call went through
// command_not_found_handler, which distributions hook to a slow lookup.
func TestGenerated_ZshCallsNoMissingCommand(t *testing.T) {
	aliases := map[string]config.AliasConfig{"k": {Command: "kubectl"}, "noop": {Command: "true", NoCompletion: true}}
	code := NewGenerator().WithShell(Zsh).Generate(aliases, nil, nil, nil, testCompletionMap(aliases))
	setup := `command_not_found_handler() { echo "not found: $1"; return 127; }`
	stdout, stderr := runGenerated(t, Zsh, setup, code, "k")
	assert.Empty(t, stderr)
	assert.Equal(t, "dirvana exec k\n", stdout)
}

// Values reach the shell verbatim. Fish single quotes treat \\ and \' as
// escapes, so a trailing backslash used to leave the quote open and fail the
// whole file.
func TestGenerated_StaticEnvVerbatim(t *testing.T) {
	staticEnv := map[string]string{
		"P1": `C:\`,
		"P2": `a\\b`,
		"P3": "it's",
		"P4": "$HOME",
	}
	for _, sh := range []string{Bash, Zsh, Fish} {
		t.Run(sh, func(t *testing.T) {
			code := NewGenerator().WithShell(sh).Generate(nil, nil, staticEnv, nil, nil)
			stdout, stderr := runGenerated(t, sh, "", code, `printf '[%s]\n' "$P1" "$P2" "$P3" "$P4"`)
			assert.Empty(t, stderr)
			assert.Equal(t, "[C:\\]\n[a\\\\b]\n[it's]\n[$HOME]\n", stdout)
		})
	}
}

// A dynamic value keeps its newlines in every shell; fish used to split it
// into a list, one element per line.
func TestGenerated_ShellEnvMultiline(t *testing.T) {
	shellEnv := map[string]string{"ML": `printf 'a\nb\n'`, "SEQ": "echo a && echo b"}
	for _, sh := range []string{Bash, Zsh, Fish} {
		t.Run(sh, func(t *testing.T) {
			code := NewGenerator().WithShell(sh).Generate(nil, nil, nil, shellEnv, nil)
			stdout, stderr := runGenerated(t, sh, "", code, `printf '[%s]\n' "$ML" "$SEQ"`)
			assert.Empty(t, stderr)
			assert.Equal(t, "[a\nb]\n[a\nb]\n", stdout)
		})
	}
}

// A completion command whose first word is not a command name (a subshell,
// a quoted path with a space) has no native completion to delegate to, and
// inserting it raw broke the syntax of the whole generated code.
func TestGenerated_CompletionCommandNotAName(t *testing.T) {
	aliases := map[string]config.AliasConfig{
		"mk":  {Command: "(cd sub && make)"},
		"app": {Command: `"/opt/My App/tool" x`},
	}
	for _, sh := range []string{Bash, Zsh, Fish} {
		t.Run(sh, func(t *testing.T) {
			code := NewGenerator().WithShell(sh).Generate(aliases, nil, nil, nil, testCompletionMap(aliases))
			stdout, stderr := runGenerated(t, sh, "", code, "mk\napp y")
			assert.Empty(t, stderr)
			assert.Equal(t, "dirvana exec mk\ndirvana exec app y\n", stdout)
		})
	}
}

func TestNativeCommand_OnlyPlainWords(t *testing.T) {
	assert.Equal(t, "kubectl get pods", nativeCommand("kubectl get pods"))
	assert.Equal(t, "./deploy.sh prod", nativeCommand("./deploy.sh prod"))
	assert.Equal(t, "", nativeCommand("(cd sub && make)"))
	assert.Equal(t, "", nativeCommand(`"/opt/My App/tool" x`))
	assert.Equal(t, "", nativeCommand("$EDITOR file"))
}

// With no shell identified, the generator writes bash: completion code for
// every shell at once is valid in none of them.
func TestGenerated_UnknownShellLoadsInBash(t *testing.T) {
	aliases := map[string]config.AliasConfig{"k": {Command: "kubectl"}}
	code := NewGenerator().Generate(aliases, map[string]string{"f": "echo f"}, nil, nil, testCompletionMap(aliases))
	stdout, stderr := runGenerated(t, Bash, "", code, "k get\nf\ncomplete -p k")
	assert.Empty(t, stderr)
	// nosort only exists from bash 4.4; the bash 3.2 of macOS registers
	// the completion without it
	assert.Regexp(t, `^dirvana exec k get\ndirvana exec f\ncomplete (-o nosort )?-F __dirvana_complete k\n$`, stdout)
}

// The generated code calls back the dirvana that produced it, the one the
// hook runs, even off $PATH and under a path that needs quoting
func TestGenerated_CallsBackItsOwnBinary(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My Tools")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	bin := filepath.Join(dir, "dirvana")
	require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\necho \"own $*\"\n"), 0o755))

	aliases := map[string]config.AliasConfig{"k": {Command: "kubectl"}}
	checks := map[string]string{
		Bash: "k get\necho \"$__dirvana_bin\"",
		Zsh:  "k get\necho \"$__dirvana_bin\"",
		Fish: "k get\necho $__dirvana_bin",
	}
	for _, sh := range []string{Bash, Zsh, Fish} {
		t.Run(sh, func(t *testing.T) {
			code := NewGenerator().WithShell(sh).WithBinary(bin).Generate(aliases, nil, nil, nil, testCompletionMap(aliases))
			stdout, stderr := runGenerated(t, sh, "", code, checks[sh])
			assert.Empty(t, stderr)
			assert.Equal(t, "own exec k get\n"+bin+"\n", stdout)
		})
	}
}

// A comment ending a sh: command must not swallow the end of the substitution
func TestGenerated_ShellEnvTrailingComment(t *testing.T) {
	shellEnv := map[string]string{"C": "echo value # why"}
	for _, sh := range []string{Bash, Zsh, Fish} {
		t.Run(sh, func(t *testing.T) {
			code := NewGenerator().WithShell(sh).Generate(nil, nil, nil, shellEnv, nil)
			stdout, stderr := runGenerated(t, sh, "", code, `printf '[%s]\n' "$C"`)
			assert.Empty(t, stderr)
			assert.Equal(t, "[value]\n", stdout)
		})
	}
}

// Suggestions are not file patterns
func TestGenerated_BashCompletionDoesNotGlob(t *testing.T) {
	aliases := map[string]config.AliasConfig{"k": {Command: "kubectl"}}
	code := NewGenerator().WithShell(Bash).Generate(aliases, nil, nil, nil, testCompletionMap(aliases))
	stdout, _ := runGenerated(t, Bash, "", code, `dirvana() { printf '%s\n' '*' 'a b'; }
COMP_WORDS=(k "") COMP_CWORD=1 COMP_LINE="k " COMP_POINT=2
__dirvana_complete
printf '[%s]\n' "${COMPREPLY[@]}"`)
	assert.Equal(t, "[*]\n[a b]\n", stdout)
}

// Bash cuts words at : = and @, with or without the bash-completion package
func TestGenerated_BashCompletionJoinsWords(t *testing.T) {
	aliases := map[string]config.AliasConfig{"k": {Command: "kubectl"}}
	code := NewGenerator().WithShell(Bash).Generate(aliases, nil, nil, nil, testCompletionMap(aliases))
	for _, tt := range []struct{ words, line, point, want string }{
		{`k ""`, "k ", "", "[k][] kept="},
		{`k docs : bu`, "k docs:bu", "", "[k][docs:bu] kept=docs:"},
		{`k docs :`, "k docs:", "", "[k][docs:] kept=docs:"},
		{`k docs : ""`, "k docs: ", "", "[k][docs:][] kept="},
		{`k --out = js`, "k  --out=js", "", "[k][--out=js] kept=--out="},
		{`k a = = b`, "k a = =b", "", "[k][a][=][=b] kept=="},
		{`k me @ ho`, "k me@ho", "", "[k][me@ho] kept=me"},
		{`k a : bcd e`, "k a:bcd e", "5", "[k][a:b] kept=a:"},
		{`k '"a:b'`, `k "a:b`, "", `[k]["a:b] kept=`},
		{`k a : b c`, "k a:b c", "", "[k][a:b][c] kept="},
	} {
		point := tt.point
		if point == "" {
			point = "${#COMP_LINE}"
		}
		cword := "$((${#COMP_WORDS[@]} - 1))"
		if tt.point != "" {
			cword = "3"
		}
		stdout, stderr := runGenerated(t, Bash, "", code, "set -u\nCOMP_WORDS=("+tt.words+") COMP_LINE='"+tt.line+"'\n"+
			"COMP_POINT="+point+" COMP_CWORD="+cword+"\nwords=()\n__dirvana_words\n"+
			`printf '[%s]' "${words[@]}"; echo " kept=$kept"`)
		assert.Empty(t, stderr)
		assert.Equal(t, tt.want+"\n", stdout, tt.line)
	}
}

// The hook runs first in PROMPT_COMMAND: what follows must still see the
// status of the user's command.
func TestHook_BashKeepsExitStatus(t *testing.T) {
	code, err := GenerateHookCode(Bash, "dirvana")
	require.NoError(t, err)
	stdout, _ := runGenerated(t, Bash, "", code, "(exit 3)\n__dirvana_hook\necho $?")
	assert.Equal(t, "3\n", stdout)
}

// fish keeps some names for itself, with an error on every load
func TestGenerated_LeavesOutWhatFishRefuses(t *testing.T) {
	aliases := map[string]config.AliasConfig{"test": {Command: "x"}, "k": {Command: "x"}}
	code := NewGenerator().WithShell(Fish).Generate(aliases, map[string]string{"read": "x", "f": "x"}, nil, nil, testCompletionMap(aliases))
	stdout, stderr := runGenerated(t, Fish, "", code, "k; f; test a = a; and echo test is a test")
	assert.Empty(t, stderr)
	assert.Equal(t, "dirvana exec k\ndirvana exec f\ntest is a test\n", stdout)
	assert.Contains(t, NewGenerator().WithShell(Bash).Generate(aliases, nil, nil, nil, nil), "alias test=")
}

// The list is what this fish refuses, no more and no less
func TestFishReserved(t *testing.T) {
	bin, err := exec.LookPath(Fish)
	if err != nil {
		t.Skip("fish is not installed")
	}
	for _, name := range append(slices.Clone(fishReserved), builtins...) {
		out, _ := exec.Command(bin, "--no-config", "-c", "function "+name+"; end").CombinedOutput()
		assert.Equal(t, strings.Contains(string(out), "reserved"), slices.Contains(fishReserved, name), name)
	}
}

// Without an answer from dirvana, fish offers files as for any command, and
// loading again does not add rules
func TestGenerated_FishCompletion(t *testing.T) {
	aliases := map[string]config.AliasConfig{"k": {Command: "nosuchtool"}}
	code := NewGenerator().WithShell(Fish).Generate(aliases, nil, nil, nil, testCompletionMap(aliases))
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "zed"), nil, 0o600))
	bin := filepath.Join(dir, "asked")
	require.NoError(t, os.WriteFile(bin, []byte("#!/bin/sh\necho x >>\"$0.log\"\n"+
		"case $4 in z) ;; *) printf 'get\\tRead\\n' ;; esac\n"), 0o755))
	stdout, stderr := runGenerated(t, Fish, "", code, "cd "+dir+"\nset -g __dirvana_bin "+bin+"\n"+code+`
complete -C"k z"
echo =
complete -C"k "
echo =
count <asked.log
complete -c k | string match '*answers*' | count`)
	assert.Empty(t, stderr)
	assert.Equal(t, "zed\n=\nget\tRead\n=\n2\n1\n", stdout)
}

// The value of a command is not expanded, whatever the options say
func TestGenerated_ZshGlobSubst(t *testing.T) {
	code := NewGenerator().WithShell(Zsh).Generate(nil, nil, nil, map[string]string{"V": "echo '=nosuch \"q\" *'"}, nil)
	stdout, stderr := runGenerated(t, Zsh, "", "setopt glob_subst\n"+code, `print -r -- "$V"`)
	assert.Empty(t, stderr)
	assert.Equal(t, "=nosuch \"q\" *\n", stdout)
}

func TestZsh_WrappersKnowTheirNameWhateverTheOptions(t *testing.T) {
	code := strings.Join(NewGenerator().WithShell(Zsh).Wrappers([]string{"one", "two"}), "\n")
	for _, options := range []string{"", "setopt ksh_arrays", "setopt no_function_argzero", "setopt no_multi_func_def", "IFS=o"} {
		script := options + "\ndirvana() { print -r -- \"$@\"; }\n" + code + "\ntwo x\nouter() { one y; }; outer"
		out, err := exec.Command("zsh", "-f", "-c", script).CombinedOutput()
		if errors.Is(err, exec.ErrNotFound) {
			t.Skip("zsh is not installed")
		}
		require.NoError(t, err, string(out))
		assert.Equal(t, "exec two x\nexec one y\n", string(out), options)
	}
}

// Sourcing the hook succeeds, or a new shell shows a failure and set -e ends
// it, and leaves nothing in the environment that calls the hook
func TestHook_BashSourced(t *testing.T) {
	code, err := GenerateHookCode(Bash, "dirvana")
	require.NoError(t, err)
	stdout, stderr := runGenerated(t, Bash, "", "set -e\nunset DIRVANA_STATE\nexport PROMPT_COMMAND=mine\n"+code,
		`echo "$? $PROMPT_COMMAND"; bash --norc -c 'echo "${PROMPT_COMMAND-none}"'`)
	assert.Empty(t, stderr)
	assert.Equal(t, "0 __dirvana_hook;mine\nnone\n", stdout)
}

// Zsh stops the code at a change to a read-only variable: the rest must load
// all the same, and unload later
func TestGenerated_ZshReadOnlyVariable(t *testing.T) {
	given := State{Env: map[string]*string{"LAST": nil, "PPID": nil, "RO": nil}, recorded: true}
	env := map[string]string{"LAST": "x", "PPID": "1", "RO": "2"}
	load := NewGenerator().WithShell(Zsh).Generate(nil, nil, env, map[string]string{"RO": "echo 3", "SH": "echo s"}, nil)
	leave := GenerateCleanupCode(given, State{}, Zsh)
	for _, option := range []string{"err_exit", "no_unset", "ksh_arrays"} {
		stdout, stderr := runGenerated(t, Zsh, "", "setopt "+option+"\nRO=user; typeset -r RO\n"+load,
			`echo "$LAST $RO $SH"`+"\n"+leave+`echo "${LAST-gone} $RO"`)
		assert.Equal(t, "x user s\ngone user\n", stdout, option)
		assert.Contains(t, stderr, "variable PPID not set: it is read-only", option)
		assert.NotContains(t, stderr, "read-only variable", option)
	}
}

// "complete -r" without a name removes every completion the user has
func TestGenerated_KeepsTheUsersCompletionsWithoutAnyAlias(t *testing.T) {
	code := NewGenerator().WithShell(Bash).Generate(map[string]config.AliasConfig{"cd": {Command: "x"}}, nil, nil, nil, nil)
	out, errOut := runGenerated(t, Bash, "complete -W 'a b' mine", code, "complete -p mine")
	assert.Equal(t, "complete -W 'a b' mine\n", out, errOut)
}
