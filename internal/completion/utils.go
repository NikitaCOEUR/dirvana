package completion

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const (
	// DefaultCommandTimeout bounds every run of the completed tool, so a
	// tool that hangs cannot freeze the prompt. It is a safety net, not a
	// latency target: tools that query a remote API legitimately take
	// close to a second (kubectl __complete measured at ~765ms against a
	// live cluster), and cutting them short would return nothing at all.
	// It matches DownloadTimeout, the other wait the user sits through
	// during a completion.
	DefaultCommandTimeout = 2 * time.Second
	// commandWaitDelay is how long output is still awaited once the tool
	// is killed. Children it spawned (a completion script running the real
	// tool) inherit its stdout and survive the kill; without a delay the
	// read would wait for them.
	commandWaitDelay = 100 * time.Millisecond
	// MaxOutputSize is the maximum size of command output (1MB)
	MaxOutputSize = 1024 * 1024
)

// execWithTimeout executes a command with a timeout and returns its output
// This prevents hanging on slow/blocked commands
func execWithTimeout(ctx context.Context, tool string, args ...string) ([]byte, error) {
	return execWithTimeoutAndEnv(ctx, nil, tool, args...)
}

// execWithTimeoutAndEnv executes a command with a timeout and custom environment
// If env is nil, the command inherits the current process environment
func execWithTimeoutAndEnv(ctx context.Context, env []string, tool string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, DefaultCommandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.WaitDelay = commandWaitDelay
	cmd.Dir = workDir(ctx)
	if env != nil {
		cmd.Env = env
	}

	output, err := cmd.Output()
	if err != nil {
		// Check if it was a timeout
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("command timeout after %v: %w", DefaultCommandTimeout, err)
		}
		return nil, err
	}

	// Limit output size
	if len(output) > MaxOutputSize {
		return output[:MaxOutputSize], nil
	}

	return output, nil
}

// workDirKey carries the directory the tool runs bound to a context start in
type workDirKey struct{}

// withWorkDir makes the tool runs bound to the returned context start in
// dir rather than in the current directory
func withWorkDir(ctx context.Context, dir string) context.Context {
	return context.WithValue(ctx, workDirKey{}, dir)
}

// workDir is the directory set by withWorkDir, or "" for the current one
func workDir(ctx context.Context) string {
	dir, _ := ctx.Value(workDirKey{}).(string)
	return dir
}

// parseCompletionOutput parses completion output into suggestions
// If parseDescriptions is true, it will parse tab-separated descriptions
func parseCompletionOutput(output []byte, parseDescriptions bool) []Suggestion {
	// Pre-allocate with reasonable capacity to reduce reallocations
	// Most completions have at least a few suggestions
	suggestions := make([]Suggestion, 0, 16)

	scanner := bufio.NewScanner(bytes.NewReader(output))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		var suggestion Suggestion

		if parseDescriptions {
			// Parse tab-separated value and description
			parts := strings.SplitN(line, "\t", 2)
			suggestion.Value = parts[0]
			if len(parts) > 1 {
				suggestion.Description = parts[1]
			}
		} else {
			// Simple value only
			suggestion.Value = line
		}

		suggestions = append(suggestions, suggestion)
	}

	return suggestions
}

// validateSimpleOutput checks if output looks like suggestions (not help text)
// Returns true if the output appears to be a valid list of suggestions
func validateSimpleOutput(output []byte, minLines int) bool {
	if len(output) == 0 {
		return false
	}

	lines := strings.Split(string(output), "\n")
	validLines := 0

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		// Valid suggestion: single word without spaces or special chars
		// (allow hyphens and underscores for command names)
		words := strings.Fields(line)
		if len(words) == 1 {
			validLines++
		}
	}

	return validLines >= minLines
}
