package completion

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEngine_Filter(t *testing.T) {
	engine := &Engine{}

	suggestions := []Suggestion{
		{Value: "apply", Description: "Apply a configuration"},
		{Value: "annotate", Description: "Update annotations"},
		{Value: "get", Description: "Get resources"},
	}

	// Test with empty prefix (should return all)
	filtered := engine.Filter(suggestions, "")
	assert.Equal(t, 3, len(filtered))

	// Test with prefix "ap"
	filtered = engine.Filter(suggestions, "ap")
	assert.Equal(t, 1, len(filtered))
	assert.Equal(t, "apply", filtered[0].Value)

	// Test with prefix "a"
	filtered = engine.Filter(suggestions, "a")
	assert.Equal(t, 2, len(filtered))

	// Test with no matches
	filtered = engine.Filter(suggestions, "xyz")
	assert.Equal(t, 0, len(filtered))
}

func TestNewEngine(t *testing.T) {
	tmpDir := t.TempDir()
	engine := NewEngine(tmpDir)

	require.NotNil(t, engine)
	assert.Equal(t, 4, len(engine.completers)) // Cobra, Flag, Env, Script
	assert.NotNil(t, engine.detectionCache)
	assert.Equal(t, 4, len(engine.completerByName))
}

func TestEngine_Complete_NoCommand(t *testing.T) {
	tmpDir := t.TempDir()
	engine := NewEngine(tmpDir)

	result, err := engine.Complete("nonexistent-command", []string{"test"})
	assert.NoError(t, err)
	assert.NotNil(t, result)
	assert.Equal(t, 0, len(result.Suggestions))
}

func TestEngine_Complete_EmptyWords(t *testing.T) {
	tmpDir := t.TempDir()
	engine := NewEngine(tmpDir)

	result, err := engine.Complete("echo", []string{})
	assert.NoError(t, err)
	assert.NotNil(t, result)
}

// Mock completer for testing
type mockCompleter struct {
	supportsResult bool
	suggestions    []Suggestion
	err            error
	delay          time.Duration
}

func (m *mockCompleter) Supports(_ context.Context, _ string, _ []string) bool {
	return m.supportsResult
}

// Complete honours cancellation the way a real tool run bound to ctx does
func (m *mockCompleter) Complete(ctx context.Context, _ string, _ []string) ([]Suggestion, error) {
	if m.delay > 0 {
		select {
		case <-time.After(m.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return m.suggestions, m.err
}

func TestEngine_Complete_WithMockCompleter(t *testing.T) {
	tmpDir := t.TempDir()
	engine := NewEngine(tmpDir)

	// Add a mock completer that supports the tool
	mock := &mockCompleter{
		supportsResult: true,
		suggestions: []Suggestion{
			{Value: "test1", Description: "Test 1"},
			{Value: "test2", Description: "Test 2"},
		},
		err: nil,
	}

	// Replace the completers with our mock
	engine.completers = []Completer{mock}
	engine.completerByName["Mock"] = mock

	// Test successful completion
	result, err := engine.Complete("mockTool", []string{"arg1"})
	assert.NoError(t, err)
	assert.NotNil(t, result)
	assert.Equal(t, 2, len(result.Suggestions))
	assert.Equal(t, "test1", result.Suggestions[0].Value)
	assert.Equal(t, "test2", result.Suggestions[1].Value)
}

func TestEngine_Complete_WithCache(t *testing.T) {
	tmpDir := t.TempDir()
	engine := NewEngine(tmpDir)

	// Add a mock completer
	mock := &mockCompleter{
		supportsResult: true,
		suggestions: []Suggestion{
			{Value: "cached1", Description: "Cached 1"},
		},
		err: nil,
	}

	engine.completerByName["Mock"] = mock

	// Manually set cache entry
	engine.detectionCache.Set("cachedTool", "Mock")

	// Test completion with cached completer type
	result, err := engine.Complete("cachedTool", []string{"arg1"})
	assert.NoError(t, err)
	assert.NotNil(t, result)
	assert.Equal(t, 1, len(result.Suggestions))
	assert.Contains(t, result.Source, "cached")
}

func TestEngine_Complete_CacheInvalidAfterFailure(t *testing.T) {
	tmpDir := t.TempDir()
	engine := NewEngine(tmpDir)

	// Add a failing mock completer
	failingMock := &mockCompleter{
		supportsResult: true,
		suggestions:    nil,
		err:            assert.AnError,
	}

	// Add a successful mock completer
	successMock := &mockCompleter{
		supportsResult: true,
		suggestions: []Suggestion{
			{Value: "success", Description: "Success"},
		},
		err: nil,
	}

	engine.completers = []Completer{failingMock, successMock}
	engine.completerByName["FailingMock"] = failingMock

	// Set cache to failing completer
	engine.detectionCache.Set("tool", "FailingMock")

	// Should fallback to trying other completers
	result, err := engine.Complete("tool", []string{})
	assert.NoError(t, err)
	assert.NotNil(t, result)
	// Should find successMock
	assert.Equal(t, 1, len(result.Suggestions))
	assert.Equal(t, "success", result.Suggestions[0].Value)
}

func TestEngine_Complete_NoSuggestions(t *testing.T) {
	tmpDir := t.TempDir()
	engine := NewEngine(tmpDir)

	// Add a mock that supports but returns no suggestions
	mock := &mockCompleter{
		supportsResult: true,
		suggestions:    []Suggestion{},
		err:            nil,
	}

	engine.completers = []Completer{mock}

	result, err := engine.Complete("tool", []string{})
	assert.NoError(t, err)
	assert.NotNil(t, result)
	assert.Equal(t, 0, len(result.Suggestions))
	assert.Equal(t, "mock", result.Source)
	// Empty results prove nothing about the tool's protocol: not cached
	assert.False(t, engine.HasCachedDetection("tool"))
}

func TestEngine_Complete_EmptyResultDoesNotShadowSlowerCompleter(t *testing.T) {
	// Regression: a fast completer returning zero suggestions used to win
	// the race and get cached, permanently hiding the completer that
	// actually works for the tool (seen with a stub bash-completion
	// script beating kubectl's __complete protocol).
	tmpDir := t.TempDir()
	engine := NewEngine(tmpDir)

	fastEmpty := &mockCompleter{
		supportsResult: true,
		suggestions:    []Suggestion{},
	}
	slowRich := &mockCompleter{
		supportsResult: true,
		suggestions: []Suggestion{
			{Value: "get", Description: "Get resources"},
			{Value: "apply", Description: "Apply configuration"},
		},
		delay: 30 * time.Millisecond,
	}

	engine.completers = []Completer{fastEmpty, slowRich}

	result, err := engine.Complete("tool", []string{""})
	assert.NoError(t, err)
	require.NotNil(t, result)
	assert.Len(t, result.Suggestions, 2, "the slower non-empty completer must win")
	assert.Equal(t, "get", result.Suggestions[0].Value)
}

func TestEngine_Complete_SlowCompleterResultIsKept(t *testing.T) {
	// Regression: the result was sent in a select racing the engine's own
	// deadline. The buffered send is always ready, so once the deadline had
	// passed Go picked a branch at random and dropped the only answer about
	// half the time. Several runs make a coin flip show up.
	for i := range 8 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			engine := NewEngine(t.TempDir())
			engine.completers = []Completer{&mockCompleter{
				supportsResult: true,
				suggestions:    []Suggestion{{Value: "get"}},
				delay:          250 * time.Millisecond,
			}}

			result, err := engine.Complete("tool", []string{""})
			require.NoError(t, err)
			assert.Len(t, result.Suggestions, 1)
		})
	}
}

func TestEngine_Complete_FirstAnswerDoesNotWaitForSlowerProbes(t *testing.T) {
	// The winner used to be returned only once every losing probe had run
	// to its end: cancelling reached none of them, so a single TAB cost as
	// much as the slowest protocol probed.
	engine := NewEngine(t.TempDir())
	engine.completers = []Completer{
		&mockCompleter{supportsResult: true, suggestions: []Suggestion{{Value: "get"}}},
		&mockCompleter{supportsResult: true, suggestions: []Suggestion{{Value: "slow"}}, delay: 3 * time.Second},
	}

	start := time.Now()
	result, err := engine.Complete("tool", []string{""})
	require.NoError(t, err)

	assert.Equal(t, "get", result.Suggestions[0].Value)
	assert.Less(t, time.Since(start), time.Second)
}

func TestEngine_Complete_KillsLosingToolRuns(t *testing.T) {
	// The same race with real tool runs: the tool answers __complete at
	// once but hangs when probed any other way (no argument, or the
	// --generate-shell-completion flag), as an interactive tool would.
	tool := filepath.Join(t.TempDir(), "hangs-unless-complete")
	require.NoError(t, os.WriteFile(tool, []byte("#!/bin/sh\n"+
		"if [ \"$1\" = __complete ]; then printf 'get\\n:4\\n'; exit 0; fi\n"+
		"sleep 5\n"), 0o755))

	engine := NewEngine(t.TempDir())
	start := time.Now()
	result, err := engine.Complete(tool, []string{""})
	require.NoError(t, err)

	assert.Equal(t, "Cobra", result.Source)
	assert.Less(t, time.Since(start), time.Second, "the hanging probes must be killed, not awaited")
}

func TestEngine_Complete_UseKeepsDetectionAlive(t *testing.T) {
	// The TTL is there to re-detect tools nobody uses any more. A tool
	// completed every day was re-detected every day all the same, paying
	// for every protocol probe again.
	cacheDir := t.TempDir()
	stale := map[string]CacheEntry{"tool": {CompleterType: "Mock", Timestamp: time.Now().Add(-23 * time.Hour)}}
	data, err := json.Marshal(stale)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(cacheDir, "completion-detection.json"), data, 0o600))

	engine := NewEngine(cacheDir)
	engine.completerByName["Mock"] = &mockCompleter{supportsResult: true, suggestions: []Suggestion{{Value: "get"}}}
	result, err := engine.Complete("tool", []string{""})
	require.NoError(t, err)
	require.Equal(t, "Mock (cached)", result.Source)

	reloaded := NewDetectionCache(filepath.Join(cacheDir, "completion-detection.json"))
	assert.WithinDuration(t, time.Now(), reloaded.cache["tool"].Timestamp, time.Minute,
		"a detection in use must not age out")
}

func TestEngine_getCompleterType(t *testing.T) {
	cobra := NewCobraCompleter()
	flag := NewFlagCompleter()
	env := NewEnvCompleter()
	script := NewScriptCompleter("")

	assert.Equal(t, "Cobra", getCompleterType(cobra))
	assert.Equal(t, "Flag", getCompleterType(flag))
	assert.Equal(t, "Env", getCompleterType(env))
	assert.Equal(t, "Script", getCompleterType(script))
}

func TestEngine_HasCachedDetection(t *testing.T) {
	tmpDir := t.TempDir()
	engine := NewEngine(tmpDir)

	// Initially no cache
	assert.False(t, engine.HasCachedDetection("testTool"))

	// Add a mock completer that supports the tool
	mock := &mockCompleter{
		supportsResult: true,
		suggestions: []Suggestion{
			{Value: "option1", Description: "Test option 1"},
		},
		err: nil,
	}

	// Replace the completers with our mock
	engine.completers = []Completer{mock}
	engine.completerByName["Mock"] = mock

	// Simulate caching by completing (which caches)
	_, _ = engine.Complete("testTool", []string{})

	// Now should have cached detection
	assert.True(t, engine.HasCachedDetection("testTool"))
}
