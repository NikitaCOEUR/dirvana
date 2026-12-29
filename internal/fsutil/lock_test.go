package fsutil

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLock_ExcludesAnotherHolder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")

	unlock, err := Lock(path)
	require.NoError(t, err)

	// A second open of the lock file conflicts with the first, within one
	// process as well as across two
	acquired := make(chan func())
	go func() {
		second, err := Lock(path)
		assert.NoError(t, err)
		acquired <- second
	}()

	select {
	case <-acquired:
		t.Fatal("the lock was given twice")
	case <-time.After(100 * time.Millisecond):
	}

	unlock()
	select {
	case second := <-acquired:
		second()
	case <-time.After(5 * time.Second):
		t.Fatal("the lock was never released")
	}
}

func TestLock_MissingDirectory(t *testing.T) {
	_, err := Lock(filepath.Join(t.TempDir(), "missing", "state.json"))
	assert.Error(t, err)
}
