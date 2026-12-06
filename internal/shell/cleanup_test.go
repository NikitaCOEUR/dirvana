package shell

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ptr(s string) *string { return &s }

func TestGenerateCleanupCode(t *testing.T) {
	prev := State{
		Aliases:   []string{"ll", "gs", "gd"},
		Functions: []string{"mkcd", "greet"},
		Env:       map[string]*string{"PROJECT_NAME": nil, "EDITOR": ptr("vim")},
	}

	t.Run("bash", func(t *testing.T) {
		code := GenerateCleanupCode(prev, State{}, Bash)

		// Zsh defines its aliases as functions: the line removes both forms
		assert.Contains(t, code, "{ unalias ll || unset -f ll; } 2>/dev/null || true")
		assert.Contains(t, code, "unalias gs")
		assert.Contains(t, code, "unalias gd")

		// Completions are left in place: once the alias is gone, nothing
		// reaches them
		assert.NotContains(t, code, "complete -r")
		assert.NotContains(t, code, "compdef -d")

		assert.Contains(t, code, "unset -f mkcd 2>/dev/null || true")
		assert.Contains(t, code, "unset -f greet")

		assert.Contains(t, code, "unset PROJECT_NAME")
		assert.Contains(t, code, "export EDITOR='vim'")
		// An empty state rather than none: a session without one would be
		// taken for one dirvana never recorded
		assert.Contains(t, code, exportLine(Bash, StateVar, State{}.Value()))
	})

	t.Run("fish", func(t *testing.T) {
		code := GenerateCleanupCode(prev, State{}, Fish)

		assert.Contains(t, code, "functions -e ll 2>/dev/null; or true")
		assert.Contains(t, code, "functions -e gd")
		assert.NotContains(t, code, "unalias")
		assert.Contains(t, code, "functions -e mkcd")
		assert.NotContains(t, code, "unset -f")

		assert.Contains(t, code, "set -e PROJECT_NAME")
		assert.Contains(t, code, "set -gx EDITOR 'vim'")
		assert.Contains(t, code, exportLine(Fish, StateVar, State{}.Value()))
	})
}

func TestGenerateCleanupCode_KeepsWhatTheNextStateStillHas(t *testing.T) {
	prev := State{
		Aliases:   []string{"ll", "old"},
		Functions: []string{"greet"},
		Env:       map[string]*string{"EDITOR": ptr("vim"), "GONE": nil},
	}
	next := State{
		Aliases:   []string{"ll"},
		Functions: []string{"greet"},
		Env:       map[string]*string{"EDITOR": ptr("vim")},
	}

	code := GenerateCleanupCode(prev, next, Bash)

	assert.Contains(t, code, "unalias old")
	assert.NotContains(t, code, "unalias ll")
	assert.NotContains(t, code, "greet")
	assert.Contains(t, code, "unset GONE")
	assert.NotContains(t, code, "EDITOR")
	assert.Contains(t, code, "export "+StateVar+"=")
}

func TestGenerateCleanupCode_NothingBeforeNothingAfter(t *testing.T) {
	// A session already recorded as holding nothing gets no code at all
	recorded, err := ParseState(State{}.Value())
	require.NoError(t, err)
	assert.Empty(t, GenerateCleanupCode(recorded, State{}, Bash))

	// One without any state is given the empty one, once
	assert.Equal(t, exportLine(Bash, StateVar, State{}.Value())+"\n", GenerateCleanupCode(State{}, State{}, Bash))
}

func TestGenerateCleanupCode_QuotesTheRestoredValue(t *testing.T) {
	value := `it's a \ "tricky" value`
	prev := State{Env: map[string]*string{"EDITOR": &value}}

	assert.Contains(t, GenerateCleanupCode(prev, State{}, Bash), "export EDITOR="+quote(Bash, value))
	assert.Contains(t, GenerateCleanupCode(prev, State{}, Fish), "set -gx EDITOR "+quote(Fish, value))
}

func TestState_RoundTrip(t *testing.T) {
	state := State{
		Aliases:   []string{"ll"},
		Functions: []string{"greet"},
		Env:       map[string]*string{"EDITOR": ptr("it's"), "NEW": nil},
	}

	got, err := ParseState(state.Value())
	require.NoError(t, err)
	assert.True(t, got.Recorded())
	state.recorded = true
	assert.Equal(t, state, got)
}

func TestParseState_EmptyAndInvalid(t *testing.T) {
	state, err := ParseState("")
	require.NoError(t, err)
	assert.True(t, state.Empty(), "a session opened before dirvana kept a state has nothing known to undo")

	for _, value := range []string{"not base64!", "bm90IGpzb24"} {
		state, err := ParseState(value)
		require.Error(t, err)
		assert.True(t, state.Empty())
	}
}

func TestNextState_RecordsWhereEachVariableCameFrom(t *testing.T) {
	t.Setenv("DIRVANA_TEST_SET", "user value")
	t.Setenv("DIRVANA_TEST_KEPT", "dirvana's value")
	t.Setenv("DIRVANA_TEST_UNSET", "")
	require.NoError(t, os.Unsetenv("DIRVANA_TEST_UNSET"))

	prev := State{Env: map[string]*string{"DIRVANA_TEST_KEPT": ptr("before dirvana")}}
	next := NextState(prev, []string{"b", "a"}, nil,
		[]string{"DIRVANA_TEST_SET", "DIRVANA_TEST_KEPT", "DIRVANA_TEST_UNSET"})

	assert.Equal(t, []string{"a", "b"}, next.Aliases, "the same definitions give the same state")
	assert.Equal(t, map[string]*string{
		"DIRVANA_TEST_SET": ptr("user value"),
		// The process sees dirvana's own value: the original one is the
		// value recorded when dirvana first set it
		"DIRVANA_TEST_KEPT":  ptr("before dirvana"),
		"DIRVANA_TEST_UNSET": nil,
	}, next.Env)
}
