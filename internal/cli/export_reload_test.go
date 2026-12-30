package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NikitaCOEUR/dirvana/internal/cache"
	"github.com/NikitaCOEUR/dirvana/internal/shell"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// exportFrom runs export in dir as a hook coming from prev does, and gives
// this process what the code exports about the session
func exportFrom(t *testing.T, env *testEnv, prev, dir string) string {
	t.Helper()
	chdir(t, dir)
	params := env.exportParams("")
	params.PrevDir = prev
	code := captureStdout(t, func() { require.NoError(t, Export(params)) })
	for _, name := range []string{shell.StateVar, shell.LoadedVar} {
		if strings.Contains(code, "unset "+name+"\n") {
			require.NoError(t, os.Unsetenv(name))
		}
		if _, rest, ok := strings.Cut(code, "export "+name+"="); ok {
			value, _, _ := strings.Cut(rest, "\n")
			require.NoError(t, os.Setenv(name, shell.UnquoteWord(shell.Bash, value)))
		}
	}
	return code
}

func TestExport_WithinTheSameConfiguration(t *testing.T) {
	const commands = "aliases: {hi: echo hi}\nenv:\n  EACH: {sh: pwd}\n  ROOT: '{{ .DIRVANA_DIR }}'\n"
	setup := func(t *testing.T, content string) (env *testEnv, sub string) {
		env = newTestEnv(t)
		t.Setenv("DIRVANA_SHELL", shell.Bash)
		t.Setenv(shell.LoadedVar, "")
		require.NoError(t, os.Unsetenv(shell.LoadedVar))
		env.writeConfig(t, content)
		sub = filepath.Join(env.Dir, "sub")
		require.NoError(t, os.Mkdir(sub, 0o755))
		require.NoError(t, Allow(AllowParams{AuthPath: env.AuthPath, PathToAllow: env.Dir, AutoApproveShell: true, LogLevel: "error"}))
		return env, sub
	}

	t.Run("nothing to compute again", func(t *testing.T) {
		env, sub := setup(t, "aliases: {hi: echo hi}\n")
		assert.Contains(t, exportFrom(t, env, "", env.Dir), "alias hi=")
		assert.Empty(t, exportFrom(t, env, env.Dir, sub))

		// The first exec there finds what it needs
		store, err := cache.New(env.CachePath)
		require.NoError(t, err)
		entry, found := store.Get(sub)
		require.True(t, found)
		assert.Contains(t, entry.MergedAliases, "hi")

		assert.Contains(t, exportFrom(t, env, sub, sub), "alias hi=", "a cd to the same place reloads")
		assert.Contains(t, exportFrom(t, env, "", env.Dir), "alias hi=", "so does a manual export")
		left := exportFrom(t, env, env.Dir, env.Root)
		assert.Contains(t, unaliased(left), "hi")
		assert.Contains(t, left, "unset "+shell.LoadedVar)
	})

	t.Run("commands", func(t *testing.T) {
		env, sub := setup(t, commands)
		assert.Contains(t, exportFrom(t, env, "", env.Dir), "alias hi=")
		code := exportFrom(t, env, env.Dir, sub)
		assert.Contains(t, code, "export EACH=")
		assert.NotContains(t, code, "ROOT")
		assert.NotContains(t, code, "alias")
	})

	t.Run("commands in a config without templates", func(t *testing.T) {
		env, sub := setup(t, "env: {EACH: {sh: pwd}}\n")
		exportFrom(t, env, "", env.Dir)
		assert.Contains(t, exportFrom(t, env, env.Dir, sub), "export EACH=")
	})

	t.Run("templates giving the same", func(t *testing.T) {
		env, sub := setup(t, "env: {ROOT: '{{ .DIRVANA_DIR }}'}\n")
		exportFrom(t, env, "", env.Dir)
		assert.Empty(t, exportFrom(t, env, env.Dir, sub))
	})

	t.Run("templates giving something else", func(t *testing.T) {
		env, sub := setup(t, "aliases: {back: 'cd {{ .USER_WORKING_DIR }}'}\nenv: {WHERE: '{{ .USER_WORKING_DIR }}', HOW: '{{ env \"MOOD\" }}'}\n")
		t.Setenv("MOOD", "good")
		exportFrom(t, env, "", env.Dir)
		assert.Contains(t, exportFrom(t, env, env.Dir, sub), "export WHERE='"+sub+"'")
		store, err := cache.New(env.CachePath)
		require.NoError(t, err)
		entry, _ := store.Get(sub)
		require.NotNil(t, entry)
		assert.Equal(t, "cd "+sub, entry.MergedAliases["back"].Command)

		again := filepath.Join(env.Dir, "again")
		require.NoError(t, os.Mkdir(again, 0o755))
		t.Setenv("MOOD", "bad")
		assert.Contains(t, exportFrom(t, env, sub, again), "export HOW='bad'")
	})

	t.Run("consent withdrawn", func(t *testing.T) {
		env, sub := setup(t, commands)
		exportFrom(t, env, "", env.Dir)
		require.NoError(t, Revoke(RevokeParams{AuthPath: env.AuthPath, CachePath: env.CachePath, PathToRevoke: env.Dir, LogLevel: "error"}))
		env.allow(t)
		answerPrompt(t, "n")
		code := exportFrom(t, env, env.Dir, sub)
		assert.NotContains(t, code, "export EACH=")
		assert.Contains(t, code, "unset EACH")
		assert.NotContains(t, code, "export "+shell.LoadedVar, "asked again on the next cd")
	})

	t.Run("config changed", func(t *testing.T) {
		env, sub := setup(t, "aliases: {hi: echo hi}\n")
		exportFrom(t, env, "", env.Dir)
		env.writeConfig(t, "aliases: {other: echo other}\n")
		code := exportFrom(t, env, env.Dir, sub)
		assert.Contains(t, code, "alias other=")
		assert.Contains(t, unaliased(code), "hi")
	})
}
