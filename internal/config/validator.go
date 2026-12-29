package config

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
)

// ValidationError represents a validation error with details
type ValidationError struct {
	Field   string
	Message string
}

// ValidationResult contains the results of config validation
type ValidationResult struct {
	Valid  bool
	Errors []ValidationError
}

// Validate validates a config file
func Validate(path string) (*ValidationResult, error) {
	result := &ValidationResult{
		Valid:  true,
		Errors: []ValidationError{},
	}

	// Check if file exists
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil, fmt.Errorf("config file not found: %s", path)
	}

	// Try to load the config
	loader := New()
	cfg, err := loader.Load(path)
	if err != nil {
		result.Valid = false
		result.Errors = append(result.Errors, ValidationError{
			Field:   "syntax",
			Message: fmt.Sprintf("Failed to parse config: %v", err),
		})
		return result, nil
	}

	fail := func(field, format string, args ...any) {
		result.Valid = false
		result.Errors = append(result.Errors, ValidationError{Field: field, Message: fmt.Sprintf(format, args...)})
	}

	// Names are visited in order, so the same file always gives the same report

	// Check for name conflicts between aliases and functions
	for _, name := range slices.Sorted(maps.Keys(cfg.Aliases)) {
		if _, exists := cfg.Functions[name]; exists {
			fail("aliases/"+name, "Name conflict: '%s' is defined as both an alias and a function", name)
		}
	}

	// Validate environment variables
	for _, name := range slices.Sorted(maps.Keys(cfg.Env)) {
		switch v := cfg.Env[name].(type) {
		case map[string]interface{}:
			if val, ok := v["value"].(float64); ok {
				fail("env/"+name, unquotedEnvValue, val)
			}
			// Shell-based env var
			if sh, ok := v["sh"].(string); ok {
				// A folded block scalar (sh: >) ends with a newline that is
				// not part of the command
				sh = strings.TrimSpace(sh)
				if sh == "" {
					fail("env/"+name, "Shell command is empty")
				}
				// Basic validation: check for obviously invalid commands
				if strings.Contains(sh, "\n") {
					fail("env/"+name, "Shell command contains newlines (multiline commands not supported)")
				}
			}
		case float64:
			// Load turns integers and booleans into strings, not decimals
			fail("env/"+name, unquotedEnvValue, v)
		}
	}

	// Validate aliases are not empty
	for _, name := range slices.Sorted(maps.Keys(cfg.Aliases)) {
		var cmd string
		switch v := cfg.Aliases[name].(type) {
		case string:
			cmd = v
		case map[string]interface{}:
			cmd, _ = v["command"].(string)
		}
		if strings.TrimSpace(cmd) == "" {
			fail("aliases/"+name, "Alias command is empty")
		}
	}

	// Validate functions are not empty
	for _, name := range slices.Sorted(maps.Keys(cfg.Functions)) {
		if strings.TrimSpace(cfg.Functions[name]) == "" {
			fail("functions/"+name, "Function body is empty")
		}
	}

	return result, nil
}

// unquotedEnvValue reports an env value Load could not turn into the string
// the user meant (a decimal such as 1.20, which parses as 1.2)
const unquotedEnvValue = "Value %v must be quoted to keep it as written (an unquoted 1.20 reads as 1.2)"
