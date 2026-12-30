package shell

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/NikitaCOEUR/dirvana/internal/config"
)

func TestRefusesVariable(t *testing.T) {
	for _, tt := range []struct {
		shell, name, value string
		variable, refused  bool
	}{
		{Bash, "UID", "1", true, false},
		{Bash, "PROMPT_COMMAND", "x", true, false},
		{"sh", "PS1", "x", true, false}, // bash code is generated for it
		{Zsh, "path", "/x", true, false},
		{Zsh, "RPROMPT", "x", true, false},
		{Zsh, "PROMPT_COMMAND", "x", false, false},
		{Fish, "status", "1", true, false},
		{Fish, "PS1", "x", false, false},
		{Bash, "RANDOM", "42", false, false},
		{Bash, "RANDOM", "x[$(cmd)]", false, true},
		{Bash, "RANDOM", "1\nx[$(cmd)]", false, true},
		{Bash, "OPTIND", "", false, true},
		{Bash, "HISTSIZE", "x", false, false},
		{Zsh, "HISTSIZE", "x", false, true},
		{Zsh, "SHLVL", "-1", false, false},
		{Fish, "RANDOM", "x", false, false},
		{Bash, "PATH", "/x", false, false},
	} {
		assert.Equal(t, tt.variable, RefusesVariable(tt.shell, tt.name), "%s %s", tt.shell, tt.name)
		assert.Equal(t, tt.refused, RefusesValue(tt.shell, tt.name, tt.value), "%s %s=%q", tt.shell, tt.name, tt.value)
	}
}

func TestRefuses(t *testing.T) {
	for _, tt := range []struct {
		shell, name string
		refused     bool
	}{
		{Zsh, "chpwd", true},
		{Zsh, "TRAPINT", true},
		{Bash, "command_not_found_handle", true},
		{Bash, "_git", true},
		{Fish, "_git", true},
		{Fish, "fish_prompt", true},
		{Bash, "fish_prompt", false},
		{Fish, "chpwd", false},
		{Zsh, "k", false},
	} {
		assert.Equal(t, tt.refused, Refuses(tt.shell, tt.name), "%s %s", tt.shell, tt.name)
	}
}

func TestState_Usable(t *testing.T) {
	number, evil, text := "2", "x[$(cmd)]", "x"
	got := State{
		Aliases:   []string{"k", "x; cmd"},
		Functions: []string{"$(cmd)", "f"},
		Env: map[string]*string{
			"A": &text, "GONE": nil, "x; cmd": &text, "UID": &text, "RANDOM": &evil, "OPTIND": &number,
		},
		Lists: map[string][]string{"PATH": {"/x"}, "x; cmd": {"/x"}, "UID": {"/x"}, "RANDOM": {"/x"}},
	}.Usable(Bash)
	assert.Equal(t, State{
		Aliases:   []string{"k"},
		Functions: []string{"f"},
		// What the shell would work out is unset rather than given back
		Env:   map[string]*string{"A": &text, "GONE": nil, "RANDOM": nil, "OPTIND": &number},
		Lists: map[string][]string{"PATH": {"/x"}},
	}, got)
}

func TestUserEnv(t *testing.T) {
	mine := "/mine"
	state := State{Env: map[string]*string{"XDG_DATA_HOME": &mine, "XDG_CACHE_HOME": nil}, Lists: map[string][]string{"PATH": {"/p/bin"}}}
	for name, value := range map[string]string{
		"XDG_DATA_HOME": "/p", "XDG_CACHE_HOME": "/p", "PATH": "/p/bin:/usr/bin", "OTHER": "as is",
	} {
		t.Setenv(name, value)
	}

	t.Setenv(StateVar, state.Value())
	for name, value := range map[string]string{
		"XDG_DATA_HOME": mine, "XDG_CACHE_HOME": "", "PATH": "/usr/bin", "OTHER": "as is",
	} {
		assert.Equal(t, value, UserEnv(name), name)
	}
	assert.Equal(t, mine, config.UserEnv("XDG_DATA_HOME"), "config finds its files the same way")

	t.Setenv(StateVar, "unreadable")
	assert.Equal(t, "/p", UserEnv("XDG_DATA_HOME"))
}
