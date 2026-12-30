package shell

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTakeBackLists(t *testing.T) {
	tests := []struct {
		name, current string
		entries       []string
		want, code    string
	}{
		{"ours in front", "/a:/b:/user", []string{"/a", "/b"}, "/user", "export L='/user'\n"},
		{"moved back by a startup file", "/user:/a", []string{"/a"}, "/user", "export L='/user'\n"},
		{"the user has it too", "/a:/user:/a", []string{"/a"}, "/user:/a", "export L='/user:/a'\n"},
		{"an entry it is part of", "/home/a:/x", []string{"/a"}, "/home/a:/x", ""},
		{"an empty entry of the user", "/a::/x", []string{"/a"}, ":/x", "export L=':/x'\n"},
		{"nothing left", "/a", []string{"/a"}, "", "unset L\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("L", tt.current)
			code, undo := State{}.WithLists(map[string][]string{"L": tt.entries}).TakeBackLists(Bash)
			assert.Equal(t, tt.code, code)
			assert.Equal(t, tt.want, os.Getenv("L"), "templates read it from this process")
			undo()
			assert.Equal(t, tt.current, os.Getenv("L"))
		})
	}
}

func TestTakeBackLists_VariableGone(t *testing.T) {
	code, undo := State{Lists: map[string][]string{"DV_TEST_GONE": {"/a"}}}.TakeBackLists(Bash)
	undo()
	assert.Empty(t, code)
	_, set := os.LookupEnv("DV_TEST_GONE")
	assert.False(t, set)
}

func TestGenerateLists(t *testing.T) {
	t.Setenv("L", "/user")
	t.Setenv("REPLACED", "/ours")
	origin := "/before"
	prev := State{Env: map[string]*string{"REPLACED": &origin, "ADDED": nil}}
	lists := map[string][]string{"L": {"/a", "/b"}, "DV_TEST_UNSET": {"/a"}, "REPLACED": {"/a"}, "ADDED": {"/a"}}
	assert.Equal(t, "export ADDED='/a'\nexport DV_TEST_UNSET='/a'\nexport L='/a:/b:/user'\nexport REPLACED='/a:/before'\n",
		GenerateLists(prev, lists, Bash))
	assert.Equal(t, "set -gx L '/a:/user'\n", GenerateLists(State{}, map[string][]string{"L": {"/a"}}, Fish))
}

func TestState_KeepsLists(t *testing.T) {
	state := State{}.WithLists(map[string][]string{"L": {"/a b", "/é"}})
	assert.False(t, state.Empty())
	back, err := ParseState(state.Value())
	require.NoError(t, err)
	assert.Equal(t, state.Lists, back.Lists)
}

func TestGenerate_EntriesInFrontOfACommand(t *testing.T) {
	for _, sh := range []string{Bash, Zsh, Fish} {
		t.Run(sh, func(t *testing.T) {
			code := NewGenerator().WithShell(sh).WithShPrefixes(map[string]string{"L": "/it's:"}).
				Generate(nil, nil, nil, map[string]string{"L": "echo /sh"}, nil)
			out, errOut := runGenerated(t, sh, "", code, `echo "$L"`)
			assert.Equal(t, "/it's:/sh\n", out, errOut)
		})
	}
}
