// Package completion provides a pluggable completion system with multiple strategies.
package completion

import (
	"context"
	"slices"
	"strings"
)

// Suggestion represents a single completion suggestion
type Suggestion struct {
	Value       string // The actual value to complete
	Description string // Optional description/help text
}

// sortSuggestions orders suggestions by value, as a shell does with the
// answers of a tool that does not ask for its own order to be kept
func sortSuggestions(suggestions []Suggestion) {
	slices.SortStableFunc(suggestions, func(a, b Suggestion) int {
		return strings.Compare(a.Value, b.Value)
	})
}

// Completer defines the interface for completion strategies.
//
// The engine races the completers and cancels ctx as soon as one of them
// answers, so the tool runs they start must be bound to it: that is what
// lets the first answer be returned without waiting for the slower probes.
// ctx also carries the directory those runs start in (see withWorkDir).
type Completer interface {
	// Supports returns true if this completer can handle the given tool
	Supports(ctx context.Context, tool string, args []string) bool

	// Complete returns completion suggestions for the given tool and arguments
	// Returns suggestions in the order to show them, or an error if failed
	Complete(ctx context.Context, tool string, args []string) ([]Suggestion, error)
}

// Result represents the result of a completion attempt
type Result struct {
	Suggestions []Suggestion
	Source      string // Which completer provided these suggestions
}
