// Package version contains version information for Dirvana.
package version

import (
	"runtime/debug"
	"strings"
)

// unset is the version of a binary built without the release's linker flags
const unset = "dev"

var (
	// Version is the current version of Dirvana.
	Version = unset
	// BuildTime is the time when the binary was built.
	BuildTime = "unknown"
	// GitCommit is the git commit hash of the build.
	GitCommit = "unknown"
)

func init() {
	if Version != unset {
		return
	}
	// go install sets no flag, but records the module's version. Without it,
	// a cache written by another version would pass for this one's.
	if info, ok := debug.ReadBuildInfo(); ok {
		Version = fromModule(info.Main.Version)
	}
}

// fromModule names a module version the way releases do
func fromModule(module string) string {
	if module == "" || module == "(devel)" {
		return unset
	}
	return strings.TrimPrefix(module, "v")
}
