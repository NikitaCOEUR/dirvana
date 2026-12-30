package shell

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoaded(t *testing.T) {
	t.Setenv(LoadedVar, "")
	require.NoError(t, os.Unsetenv(LoadedVar))
	assert.False(t, SessionLoaded().Has(Loaded{}), "nothing known is not the same configuration")
	assert.Empty(t, GenerateUnloaded(Bash))

	assert.Equal(t, "export DIRVANA_LOADED='abc:A:B'\n", GenerateLoaded(Loaded{Fingerprint: "abc", Refresh: []string{"A", "B"}}, Bash))
	t.Setenv(LoadedVar, "abc:A:B")
	assert.Equal(t, Loaded{Fingerprint: "abc", Refresh: []string{"A", "B"}}, SessionLoaded())
	assert.True(t, SessionLoaded().Has(Loaded{Fingerprint: "abc"}))
	assert.False(t, SessionLoaded().Has(Loaded{Fingerprint: "abd"}))
	assert.Equal(t, unsetLine(Fish, LoadedVar)+"\n", GenerateUnloaded(Fish))
}
