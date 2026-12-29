package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/NikitaCOEUR/dirvana/internal/config"
)

// Init creates a sample .dirvana.yml config file in the current directory or global config
func Init(global bool) error {
	var configPath string

	if global {
		// Create global config
		globalPath, err := prepareGlobalConfigPath()
		if err != nil {
			return err
		}
		configPath = globalPath
	} else {
		// Create local config
		currentDir, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("failed to get current directory: %w", err)
		}
		configPath = filepath.Join(currentDir, ".dirvana.yml")
	}

	// Check if config already exists
	if _, err := os.Stat(configPath); err == nil {
		return fmt.Errorf("config file already exists: %s", configPath)
	}

	if err := os.WriteFile(configPath, []byte(sampleConfig), 0o644); err != nil {
		return fmt.Errorf("failed to create config file: %w", err)
	}

	if global {
		fmt.Printf("Created global config: %s\n", configPath)
		fmt.Println("\nNext steps:")
		fmt.Println("  1. Edit the config file to suit your needs")
		fmt.Println("  2. Run 'dirvana edit --global' to edit the global config")
		fmt.Println("  3. The global config applies in every authorized project, under its own config")
	} else {
		fmt.Printf("Created sample config: %s\n", configPath)
		fmt.Println("\nNext steps:")
		fmt.Println("  1. Edit the config file to suit your needs")
		fmt.Println("  2. Run 'dirvana allow' to authorize this directory")
		fmt.Println("  3. Run 'dirvana setup' to install the shell hook")
	}

	return nil
}

// prepareGlobalConfigPath returns the path of the global config file, creating
// the directory that holds it
func prepareGlobalConfigPath() (string, error) {
	configPath, err := config.GetGlobalConfigPath()
	if err != nil {
		return "", fmt.Errorf("failed to get global config path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(configPath), 0o755); err != nil {
		return "", fmt.Errorf("failed to create config directory: %w", err)
	}
	return configPath, nil
}
