package completion

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// DetectionInfo contains information about the detection cache
type DetectionInfo struct {
	Path     string
	Size     int64
	Commands map[string]string // command -> source type
}

// RegistryInfo contains information about the completion registry
type RegistryInfo struct {
	Path       string
	Size       int64
	ToolsCount int
}

// ScriptInfo contains information about a downloaded completion script
type ScriptInfo struct {
	Tool string
	Path string
	Size int64
}

// GetDetectionCacheInfo returns information about the detection cache
func GetDetectionCacheInfo(cacheDir string) (*DetectionInfo, error) {
	path := detectionCachePath(cacheDir)

	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil // No cache yet
		}
		return nil, err
	}

	result := &DetectionInfo{
		Path:     path,
		Size:     info.Size(),
		Commands: make(map[string]string),
	}

	// Load detected commands
	data, err := os.ReadFile(path)
	if err != nil {
		return result, nil // Return partial info
	}

	var detections map[string]CacheEntry
	if err := json.Unmarshal(data, &detections); err != nil {
		return result, nil // Return partial info
	}

	for cmd, entry := range detections {
		result.Commands[cmd] = entry.CompleterType
	}

	return result, nil
}

// GetRegistryInfo returns information about the completion registry
func GetRegistryInfo(cacheDir string) (*RegistryInfo, error) {
	registryPath := getRegistryPath(cacheDir, DefaultRegistryVersion)

	info, err := os.Stat(registryPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil // No registry yet
		}
		return nil, err
	}

	result := &RegistryInfo{
		Path: registryPath,
		Size: info.Size(),
	}

	// An unreadable registry still gets its path and size reported
	if reg, _, err := readRegistryFile(registryPath); err == nil {
		result.ToolsCount = len(reg.Tools)
	}

	return result, nil
}

// GetDownloadedScripts returns information about downloaded completion scripts
func GetDownloadedScripts(cacheDir string) ([]ScriptInfo, error) {
	bashScriptsPath := completionScriptsDir(cacheDir, "bash")

	entries, err := os.ReadDir(bashScriptsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil // No scripts yet
		}
		return nil, err
	}

	var scripts []ScriptInfo
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		scriptPath := filepath.Join(bashScriptsPath, entry.Name())
		info, err := os.Stat(scriptPath)
		if err != nil {
			continue
		}

		scripts = append(scripts, ScriptInfo{
			Tool: entry.Name(),
			Path: scriptPath,
			Size: info.Size(),
		})
	}

	return scripts, nil
}
