package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The hook discards stderr, so a config that fails to load must be reported
// to the user directly: otherwise the aliases are gone with no word why.
// Without a terminal, the notice falls back to stderr, where it is read here.
func TestExport_ReportsAnInvalidConfigToTheUser(t *testing.T) {
	env := newTestEnv(t)
	env.writeConfig(t, "aliases: [this is not a map\n")
	env.allow(t)
	failingTTY(t)

	errOut := captureStderr(t, func() {
		captureStdout(t, func() {
			require.NoError(t, Export(env.exportParams("")))
		})
	})

	assert.Contains(t, errOut, "dirvana: ")
}
