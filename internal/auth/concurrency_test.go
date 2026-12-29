package auth

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Each shell runs its own dirvana, which read the file before the others wrote
func TestAuth_ConcurrentInstancesKeepEachOthersChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")

	const count = 20
	instances := make([]*Auth, count)
	for i := range instances {
		var err error
		instances[i], err = New(path)
		require.NoError(t, err)
	}

	var wg sync.WaitGroup
	for i, a := range instances {
		wg.Go(func() { assert.NoError(t, a.Allow(fmt.Sprintf("/project/%d", i))) })
	}
	wg.Wait()

	final, err := New(path)
	require.NoError(t, err)
	assert.Len(t, final.List(), count)
}

func TestAuth_StaleInstanceDoesNotBringBackARevokedDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	first, err := New(path)
	require.NoError(t, err)
	require.NoError(t, first.Allow("/revoked"))

	stale, err := New(path)
	require.NoError(t, err)
	require.NoError(t, first.Revoke("/revoked"))
	require.Error(t, stale.ApproveShellCommands("/revoked", map[string]string{"A": "id"}))
	require.NoError(t, stale.Allow("/other"))

	final, err := New(path)
	require.NoError(t, err)
	assert.Equal(t, []string{"/other"}, final.List())
}

func TestHashShellCommands_NewlineIsNotASeparator(t *testing.T) {
	assert.NotEqual(t,
		hashShellCommands(map[string]string{"A": "x\nB=y"}),
		hashShellCommands(map[string]string{"A": "x", "B": "y"}))
}
