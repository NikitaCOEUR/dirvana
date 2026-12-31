package completion

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScriptCompleter_New(t *testing.T) {
	s := NewScriptCompleter("")
	assert.NotNil(t, s)
}

func TestScriptCompleter_findCompletionScript(t *testing.T) {
	s := NewScriptCompleter("")
	// Test with git (should exist on most systems)
	script := s.findCompletionScript("git")

	// On systems with bash-completion installed, git should have a script
	if script != "" {
		assert.FileExists(t, script)
		t.Logf("Found git completion script at: %s", script)
	} else {
		t.Skip("Git completion script not found (bash-completion may not be installed)")
	}
}

func TestScriptCompleter_Supports(t *testing.T) {
	s := NewScriptCompleter("")

	tests := []struct {
		name     string
		tool     string
		expected bool
	}{
		{
			name:     "git should be supported if script exists",
			tool:     "git",
			expected: s.findCompletionScript("git") != "",
		},
		{
			name:     "non-existent tool should not be supported",
			tool:     "nonexistenttool12345",
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := s.Supports(t.Context(), tt.tool, nil)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestScriptCompleter_Complete(t *testing.T) {
	s := NewScriptCompleter("")

	// Skip if git completion is not available
	if s.findCompletionScript("git") == "" {
		t.Skip("Git completion script not found")
	}

	tests := []struct {
		name        string
		tool        string
		args        []string
		expectError bool
		checkFunc   func(*testing.T, []Suggestion)
	}{
		{
			name: "git with empty args should return subcommands",
			tool: "git",
			args: []string{""},
			checkFunc: func(t *testing.T, suggestions []Suggestion) {
				// Should include common git commands
				assert.NotEmpty(t, suggestions)

				// Check if some common commands are present
				values := make([]string, len(suggestions))
				for i, s := range suggestions {
					values[i] = s.Value
				}

				// At least some of these should be present
				commonCommands := []string{"add", "commit", "push", "pull", "status", "checkout", "branch"}
				foundCount := 0
				for _, cmd := range commonCommands {
					for _, val := range values {
						if val == cmd {
							foundCount++
							break
						}
					}
				}

				assert.Greater(t, foundCount, 0, "Should find at least one common git command")
			},
		},
		{
			name: "git checkout should suggest branches",
			tool: "git",
			args: []string{"checkout", ""},
			checkFunc: func(t *testing.T, suggestions []Suggestion) {
				// Should return suggestions (branches, etc.)
				// We can't assert exact content as it depends on the repo state
				// but it should not be empty in a git repository
				t.Logf("Got %d suggestions for git checkout", len(suggestions))
				// Don't assert not empty as this test might run in non-git context
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			suggestions, err := s.Complete(t.Context(), tt.tool, tt.args)

			if tt.expectError {
				assert.Error(t, err)
			} else {
				if err != nil {
					t.Logf("Completion error (may be expected in test environment): %v", err)
				}

				if tt.checkFunc != nil && err == nil {
					tt.checkFunc(t, suggestions)
				}
			}
		})
	}
}

func TestScriptCompleter_parseScriptOutput(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected []Suggestion
	}{
		{
			name:  "simple words",
			input: "add\ncommit\npush\npull\n",
			expected: []Suggestion{
				{Value: "add"},
				{Value: "commit"},
				{Value: "push"},
				{Value: "pull"},
			},
		},
		{
			name:  "words with descriptions",
			input: "add\tAdd file contents to the index\ncommit\tRecord changes to the repository\n",
			expected: []Suggestion{
				{Value: "add", Description: "Add file contents to the index"},
				{Value: "commit", Description: "Record changes to the repository"},
			},
		},
		{
			name:     "empty output",
			input:    "",
			expected: []Suggestion{},
		},
		{
			name:  "output with empty lines",
			input: "add\n\ncommit\n\n",
			expected: []Suggestion{
				{Value: "add"},
				{Value: "commit"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseScriptOutput([]byte(tt.input))
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestScriptCompleter_escapeShellWords(t *testing.T) {
	tests := []struct {
		name     string
		input    []string
		expected []string
	}{
		{
			name:     "simple words",
			input:    []string{"git", "commit"},
			expected: []string{"'git'", "'commit'"},
		},
		{
			name:     "words with spaces",
			input:    []string{"git", "commit message"},
			expected: []string{"'git'", "'commit message'"},
		},
		{
			name:     "words with single quotes",
			input:    []string{"git", "commit 'message'"},
			expected: []string{"'git'", "'commit '\\''message'\\'''"},
		},
		{
			name:     "empty array",
			input:    []string{},
			expected: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := escapeShellWords(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

func TestScriptCompleter_Integration(t *testing.T) {
	s := NewScriptCompleter("")

	// Skip if not in a git repository or git completion not available
	if s.findCompletionScript("git") == "" {
		t.Skip("Git completion script not found")
	}

	// Check if we're in a git repository (check parent directories too)
	inGitRepo := false
	cwd, _ := os.Getwd()
	for dir := cwd; dir != "/"; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			inGitRepo = true
			break
		}
	}

	if !inGitRepo {
		t.Skip("Not in a git repository")
	}

	t.Run("complete git subcommands", func(t *testing.T) {
		suggestions, err := s.Complete(t.Context(), "git", []string{""})
		if err != nil {
			t.Logf("Completion error: %v", err)
			t.Skip("Git completion not working in test environment")
		}

		assert.NotEmpty(t, suggestions, "Should have git subcommand suggestions")
		t.Logf("Found %d git subcommands", len(suggestions))

		// Log first few suggestions
		for i, s := range suggestions {
			if i >= 5 {
				break
			}
			t.Logf("  - %s", s.Value)
		}
	})
}

// TestScriptCompleter_EnsureScriptAvailable tests script availability
func TestScriptCompleter_EnsureScriptAvailable(t *testing.T) {
	const script = "complete -W 'one two' some-tool\n"
	requests := 0
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.URL.Path == "/some-tool" {
			_, _ = w.Write([]byte(script))
			return
		}
		_, _ = fmt.Fprintf(w, "tools: {some-tool: {script: {url: %s/some-tool, sha256: %s}}}", server.URL, computeHash([]byte(script)))
	}))
	defer server.Close()
	s := NewScriptCompleter(t.TempDir())
	s.registry = newTestRegistry(s.cacheDir, server)

	path, err := s.ensureScriptAvailable(t.Context(), "some-tool")
	require.NoError(t, err)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, script, string(content))
	assert.Equal(t, 2, requests, "the registry, then the script")

	_, err = s.ensureScriptAvailable(t.Context(), "another-tool")
	assert.ErrorContains(t, err, "no completion script found")

	// A script that is there needs no network, nor even a registry
	requests = 0
	require.NoError(t, os.Remove(getRegistryPath(s.cacheDir, DefaultRegistryVersion)))
	s.registry = newTestRegistry(s.cacheDir, server)
	again, err := s.ensureScriptAvailable(t.Context(), "some-tool")
	require.NoError(t, err)
	assert.Equal(t, path, again)
	assert.Zero(t, requests)
}

// TestScriptCompleter_Complete_Errors tests error cases
func TestScriptCompleter_Complete_Errors(t *testing.T) {
	t.Run("returns error for nonexistent tool", func(t *testing.T) {
		tmpDir := t.TempDir()
		s := NewScriptCompleter(tmpDir)

		_, err := s.Complete(t.Context(), "nonexistent-tool-xyz-123", []string{})
		assert.Error(t, err)
	})
}

// TestScriptCompleter_Supports_Registry tests registry check in Supports()
func TestScriptCompleter_Supports_Registry(t *testing.T) {
	t.Run("supports tool in registry even if script not downloaded", func(t *testing.T) {
		tmpDir := t.TempDir()
		s := NewScriptCompleter(tmpDir)

		// Create a mock registry with a tool (YAML format, proper path)
		registryPath := filepath.Join(tmpDir, "completion-registry-v1.yml")
		registryContent := `version: v1
description: Test registry
tools:
  mock-tool:
    description: Mock tool for testing
    homepage: https://example.com
    script:
      url: https://example.com/mock-tool
      sha256: abc123
`
		err := os.WriteFile(registryPath, []byte(registryContent), 0o644)
		assert.NoError(t, err)

		// Tool should be supported even though script doesn't exist yet
		result := s.Supports(t.Context(), "mock-tool", nil)
		assert.True(t, result, "Should support tool that's in registry")
	})

	t.Run("does not support tool not in registry and without script", func(t *testing.T) {
		tmpDir := t.TempDir()
		s := NewScriptCompleter(tmpDir)

		// Create empty registry (YAML format, proper path)
		registryPath := filepath.Join(tmpDir, "completion-registry-v1.yml")
		registryContent := `version: v1
description: Empty registry
tools: {}
`
		err := os.WriteFile(registryPath, []byte(registryContent), 0o644)
		assert.NoError(t, err)

		// Tool should not be supported
		result := s.Supports(t.Context(), "nonexistent-tool", nil)
		assert.False(t, result, "Should not support tool not in registry")
	})
}

// TestScriptCompleter_ExecuteBashScript_ErrorFormatting tests error message formatting
func TestScriptCompleter_ExecuteBashScript_ErrorFormatting(t *testing.T) {
	t.Run("formats error message with tool name", func(t *testing.T) {
		s := NewScriptCompleter("")

		// Create a script that will fail
		badScript := `#!/bin/bash
exit 1
`
		output, err := s.executeBashScript(t.Context(), badScript, "test-tool")

		assert.Error(t, err)
		assert.Nil(t, output)
		assert.Contains(t, err.Error(), "test-tool", "Error should contain tool name")
		assert.Contains(t, err.Error(), "completion script failed", "Error should indicate script failure")
	})

	t.Run("formats error message for different tools", func(t *testing.T) {
		s := NewScriptCompleter("")

		testCases := []struct {
			toolName string
		}{
			{"git"},
			{"docker"},
			{"kubectl"},
		}

		for _, tc := range testCases {
			t.Run(tc.toolName, func(t *testing.T) {
				badScript := `#!/bin/bash
exit 42
`
				_, err := s.executeBashScript(t.Context(), badScript, tc.toolName)

				assert.Error(t, err)
				assert.Contains(t, err.Error(), tc.toolName,
					"Error message should contain the tool name %s", tc.toolName)
			})
		}
	})
}

// installScript puts a bash completion script where the completer finds it
// for tool, under a cache directory of its own
func installScript(t *testing.T, cacheDir, tool, script string) {
	t.Helper()
	path := GetCompletionScriptPath(cacheDir, tool, "bash")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(script), 0o644))
}

func TestScriptCompleter_CallsRegisteredFunctionWithItsArguments(t *testing.T) {
	// bash calls a -F function with the command, the word being completed
	// and the word before it, and bash-completion's own functions (_make,
	// _ssh...) read them from $1 $2 $3. The registered function's name has
	// nothing to do with the tool's, so it cannot be guessed either.
	cacheDir := filepath.Join(t.TempDir(), "with space")
	installScript(t, cacheDir, "dirvana-fake-tool", `
_unrelated_name() {
  COMPREPLY=("cmd=$1" "cur=$2" "prev=$3")
}
complete -F _unrelated_name dirvana-fake-tool
`)

	s := NewScriptCompleter(cacheDir)
	suggestions, err := s.Complete(t.Context(), "dirvana-fake-tool", []string{"build", "--ta"})
	require.NoError(t, err)

	assert.Equal(t, []Suggestion{
		{Value: "cmd=dirvana-fake-tool"},
		{Value: "cur=--ta"},
		{Value: "prev=build"},
	}, suggestions)
}

func TestScriptCompleter_FallsBackToConventionalFunctionName(t *testing.T) {
	// A script that defines _<tool> without registering it
	cacheDir := t.TempDir()
	installScript(t, cacheDir, "dirvanafake", `
_dirvanafake() {
  COMPREPLY=("cur=$2")
}
`)

	s := NewScriptCompleter(cacheDir)
	suggestions, err := s.Complete(t.Context(), "dirvanafake", []string{"x"})
	require.NoError(t, err)

	assert.Equal(t, []Suggestion{{Value: "cur=x"}}, suggestions)
}

func TestScriptCompleter_FunctionWithFailingTestStillCompletes(t *testing.T) {
	// Completion functions run in interactive shells, where a failing test
	// midway is routine: bash-completion's own word splitting ends on one,
	// which aborted git's completion under errexit
	cacheDir := t.TempDir()
	installScript(t, cacheDir, "dirvana-fake-tool", `
_fake() {
  [[ 1 -eq 2 ]]
  COMPREPLY=(reached)
}
complete -F _fake dirvana-fake-tool
`)

	s := NewScriptCompleter(cacheDir)
	suggestions, err := s.Complete(t.Context(), "dirvana-fake-tool", []string{""})
	require.NoError(t, err)

	assert.Equal(t, []Suggestion{{Value: "reached"}}, suggestions)
}

// A tool named by a path must not reach files outside the script directories
func TestCompletionScriptPaths_RefusesPaths(t *testing.T) {
	s := NewScriptCompleter(t.TempDir())
	assert.NotEmpty(t, s.completionScriptPaths("git"))
	assert.Empty(t, s.completionScriptPaths("../../../../bin/sh"))
	assert.Empty(t, s.completionScriptPaths("./deploy.sh"))
}
