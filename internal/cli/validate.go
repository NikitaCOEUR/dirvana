package cli

import (
	"fmt"
	"os"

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

	result, err := config.Validate(configPath)
	if err != nil {
		return err
	}

	for _, hint := range result.Hints {
		fmt.Printf("💡 [%s] %s\n", hint.Field, hint.Message)
	}
	if len(result.Hints) > 0 {
		fmt.Println()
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
