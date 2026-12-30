package config

import (
	"errors"
	"fmt"
	"os"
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
	// Hints is advice, which leaves the file valid
	Hints []ValidationError
}

// Validate reports everything Load would leave out of a config file, or
// refuse it for. The error is for a file that cannot be read at all.
func Validate(path string) (*ValidationResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("config file not found: %s", path)
		}
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	cfg, problems, err := parse(path, data)
	var syntax *syntaxError
	switch {
	case errors.As(err, &syntax):
		problems = []ValidationError{{Field: "syntax", Message: err.Error()}}
	case err != nil && len(problems) == 0:
		return nil, err
	}
	result := &ValidationResult{Valid: len(problems) == 0, Errors: problems}
	if cfg != nil {
		result.Hints = cfg.hints()
	}
	return result, nil
}
