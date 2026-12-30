package completion

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// EnvCompleter handles tools that use environment variable-based completion protocol
// This protocol is used by terraform, consul, vault, nomad, and other HashiCorp tools
// The tool is called with COMP_LINE and COMP_POINT environment variables
type EnvCompleter struct{}

// NewEnvCompleter creates a new environment-based completer
func NewEnvCompleter() *EnvCompleter {
	return &EnvCompleter{}
}

// Supports checks if the tool supports env-based completion protocol by testing it
// We verify by checking that it returns actual suggestions
func (e *EnvCompleter) Supports(ctx context.Context, tool string, _ []string) bool {
	// Test if the tool responds to COMP_LINE environment variable (with timeout)
	env := append(os.Environ(),
		"COMP_LINE="+tool+" ",
		"COMP_POINT=0",
	)
	output, err := execWithTimeoutAndEnv(ctx, env, tool)
	if err != nil {
		return false
	}

	// Every line must look like a suggestion, a simple word or path.
	// Deliberately strict: tools that ignore COMP_LINE print their usage/help text, so a single help-like line
	// must disqualify the tool entirely.
	suggestions := parseCompletionOutput(output, false)
	for _, s := range suggestions {
		// Help text usually has 3+ words or contains colons/special markers
		if len(strings.Fields(s.Value)) >= 3 || strings.Contains(s.Value, ":") || strings.Contains(s.Value, "Usage") {
			return false
		}
	}
	return len(suggestions) > 0
}

// probeMarker is the variable a program speaking this protocol reads
func (e *EnvCompleter) probeMarker() string { return "COMP_LINE" }

// Complete uses the environment variable protocol to get suggestions
func (e *EnvCompleter) Complete(ctx context.Context, tool string, args []string) ([]Suggestion, error) {
	// Build the COMP_LINE (the full command line)
	compLine := tool
	if len(args) > 0 {
		compLine += " " + strings.Join(args, " ")
	}

	// COMP_POINT is the cursor position (end of line for now)
	compPoint := len(compLine)

	// Call the tool with completion environment variables (with timeout)
	env := append(os.Environ(),
		"COMP_LINE="+compLine,
		fmt.Sprintf("COMP_POINT=%d", compPoint),
	)

	output, err := execWithTimeoutAndEnv(ctx, env, tool)
	if err != nil {
		return nil, err
	}

	// One suggestion per line, no descriptions
	suggestions := parseCompletionOutput(output, false)
	sortSuggestions(suggestions)
	return suggestions, nil
}
