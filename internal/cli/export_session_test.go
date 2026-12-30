package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/NikitaCOEUR/dirvana/internal/shell"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stateLine finds where generated bash code records the session state
var stateLine = regexp.MustCompile("(?m)^export " + shell.StateVar + "=(.*)$")

// shellSession stands for one interactive shell running the hook. It carries
// what such a shell carries from one export to the next: the directory it
// left, which the hook passes along, and the state the previous export
// recorded in its environment.
type shellSession struct {
	env   *testEnv
	prev  string
	state string
}

func newShellSession(t *testing.T, env *testEnv) *shellSession {
	t.Helper()
	// The assertions read bash code, whatever shell runs the tests
	t.Setenv("DIRVANA_SHELL", shell.Bash)
	return &shellSession{env: env}
}

// cd enters dir and runs the export the hook would run there, returning
// the code it printed
func (s *shellSession) cd(t *testing.T, dir string) string {
	t.Helper()
	chdir(t, dir)
	t.Setenv(shell.StateVar, s.state)
	out := captureStdout(t, func() {
		require.NoError(t, Export(s.env.exportParams(s.prev)))
	})

	var err error
	s.prev, err = os.Getwd()
	require.NoError(t, err)
	if m := stateLine.FindStringSubmatch(out); m != nil {
		s.state = shell.UnquoteWord(shell.Bash, m[1])
	} else if strings.Contains(out, "unset "+shell.StateVar) {
		s.state = ""
	}
	return out
}

func TestExport_CleansUpWhatWasDefinedNotWhatTheFileSaysNow(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases:\n  xold: echo old\n  xkeep: echo keep\nenv:\n  AWS_PROFILE: project\n")
	env.allow(t)
	project, err := os.Getwd()
	require.NoError(t, err)
	sub := filepath.Join(project, "sub")
	require.NoError(t, os.Mkdir(sub, 0o755))

	session := newShellSession(t, env)
	session.cd(t, project)

	// The alias and the variable leave the file while the shell still has
	// them: the next export, in a subdirectory, removes them
	env.writeConfig(t, "aliases:\n  xkeep: echo keep\n")
	out := session.cd(t, sub)
	assert.Contains(t, unaliased(out), "xold", "an alias removed from the file must still be removed from the shell")
	assert.Contains(t, out, "unset AWS_PROFILE")
	assert.NotContains(t, unaliased(out), "xkeep")

	out = session.cd(t, env.Root)
	assert.Contains(t, unaliased(out), "xkeep")
	assert.NotContains(t, out, "xold")
	state, err := shell.ParseState(session.state)
	require.NoError(t, err)
	assert.True(t, state.Empty(), "nothing is active any more")
}

func TestExport_RemovingAnAliasFromTheFileUnsetsItOnTheNextExport(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases:\n  xold: echo old\n  xkeep: echo keep\n")
	env.allow(t)
	project, err := os.Getwd()
	require.NoError(t, err)

	session := newShellSession(t, env)
	session.cd(t, project)
	env.writeConfig(t, "aliases:\n  xkeep: echo keep\n")

	out := session.cd(t, project)
	assert.Contains(t, unaliased(out), "xold")
	assert.NotContains(t, unaliased(out), "xkeep")
}

func TestExport_RestoresAVariableTheProjectOverrode(t *testing.T) {
	env := newTestEnv(t)
	t.Setenv("EDITOR", "vim")
	env.writeConfig(t, "env:\n  EDITOR: nano\n")
	env.allow(t)
	project, err := os.Getwd()
	require.NoError(t, err)

	session := newShellSession(t, env)
	out := session.cd(t, project)
	assert.Contains(t, out, "export EDITOR='nano'")
	// What the shell now holds, as the next export sees it
	t.Setenv("EDITOR", "nano")

	out = session.cd(t, env.Root)
	assert.Contains(t, out, "export EDITOR='vim'")
	assert.NotContains(t, out, "unset EDITOR")
}

func TestExport_RestoresTheValueFromBeforeTheFirstProject(t *testing.T) {
	env := newTestEnv(t)
	t.Setenv("EDITOR", "vim")
	first := filepath.Join(env.Root, "first")
	env.writeConfigIn(t, first, "env:\n  EDITOR: nano\n")
	env.allowDir(t, first)
	second := filepath.Join(env.Root, "second")
	env.writeConfigIn(t, second, "env:\n  EDITOR: emacs\n")
	env.allowDir(t, second)
	third := filepath.Join(env.Root, "third")
	env.writeConfigIn(t, third, "aliases:\n  ll: ls -la\n")
	env.allowDir(t, third)

	session := newShellSession(t, env)
	session.cd(t, first)
	t.Setenv("EDITOR", "nano")

	// Going straight from one project to another that sets it too: the
	// value to come back to is still the user's, not the first project's
	out := session.cd(t, second)
	assert.Greater(t, strings.Index(out, "export EDITOR='emacs'"), strings.Index(out, "export EDITOR='vim'"), "from the user's value, not the first project's")
	t.Setenv("EDITOR", "emacs")

	out = session.cd(t, third)
	assert.Contains(t, out, "export EDITOR='vim'")
}

func TestExport_UnsetsAVariableThatDidNotExistBefore(t *testing.T) {
	env := newTestEnv(t)
	t.Setenv("DV_TEST_NEW_VAR", "")
	require.NoError(t, os.Unsetenv("DV_TEST_NEW_VAR"))
	env.writeConfig(t, "env:\n  DV_TEST_NEW_VAR: project\n")
	env.allow(t)
	project, err := os.Getwd()
	require.NoError(t, err)

	session := newShellSession(t, env)
	session.cd(t, project)
	t.Setenv("DV_TEST_NEW_VAR", "project")

	out := session.cd(t, env.Root)
	assert.Contains(t, out, "unset DV_TEST_NEW_VAR")
}

func TestExport_SessionsDoNotDisturbEachOther(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases:\n  xold: echo old\n  xkeep: echo keep\n")
	env.allow(t)
	project, err := os.Getwd()
	require.NoError(t, err)
	sub := filepath.Join(project, "sub")
	require.NoError(t, os.Mkdir(sub, 0o755))

	first := newShellSession(t, env)
	second := newShellSession(t, env)
	first.cd(t, project)

	// The other shell reloads the edited project meanwhile
	env.writeConfig(t, "aliases:\n  xkeep: echo keep\n")
	second.cd(t, sub)

	out := first.cd(t, env.Root)
	assert.Contains(t, unaliased(out), "xold", "the first shell still has the alias it was given")

	out = second.cd(t, env.Root)
	assert.Contains(t, unaliased(out), "xkeep")
	assert.NotContains(t, out, "xold", "the second shell never had that alias")
}

// A shell opened before dirvana kept a session state, or that lost it, has
// only the directory it left to go by
func TestExport_SessionWithoutStateStillCleansUpThePreviousDirectory(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases:\n  xa: echo a\nenv:\n  XV: project\n")
	env.allow(t)
	project, err := os.Getwd()
	require.NoError(t, err)

	session := newShellSession(t, env)
	session.cd(t, project)
	// What the project set leaked into the environment of a stateless
	// session, as with an export from before the state existed
	session.state = ""
	t.Setenv("XV", "project")

	// Unset rather than kept: left in place, the project's value would be
	// taken for the user's own on the way back in
	out := session.cd(t, env.Root)
	assert.Contains(t, unaliased(out), "xa")
	assert.Contains(t, out, "unset XV")
}

// A recent session that was given nothing - an unauthorized project then
// allowed, declined sh: commands - must not have the user's own definitions
// removed on the way out, as if dirvana had set them
func TestExport_SessionGivenNothingKeepsTheUsersDefinitions(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases:\n  k: echo project\nenv:\n  AWS_PROFILE: project\n")
	project, err := os.Getwd()
	require.NoError(t, err)
	failingTTY(t)

	session := newShellSession(t, env)
	session.cd(t, env.Root)
	// Not authorized yet: nothing is given, and the session records that
	captureStderr(t, func() { session.cd(t, project) })
	env.allow(t)

	out := session.cd(t, env.Root)
	assert.NotContains(t, unaliased(out), "k")
	assert.NotContains(t, out, "AWS_PROFILE")
}

// unaliased returns the names of the aliases that code removes
func unaliased(code string) []string {
	var names []string
	for line := range strings.Lines(code) {
		if rest, ok := strings.CutPrefix(line, "unalias "); ok {
			list, _, _ := strings.Cut(rest, " 2>")
			names = append(names, strings.Fields(list)...)
		}
	}
	return names
}

// The entries put in front of PATH go when leaving, and what the user added
// since stays: left behind, the project's programs would run everywhere
func TestExport_LeavingTakesListEntriesBack(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "env: {LIST: {prepend: [bin]}}\n")
	env.allow(t)
	session := newShellSession(t, env)

	t.Setenv("LIST", "/user")
	assert.Contains(t, session.cd(t, env.Dir), "export LIST='"+env.Dir+"/bin:/user'\n")

	t.Setenv("LIST", "/venv:"+env.Dir+"/bin:/user")
	assert.Contains(t, session.cd(t, env.Root), "export LIST='/venv:/user'\n")
}
