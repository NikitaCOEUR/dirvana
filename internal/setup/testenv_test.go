package setup

import (
	"os"
	"testing"
)

// TestMain clears the variables that move shell and dirvana config out of
// HOME, so that tests pointing HOME at a scratch directory cannot reach the
// real configuration of a developer who sets them.
func TestMain(m *testing.M) {
	for _, name := range []string{"ZDOTDIR", "XDG_CONFIG_HOME"} {
		if err := os.Unsetenv(name); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}

// testHome points HOME at a scratch directory for the duration of the test
// and returns it, so hook installation never touches the real user
// configuration
func testHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return home
}
