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

	assert.Equal(t, "export DIRVANA_LOADED='abc'\n", GenerateLoaded(Loaded{Fingerprint: "abc"}, Bash))
	assert.Equal(t, "export DIRVANA_LOADED='abc:def'\n", GenerateLoaded(Loaded{Fingerprint: "abc", Digest: "def"}, Bash))
	t.Setenv(LoadedVar, "abc")
	assert.Equal(t, Loaded{Fingerprint: "abc"}, SessionLoaded())
	t.Setenv(LoadedVar, "abc:def")
	assert.Equal(t, Loaded{Fingerprint: "abc", Digest: "def"}, SessionLoaded())
	assert.True(t, SessionLoaded().Has(Loaded{Fingerprint: "abc"}))
	assert.False(t, SessionLoaded().Has(Loaded{Fingerprint: "abd"}))
	assert.Equal(t, unsetLine(Fish, LoadedVar)+"\n", GenerateUnloaded(Fish))
}
