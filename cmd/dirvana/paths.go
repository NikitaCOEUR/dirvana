package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/NikitaCOEUR/dirvana/internal/shell"
)

// appPaths holds the XDG-resolved state locations: a directory for the cache,
// a file for the authorizations
type appPaths struct {
	cache string
	auth  string
}

// resolvePaths computes the cache and auth paths from XDG directories, those
// of the user whatever the project loaded in this shell sets them to
func resolvePaths() appPaths {
	cacheHome := shell.UserEnv("XDG_CACHE_HOME")
	if cacheHome == "" {
		home := shell.UserEnv("HOME")
		cacheHome = filepath.Join(home, ".cache")
	}

	dataHome := shell.UserEnv("XDG_DATA_HOME")
	if dataHome == "" {
		home := shell.UserEnv("HOME")
		dataHome = filepath.Join(home, ".local", "share")
	}

	return appPaths{
		cache: filepath.Join(cacheHome, "dirvana", "contexts"),
		auth:  filepath.Join(dataHome, "dirvana", "authorized_v2.json"),
	}
}

// targetPathOrCwd returns the first positional argument resolved to an
// absolute path, or the current directory when no argument is given
func targetPathOrCwd(arg string) (string, error) {
	if arg == "" {
		currentDir, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("failed to get current directory: %w", err)
		}
		return currentDir, nil
	}

	abs, err := filepath.Abs(arg)
	if err != nil {
		return "", fmt.Errorf("failed to resolve path: %w", err)
	}
	return abs, nil
}
