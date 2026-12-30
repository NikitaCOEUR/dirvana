package completion

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFlagCompleter_New(t *testing.T) {
	f := NewFlagCompleter()
	assert.NotNil(t, f)
}

func TestFlagCompleter_Supports_NonExistentCommand(t *testing.T) {
	f := NewFlagCompleter()

	// Test with a command that doesn't exist
	result := f.Supports(t.Context(), "this-command-does-not-exist-12345", []string{})
	assert.False(t, result, "Should return false for non-existent command")
}

func TestFlagCompleter_Supports_EmptyTool(t *testing.T) {
	f := NewFlagCompleter()

	// Test with empty tool name
	result := f.Supports(t.Context(), "", []string{})
	assert.False(t, result, "Should return false for empty tool name")
}

func TestFlagCompleter_Complete_NonExistentCommand(t *testing.T) {
	f := NewFlagCompleter()

	// Test completion with non-existent command
	suggestions, err := f.Complete(t.Context(), "this-command-does-not-exist-12345", []string{"arg1"})
	assert.Error(t, err, "Should return error for non-existent command")
	assert.Nil(t, suggestions)
}

// fakeTool creates a program running the given lines of shell
func fakeTool(t *testing.T, body string) string {
	t.Helper()
	tool := filepath.Join(t.TempDir(), "tool")
	require.NoError(t, os.WriteFile(tool, []byte("#!/bin/sh\n"+body), 0o755))
	return tool
}

func TestFlagCompleter_NameDescriptionFormat(t *testing.T) {
	// What urfave/cli v3 prints; it used to be taken for help text
	tool := fakeTool(t, `printf 'status:Show the current status\nallow:Authorize: a project\nlist\n'`)
	f := NewFlagCompleter()

	assert.True(t, f.Supports(t.Context(), tool, nil))
	suggestions, err := f.Complete(t.Context(), tool, []string{""})
	require.NoError(t, err)
	assert.Equal(t, []Suggestion{
		{Value: "allow", Description: "Authorize: a project"},
		{Value: "list"},
		{Value: "status", Description: "Show the current status"},
	}, suggestions)
}

func TestFlagCompleter_Supports_RefusesHelpText(t *testing.T) {
	tool := fakeTool(t, `printf 'NAME:\n   tool - does things\n\nUSAGE:\n   tool [options]\n'`)
	assert.False(t, NewFlagCompleter().Supports(t.Context(), tool, nil))
	assert.False(t, NewFlagCompleter().Supports(t.Context(), fakeTool(t, "echo\n"), nil), "a blank line suggests nothing")
}

func TestFlagCompleter_PassesTheCurrentWordOnlyWhenItIsAFlag(t *testing.T) {
	tool := fakeTool(t, `for a in "$@"; do echo "<$a>"; done`)
	values := func(args ...string) []string {
		suggestions, err := NewFlagCompleter().Complete(t.Context(), tool, args)
		require.NoError(t, err)
		var out []string
		for _, s := range suggestions {
			out = append(out, s.Value)
		}
		return out
	}

	assert.ElementsMatch(t, []string{"<sub>", "<--generate-shell-completion>"}, values("sub", "wo"))
	assert.ElementsMatch(t, []string{"<sub>", "<--fl>", "<--generate-shell-completion>"}, values("sub", "--fl"))
	assert.Equal(t, []string{"<--generate-shell-completion>"}, values())
}
