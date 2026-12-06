package core

import (
	"os"
	"testing"
)

// TestMain keeps the developer's own global config out of the hierarchy the
// tests hash and merge: XDG_CONFIG_HOME points to an empty directory unless
// a test sets its own.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "dirvana-core-xdg-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("XDG_CONFIG_HOME", dir)
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
