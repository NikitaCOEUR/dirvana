// Package core implements the orchestration engine behind the dirvana
// commands: resolving which configs are active for a directory and keeping
// the merged view cached for the export, exec and completion hot paths.
package core

import (
	"github.com/NikitaCOEUR/dirvana/internal/config"
)

// ConfigProvider is the subset of config.Loader used to walk the hierarchy
type ConfigProvider interface {
	FindConfigs(dir string) []string
	IsLocalOnly(dir string) bool
}

// AuthorizedConfigDirs returns the directories at or above dir that hold a
// config the user authorized, from root to leaf. It reads no config file.
func AuthorizedConfigDirs(dir string, auth config.AuthChecker, configProvider ConfigProvider) []string {
	if dir == "" {
		return []string{}
	}

	dirs := []string{}
	for _, configDir := range configProvider.FindConfigs(dir) {
		if auth != nil {
			if allowed, err := auth.IsAllowed(configDir); err != nil || !allowed {
				continue
			}
		}
		dirs = append(dirs, configDir)
	}
	return dirs
}

// ActiveConfigChain returns the list of directories whose configs should be
// active for the given directory, respecting authorization and local_only
// flags. Returns directories in order from root to leaf.
//
// Telling local_only means parsing every config of the hierarchy: code that
// only has to notice a change uses AuthorizedConfigDirs.
func ActiveConfigChain(dir string, auth config.AuthChecker, configProvider ConfigProvider) []string {
	chain := []string{}
	for _, configDir := range AuthorizedConfigDirs(dir, auth, configProvider) {
		if configProvider.IsLocalOnly(configDir) {
			// Everything above a local_only config is discarded
			chain = chain[:0]
		}
		chain = append(chain, configDir)
	}
	return chain
}

// ShellApprovalDir returns the directory on which the consent for the env sh:
// commands of an active chain is recorded: the deepest config of the chain.
//
// The commands come from merging the whole chain, so every directory below
// that config runs the very same set. Recording the consent on the working
// directory instead would leave a subdirectory without any entry - and
// therefore without any prompt - while the parent's commands run there.
// Returns "" for an empty chain, where there is nothing to consent to.
func ShellApprovalDir(chain []string) string {
	if len(chain) == 0 {
		return ""
	}
	return chain[len(chain)-1]
}
