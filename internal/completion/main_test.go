package completion

import (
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
	// Nor wait for GitHub, which the real registry is downloaded from: only the
	// servers of the tests, never reached through a proxy, answer
	_ = os.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
