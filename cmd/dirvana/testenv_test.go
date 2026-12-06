package main

import (
	"os"
	"testing"
)

// TestMain clears the variables that move shell and dirvana config out of
// HOME. The setup tests point HOME at a scratch directory; with
// XDG_CONFIG_HOME set, as on GitHub's runners, the hook would land in the
// real configuration and the tests would look for it in the wrong place.
func TestMain(m *testing.M) {
	for _, name := range []string{"ZDOTDIR", "XDG_CONFIG_HOME"} {
		if err := os.Unsetenv(name); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}
