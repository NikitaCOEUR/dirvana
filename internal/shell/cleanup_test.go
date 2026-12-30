package shell

import (
	"fmt"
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

		assert.Contains(t, code, "unalias ll gs gd 2>/dev/null || true")

		// Completions are left in place: once the alias is gone, nothing
		// reaches them
		assert.NotContains(t, code, "complete -r")
		assert.NotContains(t, code, "compdef -d")

		assert.Contains(t, code, "unset -f mkcd greet 2>/dev/null || true")

		assert.Contains(t, code, "unset PROJECT_NAME")
		assert.Contains(t, code, "export EDITOR='vim'")
		// An empty state rather than none: a session without one would be
		// taken for one dirvana never recorded
		assert.Contains(t, code, exportLine(Bash, StateVar, State{}.Value()))
	})

	t.Run("fish", func(t *testing.T) {
		code := GenerateCleanupCode(prev, State{}, Fish)

		assert.Contains(t, code, "functions -e ll gs gd 2>/dev/null; or true")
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
	t.Setenv("DV_TEST_SET", "user value")
	t.Setenv("DV_TEST_KEPT", "dirvana's value")
	t.Setenv("DV_TEST_UNSET", "")
	require.NoError(t, os.Unsetenv("DV_TEST_UNSET"))

	prev := State{Env: map[string]*string{"DV_TEST_KEPT": ptr("before dirvana")}}
	next := NextState(prev, []string{"b", "a"}, nil,
		[]string{"DV_TEST_SET", "DV_TEST_KEPT", "DV_TEST_UNSET"})

	assert.Equal(t, []string{"a", "b"}, next.Aliases, "the same definitions give the same state")
	assert.Equal(t, map[string]*string{
		"DV_TEST_SET": ptr("user value"),
		// The process sees dirvana's own value: the original one is the
		// value recorded when dirvana first set it
		"DV_TEST_KEPT":  ptr("before dirvana"),
		"DV_TEST_UNSET": nil,
	}, next.Env)
}

func TestState_LongIsCompressed(t *testing.T) {
	var state State
	for i := range 5000 {
		state.Aliases = append(state.Aliases, fmt.Sprintf("alias-number-%d", i))
	}
	value := state.Value()
	assert.Less(t, len(value), MaxValue)
	got, err := ParseState(value)
	require.NoError(t, err)
	assert.Equal(t, state.Aliases, got.Aliases)

	_, err = ParseState(value[:len(value)/2])
	assert.Error(t, err)
}

// A session is told apart from one that has nothing by any of what it may be
// given: taken for empty, the state is not recorded, and leaving undoes nothing
func TestState_AnyDefinitionIsRecorded(t *testing.T) {
	recorded, err := ParseState(State{}.Value())
	require.NoError(t, err)
	for name, state := range map[string]State{
		"alias":    {Aliases: []string{"a"}},
		"function": {Functions: []string{"f"}},
		"variable": {Env: map[string]*string{"V": nil}},
		"list":     {Lists: map[string][]string{"L": {"/a"}}},
	} {
		t.Run(name, func(t *testing.T) {
			assert.False(t, state.Empty())
			enter := GenerateCleanupCode(recorded, state, Bash)
			assert.Equal(t, exportLine(Bash, StateVar, state.Value())+"\n", enter)
			leave := GenerateCleanupCode(state, State{}, Bash)
			assert.Contains(t, leave, exportLine(Bash, StateVar, State{}.Value()))
		})
	}
}

// What a session without a state had in a variable cannot be known: leaving
// unsets it, rather than giving back dirvana's own value
func TestState_WithUnknownOrigins(t *testing.T) {
	t.Setenv("DV_TEST_OURS", "dirvana's value")
	known := State{Env: map[string]*string{"KNOWN": ptr("before")}}

	assert.Equal(t, known, known.WithUnknownOrigins(nil))
	state := known.WithUnknownOrigins([]string{"DV_TEST_OURS"})
	assert.Equal(t, "# Dirvana cleanup\nunset DV_TEST_OURS\nexport KNOWN='before'\n"+
		exportLine(Bash, StateVar, State{}.Value())+"\n", GenerateCleanupCode(state, State{}, Bash))

	again := NextState(state, nil, nil, []string{"DV_TEST_OURS"})
	assert.Nil(t, again.Env["DV_TEST_OURS"], "setting it again does not make it the user's")
	assert.Len(t, known.Env, 1, "the state given is left alone")
}
