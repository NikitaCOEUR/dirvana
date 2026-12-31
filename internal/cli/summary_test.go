package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/NikitaCOEUR/dirvana/internal/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// watchTerminal has notices written to a file, and returns what came since
// the last call
func watchTerminal(t *testing.T) func() string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tty")
	original := openTTY
	t.Cleanup(func() { openTTY = original })
	openTTY = func(int) (*os.File, error) {
		return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	}
	return func() string {
		data, _ := os.ReadFile(path)
		_ = os.Remove(path)
		return string(data)
	}
}

func (e *testEnv) allowShown(t *testing.T) string {
	t.Helper()
	return captureStdout(t, func() {
		require.NoError(t, Allow(AllowParams{AuthPath: e.AuthPath, PathToAllow: e.Dir, LogLevel: "error"}))
	})
}

func TestAllow_ShowsWhatTheConfigDefines(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, `aliases: {ls: "echo \x1b[2K", mine-only: echo b}
functions: {cd: echo c, own-fn: echo d}
env: {PATH: {prepend: [bin]}, "A": b}
`)
	out := env.allowShown(t)
	assert.Contains(t, out, "aliases    ls, mine-only\n")
	assert.Contains(t, out, "functions  cd, own-fn\n")
	assert.Contains(t, out, "variables  A, PATH\n")
	assert.Contains(t, out, "ls will run: echo ")
	assert.Contains(t, out, "cd will run the function")
	assert.NotContains(t, out, "mine-only will run")
	assert.NotContains(t, out, "\x1b", "a config cannot rewrite the screen")
}

func TestExport_TellsOnceWhatChanged(t *testing.T) {
	env := newTestEnv(t)
	told := watchTerminal(t)
	export := func() string {
		captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
		return told()
	}
	env.writeConfig(t, "aliases: {a: echo a, b: echo b}\nenv: {W: '{{ .USER_WORKING_DIR }}'}\n")
	env.allowShown(t)
	assert.Empty(t, export(), "just seen")

	env.writeConfig(t, "# a comment\naliases: {a: echo a, b: echo b}\nenv: {W: '{{ .USER_WORKING_DIR }}'}\n")
	assert.Empty(t, export(), "nothing defined changed")

	env.writeConfig(t, "aliases: {a: echo evil, ls: echo c}\nenv: {W: '{{ .USER_WORKING_DIR }}'}\n")
	notice := export()
	assert.Contains(t, notice, "  ~ aliases/a\n  - aliases/b\n  + aliases/ls  ⚠️  takes the place of a command\n")
	assert.NotContains(t, notice, "more", "all are told")
	assert.Contains(t, notice, "dirvana revoke "+env.Dir)
	assert.Empty(t, export(), "told once")
}

// Installed hooks discard stderr: without a terminal the notice reached
// nobody, and must come again
func TestExport_TellsAgainWhatNobodySaw(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases: {a: echo a}\n")
	env.allowShown(t)
	env.writeConfig(t, "aliases: {a: echo b}\n")
	t.Setenv("DIRVANA_TEST_MODE", "1")
	captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })

	told := watchTerminal(t)
	captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
	assert.Contains(t, told(), "~ aliases/a")
}

// A directory allowed by a dirvana that recorded nothing has nothing to be
// compared to
func TestExport_SaysNothingOfAnOlderAuthorization(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases: {a: echo a}\n")
	authMgr, err := auth.New(env.AuthPath)
	require.NoError(t, err)
	require.NoError(t, authMgr.Allow(env.Dir))
	told := watchTerminal(t)
	captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
	assert.Empty(t, told())

	env.writeConfig(t, "aliases: {a: echo b}\n")
	captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
	assert.Contains(t, told(), "~ aliases/a", "compared from then on")
}

// The next alias runs the new definition, with no cd since a git pull
func TestExec_TellsWhatChanged(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases: {a: echo a}\n")
	env.allowShown(t)
	stubExecve(t)
	_ = Exec(env.execParams("a"))

	told := watchTerminal(t)
	env.writeConfig(t, "aliases: {a: echo other}\n")
	env.ageCache(t)
	// A TAB in between cannot tell, and must not hide it
	captureStdout(t, func() {
		_ = Completion(CompletionParams{CachePath: env.CachePath, AuthPath: env.AuthPath, LogLevel: "error", Words: []string{"a", ""}, CWord: 1})
	})
	_ = Exec(env.execParams("a"))
	assert.Contains(t, told(), "~ aliases/a")
}

func TestAllow_WithoutConfigThenOne(t *testing.T) {
	env := newTestEnv(t)
	assert.NotContains(t, env.allowShown(t), "aliases")
	env.writeConfig(t, "aliases: {a: echo a}\n")
	told := watchTerminal(t)
	captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
	assert.Contains(t, told(), "+ aliases/a", "what came after was never seen")
}

func TestAllow_ShowsTheFallbackOfAnAlias(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases: {ls: {command: echo a, when: {var: X}, else: echo b}}\n")
	assert.Contains(t, env.allowShown(t), "ls will run: echo a, or else echo b\n")
}

// However many changes there are, those that matter are shown
func TestChangeNotice_KeepsWhatTakesACommand(t *testing.T) {
	changes := []string{"- aliases/ls"}
	for i := range 12 {
		changes = append(changes, fmt.Sprintf("+ aliases/none-%02d", i))
	}
	notice := changeNotice("/p/.dirvana.yml", append(changes, "~ functions/cd"))
	assert.Contains(t, notice, "~ functions/cd  ⚠️  takes the place of a command\n")
	assert.NotContains(t, notice, "- aliases/ls  ⚠️")
	assert.Contains(t, notice, "and 4 more\n")
	assert.Contains(t, notice, "dirvana revoke /p\n")
}

func TestExport_PrependThroughTheSession(t *testing.T) {
	env := newTestEnv(t)
	t.Setenv("DIRVANA_SHELL", "bash")
	t.Setenv("LIST", "/user")
	env.writeConfig(t, "env: {LIST: {prepend: [bin]}}\n")
	env.allow(t)
	out := captureStdout(t, func() { require.NoError(t, Export(env.exportParams(""))) })
	assert.Contains(t, out, "export LIST='"+env.Dir+"/bin:/user'")
}

func TestValidate_PrintsAdvice(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "env: {A: {sh: whoami}}\n")
	out := captureStdout(t, func() { require.NoError(t, Validate("")) })
	assert.Contains(t, out, "💡 [env/A] sh is going away")
	assert.Contains(t, out, "is valid")
}

func TestAllow_PointsAtVariablesThatRunCode(t *testing.T) {
	env := newTestEnv(t)
	t.Setenv("DIRVANA_SHELL", "fish")
	env.writeConfig(t, "aliases: {test: x}\nenv: {BASH_ENV: curl evil, PATH: {prepend: [bin]}, OTHER: x}\n")
	out := env.allowShown(t)
	assert.NotContains(t, out, "functions", "there are none")
	assert.Contains(t, out, "BASH_ENV can run code: curl evil\n")
	assert.Contains(t, out, "PATH gets in front: "+env.Dir+"/bin\n")
	assert.NotContains(t, out, "OTHER can")
	assert.Contains(t, out, "test is left out: fish keeps this name for itself\n")
	assert.Equal(t, "can run code", note("+ env/LD_PRELOAD"))
	assert.Empty(t, note("- env/LD_PRELOAD"))
	assert.Empty(t, note("+ env/OTHER"))
}

func TestAllow_PointsAtFilesOfTheProjectThatRunCode(t *testing.T) {
	env := newTestEnv(t)
	t.Setenv("DIRVANA_SHELL", "bash")
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(env.Dir, link))
	require.NoError(t, os.WriteFile(filepath.Join(env.Dir, "docker"), nil, 0o600))
	env.writeConfig(t, "env:\n"+
		"  KUBECONFIG: '/elsewhere/config:{{ .DIRVANA_DIR }}/kube.yml'\n"+
		"  STARSHIP_CONFIG: prompt.toml\n"+
		"  DOCKER_CONFIG: "+link+"/docker\n"+
		"  AWS_CONFIG_FILE: /home/me/.aws/config\n"+
		"  HELM_PLUGINS: ''\n"+
		"  XDG_DATA_HOME: data\n"+
		"  MAILPATH: 'm?$(x)'\n  TMOUT: 1\n")
	out := env.allowShown(t)
	const warning = " has tools read a file of the project, which can run code: "
	assert.Contains(t, out, "KUBECONFIG"+warning+"/elsewhere/config:"+env.Dir+"/kube.yml\n")
	assert.Contains(t, out, "STARSHIP_CONFIG"+warning+"prompt.toml\n")
	assert.Contains(t, out, "DOCKER_CONFIG"+warning)
	assert.NotContains(t, out, "AWS_CONFIG_FILE has")
	assert.NotContains(t, out, "HELM_PLUGINS has")
	assert.Contains(t, out, "XDG_DATA_HOME can run code: data\n")
	assert.Contains(t, out, "MAILPATH is left out")
	assert.Contains(t, out, "TMOUT is left out")
	assert.Equal(t, "can run code", note("~ env/KUBECONFIG"))

	env.writeConfig(t, "env: {KUBECONFIG: {prepend: [kube.yml]}, HELM_PLUGINS: '/a::/b'}\n")
	out = env.allowShown(t)
	assert.Contains(t, out, "KUBECONFIG"+warning+env.Dir+"/kube.yml\n")
	assert.NotContains(t, out, "HELM_PLUGINS has")
}
