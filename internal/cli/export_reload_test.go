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
	const refreshed = "env:\n  ONCE: {sh: echo once}\n  EACH: {sh: 'echo each', refresh: cd}\n"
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

	t.Run("nothing to refresh", func(t *testing.T) {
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
		assert.Contains(t, left, "unalias hi")
		assert.Contains(t, left, "unset "+shell.LoadedVar)
	})

	t.Run("refresh", func(t *testing.T) {
		env, sub := setup(t, refreshed)
		assert.Contains(t, exportFrom(t, env, "", env.Dir), "export ONCE=")
		code := exportFrom(t, env, env.Dir, sub)
		assert.Contains(t, code, "export EACH=")
		assert.NotContains(t, code, "ONCE")
	})

	t.Run("consent withdrawn", func(t *testing.T) {
		env, sub := setup(t, refreshed)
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
		assert.Contains(t, code, "unalias hi")
	})
}
