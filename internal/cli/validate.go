package cli

import (
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/NikitaCOEUR/dirvana/internal/condition"
	"github.com/NikitaCOEUR/dirvana/internal/config"
)

// Validate validates a Dirvana configuration file
func Validate(configPath string) error {
	// If no path provided, look for config in current directory
	if configPath == "" {
		currentDir, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("failed to get current directory: %w", err)
		}

		// Try to find a config file
		configPath = config.FindConfigInDir(currentDir)

		if configPath == "" {
			return fmt.Errorf("no config file found in current directory")
		}
	}

	fmt.Printf("Validating: %s\n\n", configPath)

	// Read file content for schema validation
	content, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("failed to read config file: %w", err)
	}

	// First validate with JSON Schema
	result, err := config.ValidateWithSchema(configPath, content)
	if err != nil {
		return err
	}

	// If schema validation passes, run additional custom validations
	if result.Valid {
		customResult, err := config.Validate(configPath)
		if err != nil {
			return err
		}
		result.Errors = append(result.Errors, customResult.Errors...)
		if customResult.Valid {
			whenErrors, err := validateConditions(configPath)
			if err != nil {
				return err
			}
			result.Errors = append(result.Errors, whenErrors...)
		}
		result.Valid = len(result.Errors) == 0
	}

	if result.Valid {
		fmt.Println("✅ Configuration is valid!")
		return nil
	}

	// Display errors
	fmt.Println("❌ Configuration has errors:")
	for i, validationErr := range result.Errors {
		fmt.Printf("%d. [%s] %s\n", i+1, validationErr.Field, validationErr.Message)
	}

	fmt.Printf("\nFound %d error(s)\n", len(result.Errors))

	// Return non-zero exit code
	return fmt.Errorf("validation failed")
}

// validateConditions reports the when: blocks exec would refuse, such as one
// mixing file: with all:, which the schema lets through
func validateConditions(configPath string) ([]config.ValidationError, error) {
	cfg, err := config.New().Load(configPath)
	if err != nil {
		return nil, err
	}

	var errs []config.ValidationError
	aliases := cfg.GetAliases()
	for _, name := range slices.Sorted(maps.Keys(aliases)) {
		if aliases[name].When == nil {
			continue
		}
		if _, err := condition.Parse(aliases[name].When); err != nil {
			errs = append(errs, config.ValidationError{Field: "aliases/" + name + "/when", Message: err.Error()})
		}
	}
	return errs, nil
}
