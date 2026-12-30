// Package status provides status information collection and display for Dirvana.
package status

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/NikitaCOEUR/dirvana/internal/auth"
	"github.com/NikitaCOEUR/dirvana/internal/cache"
	"github.com/NikitaCOEUR/dirvana/internal/completion"
	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/NikitaCOEUR/dirvana/internal/core"
	"github.com/NikitaCOEUR/dirvana/internal/setup"
	shellpkg "github.com/NikitaCOEUR/dirvana/internal/shell"
	"github.com/NikitaCOEUR/dirvana/pkg/version"
)

// CollectAll gathers all status information from the current directory
func CollectAll(cachePath, authPath string) (*Data, error) {
	data := &Data{
		Aliases:             make(map[string]AliasInfo),
		Functions:           make([]string, 0),
		EnvStatic:           make(map[string]string),
		EnvShell:            make(map[string]EnvShellInfo),
		Flags:               make([]string, 0),
		LocalConfigs:        make([]FileInfo, 0),
		CompletionScripts:   make([]CompletionScriptInfo, 0),
		CompletionOverrides: make(map[string]string),
		CachePath:           cachePath,
		AuthPath:            authPath,
		Version:             version.Version,
	}

	// Get current directory
	currentDir, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("failed to get current directory: %w", err)
	}
	data.CurrentDir = currentDir

	// Collect system info
	collectSystemInfo(data)

	// Initialize components
	cacheObj, err := cache.New(cachePath)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize cache: %w", err)
	}

	authMgr, err := auth.New(authPath)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize auth: %w", err)
	}

	// Collect config hierarchy info from config module
	hierarchyInfo, err := GetHierarchyInfo(currentDir, authMgr)
	if err != nil {
		return nil, fmt.Errorf("failed to get config hierarchy: %w", err)
	}

	// Set global config info
	data.GlobalConfig = hierarchyInfo.GlobalConfig

	// Set local configs info
	data.LocalConfigs = hierarchyInfo.LocalConfigs

	// Only local configs are authorized. The global one comes along with them
	// and does nothing alone, so there is nothing to allow where it is alone.
	hasConfigs := len(data.LocalConfigs) > 0
	data.HasAnyConfig = hasConfigs

	loader := config.New()
	if hasConfigs {
		// Authorized means what the export does: something of the hierarchy
		// gets loaded here. Asking about the current directory alone would
		// call a subdirectory of an authorized project unauthorized.
		chain := core.ActiveConfigChain(currentDir, authMgr, loader)
		data.Authorized = len(chain) > 0

		if data.Authorized {
			details := GetConfigDetails(hierarchyInfo.MergedConfig, authMgr, core.ShellApprovalDir(chain))
			data.Aliases = details.Aliases
			data.Functions = details.Functions
			data.EnvStatic = details.EnvStatic
			data.EnvShell = details.EnvShell
			data.EnvLists = details.EnvLists
			data.Flags = details.Flags

			// Get completion overrides
			data.CompletionOverrides = GetCompletionOverrides(hierarchyInfo.MergedConfig)
		}
	} else {
		// No configs, authorization is not applicable
		data.Authorized = true
	}

	// Always collect cache info
	collectCacheInfo(data, cacheObj, currentDir, loader, authMgr)

	// Collect completion info
	collectCompletionInfo(data)

	return data, nil
}

func collectSystemInfo(data *Data) {
	// Same detection the rest of dirvana uses, so status cannot disagree with
	// the hook about which shell is running. DetectRaw leaves the answer empty
	// rather than falling back to bash, which is what we want to report here.
	data.Shell = shellpkg.DetectRaw("auto")
	if data.Shell == "" {
		return
	}

	// Ask the installer itself: it knows where each shell keeps its hook,
	// whichever way it was installed, and whether that hook still matches
	// this dirvana.
	hook, err := setup.InspectHook(data.Shell)
	if err != nil {
		return
	}

	data.RCFile = hook.RCFile
	data.HookFile = hook.File
	data.HookInstalled = hook.Installed
	data.HookOutdated = hook.Outdated
	data.HookBroken = hook.Broken
	data.HookBinary = hook.BinaryPath
}

func collectCacheInfo(data *Data, cacheObj *cache.Cache, currentDir string, loader *config.Loader, authMgr *auth.Auth) {
	// Get cache file info from cache module
	cacheInfo, err := cache.GetCacheInfo(data.CachePath)
	if err == nil && cacheInfo != nil {
		data.CacheFileSize = cacheInfo.Size
		data.CacheTotalEntries = cacheInfo.TotalEntries
	}

	// Check current directory cache status, the way export and exec judge
	// it: comparing the leaf config alone calls every merged hierarchy stale
	if len(data.LocalConfigs) > 0 {
		if entry, ok := cacheObj.Get(currentDir); ok && core.EntryUpToDate(entry, currentDir, loader, authMgr) {
			data.CacheValid = true
			data.CacheUpdated = entry.Timestamp
			data.CacheLocalOnly = entry.LocalOnly
		}
	}
}

func collectCompletionInfo(data *Data) {
	cacheDir := filepath.Dir(data.CachePath)

	// Get detection cache info from completion module
	if detectionInfo, err := completion.GetDetectionCacheInfo(cacheDir); err == nil && detectionInfo != nil {
		data.CompletionDetection = &CompletionDetectionInfo{
			Path:     detectionInfo.Path,
			Size:     detectionInfo.Size,
			Commands: detectionInfo.Commands,
		}
	}

	// Get registry info from completion module
	if registryInfo, err := completion.GetRegistryInfo(cacheDir); err == nil && registryInfo != nil {
		data.CompletionRegistry = &CompletionRegistryInfo{
			Path:       registryInfo.Path,
			Size:       registryInfo.Size,
			ToolsCount: registryInfo.ToolsCount,
		}
	}

	// Get downloaded scripts from completion module
	if scripts, err := completion.GetDownloadedScripts(cacheDir); err == nil && scripts != nil {
		for _, script := range scripts {
			data.CompletionScripts = append(data.CompletionScripts, CompletionScriptInfo{
				Tool: script.Tool,
				Path: script.Path,
				Size: script.Size,
			})
		}
	}
}
