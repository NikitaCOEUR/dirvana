package shell

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResetEnv(t *testing.T) {
	origin := "/user"
	state := State{Env: map[string]*string{"DV_PATH": &origin, "DV_NEW": nil, "DV_VENV": &origin, "DV_OWN": &origin, "DV_PLAIN": &origin}}
	for name, value := range map[string]string{
		"DV_PATH": "/proj:/user", givenPrefix + "DV_PATH": "/proj:/user",
		"DV_NEW": "/proj:", givenPrefix + "DV_NEW": "/proj:",
		// Changed by the user since dirvana set it
		"DV_VENV": "/venv:/proj:/user", givenPrefix + "DV_VENV": "/proj:/user",
		"DV_OWN": "/mine", givenPrefix + "DV_OWN": "/proj:/user",
		"DV_PLAIN": "value",
	} {
		t.Setenv(name, value)
	}

	// Undone, or limited to some, the others are as they were
	_, reset, undo := state.ResetEnv("DV_VENV")
	assert.Equal(t, []string{"DV_VENV"}, reset)
	assert.Equal(t, "/venv:/user", os.Getenv("DV_VENV"))
	assert.Equal(t, "/proj:/user", os.Getenv("DV_PATH"))
	undo()
	assert.Equal(t, "/venv:/proj:/user", os.Getenv("DV_VENV"))

	next, reset, _ := state.ResetEnv()
	assert.Equal(t, []string{"DV_NEW", "DV_OWN", "DV_PATH", "DV_PLAIN", "DV_VENV"}, reset)
	assert.Equal(t, "/user", os.Getenv("DV_PATH"))
	_, set := os.LookupEnv("DV_NEW")
	assert.False(t, set)
	assert.Equal(t, "/venv:/user", os.Getenv("DV_VENV"))
	assert.Equal(t, "/mine", os.Getenv("DV_OWN"))
	assert.Equal(t, "/venv:/user", *next.Env["DV_VENV"], "what leaving goes back to")
	assert.Equal(t, "/user", *state.Env["DV_VENV"], "the state given is left alone")
	assert.Equal(t, "/user", os.Getenv("DV_PLAIN"), "nothing dirvana set is read by the next config")

	// The session gets the same, and forgets every recorded value
	for _, sh := range []string{Bash, Zsh, Fish} {
		t.Run(sh, func(t *testing.T) {
			code := GenerateEnvReset(next, reset, sh)
			assert.Contains(t, code, exportLine(sh, "DV_PATH", "/user")+"\n")
			for _, name := range []string{"DV_NEW", givenPrefix + "DV_PATH", givenPrefix + "DV_NEW", givenPrefix + "DV_VENV"} {
				assert.Contains(t, code, unsetLine(sh, name)+"\n")
			}
			assert.Contains(t, code, exportLine(sh, "DV_PLAIN", "/user")+"\n")
			assert.NotContains(t, code, givenPrefix+"DV_PLAIN")
			assert.Contains(t, code, exportLine(sh, "DV_VENV", "/venv:/user")+"\n")
		})
	}
}

func TestWithoutGiven(t *testing.T) {
	origin := "/venv:/usr/bin"
	for name, tt := range map[string]struct{ given, current, want string }{
		"put in front of":           {"/x:" + origin, "/new:/x:" + origin, "/new:" + origin},
		"deactivated":               {"/x:" + origin, "/x:/usr/bin", "/usr/bin"},
		"deactivated, then changed": {"/x:" + origin, "/new:/x:/usr/bin", "/new:/usr/bin"},
		"appended, deactivated":     {origin + ":/x", "/usr/bin:/x", "/usr/bin"},
		"appended, then changed":    {origin + ":/x", "/usr/bin:/x:/new", "/usr/bin:/new"},
		"both sides":                {"/x:" + origin + ":/y", "/x:/usr/bin:/y", "/usr/bin"},
		"only looks like it":        {"/x:" + origin, "/a/x:/usr/bin", "/a/x:/usr/bin"},
		"only starts like it":       {origin + ":/x", "/usr/bin:/xy", "/usr/bin:/xy"},
		"inside another entry":      {"/a:" + origin, "/home/a:" + origin, "/home/a:" + origin},
		"after a lookalike":         {"/a:" + origin, "/home/a:/a:" + origin, "/home/a:" + origin},
		"longer than given":         {"/x:" + origin, "/x:" + origin + "64", origin + "64"},
		"replaced":                  {"/x:" + origin, "/mine", "/mine"},
		"in front twice":            {"/x:" + origin, "/x:/x:" + origin, "/x:" + origin},
		"not built from it":         {"/other", "/usr/bin", "/usr/bin"},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.want, *withoutGiven(&tt.current, tt.given, &origin))
		})
	}
	// What was added may itself end like the original value
	bin, current := "/bin", "/proj/bin:/sbin"
	assert.Equal(t, "/sbin", *withoutGiven(&current, "/proj/bin:/bin", &bin))
	// Not only paths
	flags, current := "-O2", "-g -Wall -O2 -v"
	assert.Equal(t, "-g -O2 -v", *withoutGiven(&current, "-Wall -O2", &flags))

	// Without an original value, or one that was dropped, nothing tells the
	// separator
	for current, want := range map[string]string{
		"/x/ab:/x/a": "/x/ab:", "/x/a": "", "/home/x/a:/b": "/home/x/a:/b", "/x/a /b": " /b",
	} {
		assert.Equal(t, want, *withoutGiven(&current, "/x/a", nil), current)
	}
	usr, current := "/usr/bin", "/home/x:/usr/bin"
	assert.Equal(t, current, *withoutGiven(&current, "/x", &usr))

	assert.Nil(t, withoutGiven(nil, "/x:", nil))
	// Nothing to tell what was added by when there was nothing before
	current = "/mine"
	assert.Equal(t, current, *withoutGiven(&current, "/x:", nil))
}

func TestGenerate_RecordsSelfReferencingValues(t *testing.T) {
	for sh, want := range map[string]string{
		Bash: `export DIRVANA_GIVEN_DV_PATH="$DV_PATH"`,
		Fish: `set -gx DIRVANA_GIVEN_DV_PATH "$DV_PATH"`,
	} {
		g := &Generator{Shell: sh}
		g.WithSelfReferencing(map[string]bool{"DV_PATH": true})
		require.Equal(t, []string{want}, g.recordGiven("DV_PATH"))
		assert.Empty(t, g.recordGiven("DV_OTHER"))
	}
}

// The value a command gave is recorded with it, for the next export to tell
// it from what the user adds in the meantime
func TestGenerateShellEnv_RecordsWhatTheCommandGave(t *testing.T) {
	for _, sh := range []string{Bash, Zsh, Fish} {
		t.Run(sh, func(t *testing.T) {
			g := NewGenerator().WithShell(sh).WithSelfReferencing(map[string]bool{"DV_PATH": true})
			code := g.GenerateShellEnv(map[string]string{"DV_PATH": "echo /x:/user", "DV_OTHER": "echo a"})
			out, errOut := runGenerated(t, sh, "", code, "env | grep '^D[IRVANA_GE]*DV_\\|^DV_' | sort")
			assert.Equal(t, "DIRVANA_GIVEN_DV_PATH=/x:/user\nDV_OTHER=a\nDV_PATH=/x:/user\n", out, errOut)
		})
	}
}
