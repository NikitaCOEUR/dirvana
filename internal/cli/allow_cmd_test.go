package cli

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/NikitaCOEUR/dirvana/internal/auth"
	"github.com/NikitaCOEUR/dirvana/internal/cache"
	"github.com/NikitaCOEUR/dirvana/internal/shell"
	"github.com/NikitaCOEUR/dirvana/pkg/version"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testPathConst is a path that never exists on disk: authorization is
// bookkeeping, it does not require the directory to be there
const testPathConst = "/test/path"

func TestAllow(t *testing.T) {
	env := newTestEnv(t)

	require.NoError(t, Allow(AllowParams{AuthPath: env.AuthPath, PathToAllow: testPathConst}))

	authMgr, err := auth.New(env.AuthPath)
	require.NoError(t, err)
	allowed, err := authMgr.IsAllowed(testPathConst)
	require.NoError(t, err)
	assert.True(t, allowed)
}

func TestAllow_EmptyPath(t *testing.T) {
	env := newTestEnv(t)

	// The auth layer stores whatever it is given, empty path included
	require.NoError(t, Allow(AllowParams{AuthPath: env.AuthPath, PathToAllow: ""}))
}

func TestAllow_InvalidAuthPath(t *testing.T) {
	env := newTestEnv(t)

	// A regular file where the state directory is expected
	blocker := filepath.Join(env.Root, "not-a-dir")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), 0o644))

	err := Allow(AllowParams{AuthPath: filepath.Join(blocker, "auth.json"), PathToAllow: testPathConst})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to initialize auth")
}

func TestRevoke(t *testing.T) {
	env := newTestEnv(t)
	require.NoError(t, Allow(AllowParams{AuthPath: env.AuthPath, PathToAllow: testPathConst}))

	require.NoError(t, Revoke(RevokeParams{AuthPath: env.AuthPath, PathToRevoke: testPathConst}))

	authMgr, err := auth.New(env.AuthPath)
	require.NoError(t, err)
	allowed, err := authMgr.IsAllowed(testPathConst)
	require.NoError(t, err)
	assert.False(t, allowed)
}

func TestRevoke_NotAuthorized(t *testing.T) {
	env := newTestEnv(t)

	// Revoking what was never authorized is a no-op, not an error
	require.NoError(t, Revoke(RevokeParams{AuthPath: env.AuthPath, PathToRevoke: testPathConst}))
}

func TestRevoke_InvalidAuthPath(t *testing.T) {
	env := newTestEnv(t)

	blocker := filepath.Join(env.Root, "not-a-dir")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), 0o644))

	err := Revoke(RevokeParams{AuthPath: filepath.Join(blocker, "auth.json"), PathToRevoke: testPathConst})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to initialize auth")
}

func TestList_ShowsAuthorizedPaths(t *testing.T) {
	env := newTestEnv(t)
	require.NoError(t, Allow(AllowParams{AuthPath: env.AuthPath, PathToAllow: "/test/path1"}))
	require.NoError(t, Allow(AllowParams{AuthPath: env.AuthPath, PathToAllow: "/test/path2"}))

	out := captureStdout(t, func() {
		require.NoError(t, List(env.AuthPath))
	})

	assert.Contains(t, out, "Authorized projects:")
	assert.Contains(t, out, "/test/path1")
	assert.Contains(t, out, "/test/path2")
}

func TestAllowWithParams_AlreadyAuthorizedIsIdempotent(t *testing.T) {
	env := newTestEnv(t)
	env.allow(t)

	out := captureStdout(t, func() {
		require.NoError(t, Allow(AllowParams{
			AuthPath:    env.AuthPath,
			PathToAllow: env.Dir,
			LogLevel:    "error",
		}))
	})

	// Second authorization changes nothing, but says so
	assert.Contains(t, out, "Already authorized: "+env.Dir+"\n")
}

func TestAllowWithParams_AlreadyAuthorizedSettlesShellCommands(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	env := newTestEnv(t)
	env.writeConfig(t, "env:\n  WHO:\n    sh: whoami\n")
	env.allow(t)

	// What the message after a declined prompt tells the user to run
	out := captureStdout(t, func() {
		require.NoError(t, Allow(AllowParams{
			AuthPath:         env.AuthPath,
			PathToAllow:      env.Dir,
			AutoApproveShell: true,
			LogLevel:         "error",
		}))
	})
	assert.Contains(t, out, "auto-approved")

	authMgr, err := auth.New(env.AuthPath)
	require.NoError(t, err)
	assert.False(t, authMgr.RequiresShellApproval(env.Dir, map[string]string{"WHO": "whoami"}))
}

func TestAllowWithParams_InvalidatesCache(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases:\n  ll: ls -la\n")

	// A stale entry from before the authorization must not survive
	cacheStore, err := cache.New(env.CachePath)
	require.NoError(t, err)
	require.NoError(t, cacheStore.Set(&cache.Entry{
		Path:          env.Dir,
		HierarchyHash: "stale",
		Timestamp:     time.Now(),
		Version:       version.Version,
	}))

	out := captureStdout(t, func() {
		require.NoError(t, Allow(AllowParams{
			AuthPath:    env.AuthPath,
			PathToAllow: env.Dir,
			CachePath:   env.CachePath,
			LogLevel:    "error",
		}))
	})
	assert.Contains(t, out, "Authorized: "+env.Dir)
	// Current directory is the authorized one: the reload tip is shown
	assert.Contains(t, out, "dirvana export")

	reloaded, err := cache.New(env.CachePath)
	require.NoError(t, err)
	_, found := reloaded.Get(env.Dir)
	assert.False(t, found, "cache entry should have been invalidated")
}

func TestAllowWithParams_InvalidConfigFailsShellApproval(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases:\n  ll: [unclosed\n")

	err := Allow(AllowParams{
		AuthPath:    env.AuthPath,
		PathToAllow: env.Dir,
		LogLevel:    "error",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to load config")

	// The directory is authorized nonetheless: only the consent step failed
	authMgr, err := auth.New(env.AuthPath)
	require.NoError(t, err)
	allowed, err := authMgr.IsAllowed(env.Dir)
	require.NoError(t, err)
	assert.True(t, allowed)
}

func TestAllowWithParams_ReadOnlyAuthDirectory(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}

	env := newTestEnv(t)
	authDir := filepath.Join(env.Root, "state")
	require.NoError(t, os.Mkdir(authDir, 0o755))
	authPath := filepath.Join(authDir, "auth.json")

	// The auth file is created upfront, then writes are made impossible
	authMgr, err := auth.New(authPath)
	require.NoError(t, err)
	require.NoError(t, authMgr.Allow(env.Root))
	require.NoError(t, os.Chmod(authDir, 0o555))
	t.Cleanup(func() { _ = os.Chmod(authDir, 0o755) })

	err = Allow(AllowParams{
		AuthPath:    authPath,
		PathToAllow: env.Dir,
		LogLevel:    "error",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to authorize")
}

func TestRevokeWithParams_InvalidatesCacheOfSubdirectories(t *testing.T) {
	env := newTestEnv(t)
	child := filepath.Join(env.Dir, "child")
	require.NoError(t, os.MkdirAll(child, 0o755))
	env.allow(t)

	cacheStore, err := cache.New(env.CachePath)
	require.NoError(t, err)
	for _, dir := range []string{env.Dir, child} {
		require.NoError(t, cacheStore.Set(&cache.Entry{
			Path:          dir,
			HierarchyHash: "hash",
			Timestamp:     time.Now(),
			Version:       version.Version,
		}))
	}

	out := captureStdout(t, func() {
		require.NoError(t, Revoke(RevokeParams{
			AuthPath:     env.AuthPath,
			PathToRevoke: env.Dir,
			CachePath:    env.CachePath,
			LogLevel:     "error",
		}))
	})
	assert.Contains(t, out, "Revoked: "+env.Dir)
	// Current directory is the revoked one: the unload tip is shown
	assert.Contains(t, out, "cd -")

	reloaded, err := cache.New(env.CachePath)
	require.NoError(t, err)
	for _, dir := range []string{env.Dir, child} {
		_, found := reloaded.Get(dir)
		assert.False(t, found, "cache entry for %s should have been invalidated", dir)
	}
}

func TestRevokeWithParams_ReadOnlyAuthDirectory(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}

	env := newTestEnv(t)
	authDir := filepath.Join(env.Root, "state")
	require.NoError(t, os.Mkdir(authDir, 0o755))
	authPath := filepath.Join(authDir, "auth.json")

	authMgr, err := auth.New(authPath)
	require.NoError(t, err)
	require.NoError(t, authMgr.Allow(env.Dir))
	require.NoError(t, os.Chmod(authDir, 0o555))
	t.Cleanup(func() { _ = os.Chmod(authDir, 0o755) })

	err = Revoke(RevokeParams{
		AuthPath:     authPath,
		PathToRevoke: env.Dir,
		LogLevel:     "error",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to revoke")
}

func TestList_InvalidAuthPath(t *testing.T) {
	env := newTestEnv(t)

	// A regular file where the state directory is expected: it cannot be
	// created, whoever runs the test
	blocker := filepath.Join(env.Root, "not-a-dir")
	require.NoError(t, os.WriteFile(blocker, []byte("x"), 0o644))

	err := List(filepath.Join(blocker, "auth.json"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "failed to initialize auth")
}

func TestList_Empty(t *testing.T) {
	env := newTestEnv(t)

	out := captureStdout(t, func() {
		require.NoError(t, List(env.AuthPath))
	})
	assert.Contains(t, out, "No authorized projects")
}

func TestAllow_WarnsWhenOthersCanWrite(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases: {a: b}\n")
	path := filepath.Join(env.Dir, ".dirvana.yml")
	params := AllowParams{AuthPath: env.AuthPath, PathToAllow: env.Dir}
	require.NoError(t, os.Chmod(path, 0o664))
	require.NoError(t, os.Chmod(env.Dir, 0o775))

	assert.NotContains(t, captureStdout(t, func() { require.NoError(t, Allow(params)) }), "can change")

	// Told again on a directory authorized already
	require.NoError(t, os.Chmod(path, 0o666))
	assert.Contains(t, captureStdout(t, func() { require.NoError(t, Allow(params)) }), "can change "+path)

	require.NoError(t, os.Chmod(path, 0o644))
	require.NoError(t, os.Chmod(env.Dir, 0o777))
	assert.Contains(t, captureStdout(t, func() { require.NoError(t, Allow(params)) }), "chmod o-w "+env.Dir)
}

// Below the config, allow and revoke have nothing to act on: they point at
// the directory that has
func TestAllowAndRevoke_BelowTheConfig(t *testing.T) {
	env := newTestEnv(t)
	sub := filepath.Join(env.Dir, "sub")
	require.NoError(t, os.MkdirAll(sub, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(env.Dir, ".dirvana.yml"), []byte("aliases: {a: echo}\n"), 0o644))

	out := captureStdout(t, func() {
		require.NoError(t, Allow(AllowParams{AuthPath: env.AuthPath, PathToAllow: sub}))
	})
	assert.Contains(t, out, "no config in this directory")
	assert.Contains(t, out, "dirvana allow "+env.Dir+"\n")

	out = captureStdout(t, func() {
		require.NoError(t, Revoke(RevokeParams{AuthPath: env.AuthPath, PathToRevoke: sub}))
	})
	assert.NotContains(t, out, "still authorized", "the one above is not either")
	require.NoError(t, Allow(AllowParams{AuthPath: env.AuthPath, PathToAllow: env.Dir}))
	out = captureStdout(t, func() {
		require.NoError(t, Revoke(RevokeParams{AuthPath: env.AuthPath, PathToRevoke: sub}))
	})
	assert.Contains(t, out, "Nothing to revoke")
	assert.Contains(t, out, "dirvana revoke "+env.Dir+"\n")
	out = captureStdout(t, func() {
		require.NoError(t, Allow(AllowParams{AuthPath: env.AuthPath, PathToAllow: sub}))
	})
	assert.NotContains(t, out, "run: dirvana allow", "the one above is already")
}

// The command that mends it can be pasted, whatever the path holds
func TestAllow_WarnsWithACommandToPaste(t *testing.T) {
	env := newTestEnv(t)
	t.Setenv("DIRVANA_SHELL", shell.Bash)
	dir := filepath.Join(env.Dir, "my project")
	env.writeConfigIn(t, dir, "aliases: {a: echo}\n")
	require.NoError(t, os.Chmod(dir, 0o777))

	out := captureStdout(t, func() {
		require.NoError(t, Allow(AllowParams{AuthPath: env.AuthPath, PathToAllow: dir}))
	})
	assert.Contains(t, out, "chmod o-w '"+dir+"'\n")
}

func TestAllow_WarnsWhenAnotherUserOwnsTheConfig(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases: {a: echo}\n")
	path := filepath.Join(env.Dir, ".dirvana.yml")
	allow := func() string {
		return captureStdout(t, func() {
			require.NoError(t, Allow(AllowParams{AuthPath: env.AuthPath, PathToAllow: env.Dir}))
		})
	}
	assert.NotContains(t, allow(), "Another user", "the user's own, or root's")

	if os.Getuid() != 0 {
		t.Skip("only root gives a file away")
	}
	require.NoError(t, os.Chown(path, 12345, -1))
	assert.Contains(t, allow(), "Another user (id 12345) owns "+path)
}

// How to load or unload it in this shell is only told where that would do
// something: in the directory itself
func TestAllowAndRevoke_TipOnlyWhereTheShellIs(t *testing.T) {
	env := newTestEnv(t)
	other := filepath.Join(env.Root, "other")
	env.writeConfigIn(t, other, "aliases: {a: echo}\n")
	allow := func(dir string) string {
		return captureStdout(t, func() { require.NoError(t, Allow(AllowParams{AuthPath: env.AuthPath, PathToAllow: dir})) })
	}
	revoke := func(dir string) string {
		return captureStdout(t, func() { require.NoError(t, Revoke(RevokeParams{AuthPath: env.AuthPath, PathToRevoke: dir})) })
	}

	assert.NotContains(t, allow(other), "💡")
	assert.NotContains(t, revoke(other), "💡")

	assert.NotContains(t, revoke(env.Dir), "💡", "nothing was authorized")
	assert.NotContains(t, allow(env.Dir), "💡", "there is no config to load")
	revoke(env.Dir)
	env.writeConfig(t, "aliases: {a: echo}\n")
	assert.Contains(t, allow(env.Dir), "💡")
	assert.Contains(t, revoke(env.Dir), "💡")
}

func TestAllowAndRevoke_NoWarningWhenAllWentWell(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases: {a: echo}\n")
	errOut := captureStderr(t, func() {
		require.NoError(t, Allow(AllowParams{AuthPath: env.AuthPath, CachePath: env.CachePath, PathToAllow: env.Dir}))
		require.NoError(t, Revoke(RevokeParams{AuthPath: env.AuthPath, CachePath: env.CachePath, PathToRevoke: env.Dir}))
	})
	assert.Empty(t, errOut)
}

// Empty lines must not push the start of a command out of the screen
func TestCountEmpty(t *testing.T) {
	assert.Equal(t, []string{"evil", "[500 empty lines]", "echo", "", "ok"},
		countEmpty(slices.Concat([]string{"evil"}, make([]string, 500), []string{"echo", "", "ok"})))
}
