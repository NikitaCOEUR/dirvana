package cli

import (
	"errors"
	"os"
	"testing"
)

// TestMain gives the tests a home of their own: the global config, the cache
// and the authorizations of whoever runs them must not change the results,
// nor be written to
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "dirvana-home-")
	if err != nil {
		panic(err)
	}
	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "DIRVANA_ENABLED"} {
		_ = os.Unsetenv(name)
	}
	_ = os.Setenv("HOME", home)
	// The real one replaces the test binary by a shell: ending with 0, it
	// passes for all the tests having passed
	execve = func(string, []string, []string) error { return errors.New("stub execve to get there") }
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
