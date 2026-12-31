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
	NoSpace     bool   // More is to be typed right after it
}

// answer is what a completer has to say about a command line
type answer struct {
	suggestions []Suggestion
	// noFiles says that a file name is not expected there either
	noFiles bool
}

// answerer is implemented by the completers whose protocol tells more than
// the suggestions
type answerer interface {
	answer(ctx context.Context, tool string, args []string) (answer, error)
}

// ask gets the answer of any completer
func ask(ctx context.Context, c Completer, tool string, args []string) (answer, error) {
	if c, ok := c.(answerer); ok {
		return c.answer(ctx, tool, args)
	}
	suggestions, err := c.Complete(ctx, tool, args)
	return answer{suggestions: suggestions}, err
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
// The engine runs the completers together and cancels ctx once it has its
// answer, so the tool runs they start must be bound to it: that is what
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
	NoFiles     bool   // File names are not to be offered in their place
}
