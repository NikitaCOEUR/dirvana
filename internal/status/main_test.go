package status

import (
	"os"
	"testing"
)

// TestMain clears the variables that move shell and dirvana config out of
// HOME: the tests that install a hook point HOME at a scratch directory, and
// would otherwise write into the real configuration of a developer who sets
// them.
func TestMain(m *testing.M) {
	for _, name := range []string{"ZDOTDIR", "XDG_CONFIG_HOME"} {
		if err := os.Unsetenv(name); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}
