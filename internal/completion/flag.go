package completion

import (
	"context"
	"slices"
	"strings"
)

// FlagCompleter handles tools that use --generate-shell-completion flag
// This is used by tools built with github.com/urfave/cli and similar frameworks
type FlagCompleter struct {
	flag string // the flag asking for suggestions
}

// NewFlagCompleter creates a new flag-based completer, for urfave/cli v3
func NewFlagCompleter() *FlagCompleter {
	return &FlagCompleter{flag: "--generate-shell-completion"}
}

// newFlagV2Completer is the same for urfave/cli v1 and v2
func newFlagV2Completer() *FlagCompleter {
	return &FlagCompleter{flag: "--generate-bash-completion"}
}

// Supports checks if the tool supports --generate-shell-completion
// We verify by checking that it returns a simple list of words
func (f *FlagCompleter) Supports(ctx context.Context, tool string, _ []string) bool {
	// Test if tool accepts --generate-shell-completion (with timeout)
	output, err := execWithTimeout(ctx, tool, f.flag)

	// If command failed or returned nothing, doesn't support
	if err != nil || len(output) == 0 {
		return false
	}

	// Every line must read as a suggestion: help text does not
	suggestions := parseFlagOutput(output)
	for _, suggestion := range suggestions {
		if len(strings.Fields(suggestion.Value)) != 1 {
			return false
		}
	}
	return len(suggestions) > 0
}

// parseFlagOutput parses what urfave/cli prints: "name:description" lines, or
// the name alone when there is no description
func parseFlagOutput(output []byte) []Suggestion {
	suggestions := parseCompletionOutput(output, false)
	for i := range suggestions {
		s := &suggestions[i]
		s.Value, s.Description, _ = strings.Cut(s.Value, ":")
	}
	return suggestions
}

// probeMarker is the flag, without the dashes the library adds to it
func (f *FlagCompleter) probeMarker() string { return strings.TrimLeft(f.flag, "-") }

// Complete uses --generate-shell-completion to get suggestions
func (f *FlagCompleter) Complete(ctx context.Context, tool string, args []string) ([]Suggestion, error) {
	// Like urfave/cli's own scripts, the word being completed is only passed
	// when it is a flag: any other would be taken for an argument already
	// given. The caller-owned slice is shared with other completers running
	// concurrently in the engine, so never append to it in place.
	if len(args) > 0 && !strings.HasPrefix(args[len(args)-1], "-") {
		args = args[:len(args)-1]
	}
	cmdArgs := slices.Concat(args, []string{f.flag})

	output, err := execWithTimeout(ctx, tool, cmdArgs...)
	if err != nil {
		return nil, err
	}

	suggestions := parseFlagOutput(output)
	sortSuggestions(suggestions)
	return suggestions, nil
}
