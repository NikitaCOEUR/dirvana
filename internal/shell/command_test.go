package shell

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseCommand(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	t.Setenv("NS", "web")
	for line, want := range map[string]struct{ env, words []string }{
		"kubectl":                       {nil, []string{"kubectl"}},
		"git  checkout\t-b":             {nil, []string{"git", "checkout", "-b"}},
		"KUBECONFIG=~/k kubectl get":    {[]string{"KUBECONFIG=/home/me/k"}, []string{"kubectl", "get"}},
		`A='x y' B="z" env C=1 kubectl`: {[]string{"A=x y", "B=z", "C=1"}, []string{"kubectl"}},
		"kubectl -n $NS":                {nil, []string{"kubectl", "-n", "web"}},
		`kubectl -n "${NS}-1" '$NS'`:    {nil, []string{"kubectl", "-n", "web-1", "$NS"}},
		`"/opt/My App/tool" x\ y ''`:    {nil, []string{"/opt/My App/tool", "x y", ""}},
		"~/bin/tool ~":                  {nil, []string{"/home/me/bin/tool", "/home/me"}},
		"cd sub && make":                {nil, []string{"make"}},
		"make build;":                   {nil, []string{"make", "build"}},
		"cat x | jq .a":                 {nil, []string{"jq", ".a"}},
		"sudo noglob docker":            {nil, []string{"docker"}},
		"sudo -u me docker":             {nil, []string{"sudo", "-u", "me", "docker"}},
		"sudo":                          {nil, []string{"sudo"}},
		`echo "a \"b\" \n"`:             {nil, []string{"echo", `a "b" \n`}},
		"echo $ ${} ${NS":               {nil, []string{"echo", "$", "${}", "${NS"}},
		"":                              {},
		"A=1":                           {},
		"kubectl get $(cat ns)":         {},
		"kubectl `cat ns`":              {},
		"(cd sub && make)":              {},
		"make > log":                    {},
		"make 2>&1":                     {},
		"echo 'a":                       {},
		"echo \\":                       {},
	} {
		env, words := ParseCommand(line)
		assert.Equal(t, want.env, env, line)
		assert.Equal(t, want.words, words, line)
	}
}

func FuzzParseCommand(f *testing.F) {
	for _, line := range []string{"git checkout", `A=1 "b c" $D ${E}`, "a && b | c", "\\", "'", "$", "${"} {
		f.Add(line)
	}
	f.Fuzz(func(t *testing.T, line string) {
		if _, words := ParseCommand(line); words != nil && len(words) == 0 {
			t.Error("no word, which is not said by nil")
		}
	})
}

// What the user had for a command of the name of an alias comes back
func TestGenerated_GivesCompletionsBack(t *testing.T) {
	aliases := []string{"git", "x"}
	cleanup := GenerateCleanupCode(State{Aliases: aliases, recorded: true}, State{recorded: true}, Bash)
	load := strings.Join(NewCompletionGenerator(Bash).GenerateCompletionFunction(map[string]string{"git": "git status"}, "x"), "\n") + "\n"
	out, errOut := runGenerated(t, Bash, "complete -W 'a b' git; complete -W c x", load+load, "complete -p git; complete -p x 2>/dev/null || echo none\n"+cleanup+"complete -p git x")
	assert.Empty(t, errOut)
	assert.Regexp(t, "^complete .*__dirvana_complete git\nnone\ncomplete -W 'a b' git\ncomplete -W 'c' x\n$", out)

	cleanup = GenerateCleanupCode(State{Aliases: aliases, recorded: true}, State{recorded: true}, Zsh)
	load = strings.Join(NewCompletionGenerator(Zsh).GenerateCompletionFunction(map[string]string{"git": "git status", "x": "nothing-known"}), "\n") + "\n"
	out, errOut = runGenerated(t, Zsh, "autoload -Uz compinit; compinit -u -D; was=$_comps[git]", load+load, `echo $_comps[git] $_comps[x]`+"\n"+cleanup+`[[ $_comps[git] == $was ]] && echo back "[${_comps[x]-}]"`)
	assert.Empty(t, errOut)
	assert.Equal(t, "__dirvana_complete_native __dirvana_complete_zsh\nback []\n", out)
}

// An alias another project gives another command to only completes as that one
func TestGenerated_FishFollowsTheAliasOfTheProject(t *testing.T) {
	load := func(cmd string) string {
		return strings.Join(NewCompletionGenerator(Fish).GenerateCompletionFunction(map[string]string{"zz-gco": cmd}), "\n") + "\n"
	}
	first, second := load("git checkout"), load("git switch")
	out, errOut := runGenerated(t, Fish, "", first+second, "complete -c zz-gco | string match -r 'wraps.*'\n"+first+"complete -c zz-gco | string match -r 'wraps.*'")
	assert.Empty(t, errOut)
	assert.Equal(t, "wraps 'git switch'\nwraps 'git checkout'\n", out)
}
