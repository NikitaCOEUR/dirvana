package completion

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnvCompleter_New(t *testing.T) {
	e := NewEnvCompleter()
	assert.NotNil(t, e)
}

func TestEnvCompleter_Supports_NonExistentCommand(t *testing.T) {
	e := NewEnvCompleter()

	// Test with a command that doesn't exist
	result := e.Supports(t.Context(), "this-command-does-not-exist-12345", []string{})
	assert.False(t, result, "Should return false for non-existent command")
}

func TestEnvCompleter_Supports_EmptyTool(t *testing.T) {
	e := NewEnvCompleter()

	// Test with empty tool name
	result := e.Supports(t.Context(), "", []string{})
	assert.False(t, result, "Should return false for empty tool name")
}

func TestEnvCompleter_Complete_NonExistentCommand(t *testing.T) {
	e := NewEnvCompleter()

	// Test completion with non-existent command
	suggestions, err := e.Complete(t.Context(), "this-command-does-not-exist-12345", []string{"arg1"})
	assert.Error(t, err, "Should return error for non-existent command")
	assert.Nil(t, suggestions)
}

func TestEnvCompleter_Supports(t *testing.T) {
	for name, tt := range map[string]struct {
		body string
		want bool
	}{
		"subcommands":       {`[ -n "$COMP_LINE" ] && printf 'init\nplan\n\n'`, true},
		"path with a space": {`echo "my file"`, true},
		"nothing":           {`exit 0`, false},
		"blank lines":       {`echo; echo`, false},
		"failure":           {`echo init; exit 1`, false},
		"sentence":          {`echo init; echo initialize the project; echo plan`, false},
		"title":             {`echo Commands:; echo init`, false},
		"usage":             {`echo init; echo Usage`, false},
	} {
		t.Run(name, func(t *testing.T) {
			tool := fakeTool(t, tt.body+"\n")
			assert.Equal(t, tt.want, NewEnvCompleter().Supports(t.Context(), tool, nil))
		})
	}
}

// The tool only knows what is being completed from the line it is given
func TestEnvCompleter_Complete_GivesTheLineTyped(t *testing.T) {
	tool := fakeTool(t, `echo "$COMP_LINE"; echo "$COMP_POINT"`+"\n")
	for line, args := range map[string][]string{
		tool:                      nil,
		tool + " state li":        {"state", "li"},
		tool + " workspace list ": {"workspace", "list", ""},
	} {
		suggestions, err := NewEnvCompleter().Complete(t.Context(), tool, args)
		require.NoError(t, err)
		assert.ElementsMatch(t, []Suggestion{{Value: strings.TrimSpace(line)}, {Value: strconv.Itoa(len(line))}}, suggestions)
	}
}
