package shell

import (
	"os"
	"strings"
)

// LoadedVar names the environment variable saying which configuration the
// session has, whole. It is set after everything else and dropped before
// anything changes: a load cut short leaves none, and the next cd starts
// over.
const LoadedVar = "DIRVANA_LOADED"

// Loaded identifies the configuration a session was given
type Loaded struct {
	// Fingerprint changes with anything that would change the generated
	// code: the directories, their config files, dirvana itself
	Fingerprint string
	// Digest is what the configuration came to (config.Config.Digest), when
	// the same files can give something else on another cd: they hold
	// templates or commands. Empty when they cannot.
	Digest string
}

// SessionLoaded reads what the session was given, the zero value when unknown
func SessionLoaded() Loaded {
	fingerprint, digest, _ := strings.Cut(os.Getenv(LoadedVar), ":")
	return Loaded{Fingerprint: fingerprint, Digest: digest}
}

// Has reports whether l is known to come from the files other identifies
func (l Loaded) Has(other Loaded) bool {
	return other.Fingerprint != "" && l.Fingerprint == other.Fingerprint
}

// GenerateLoaded generates the code recording l, to run last
func GenerateLoaded(l Loaded, shell string) string {
	value := l.Fingerprint
	if l.Digest != "" {
		value += ":" + l.Digest
	}
	return exportLine(shell, LoadedVar, value) + "\n"
}

// GenerateUnloaded generates the code dropping the record, to run first, or
// nothing when the session has none
func GenerateUnloaded(shell string) string {
	if _, ok := os.LookupEnv(LoadedVar); !ok {
		return ""
	}
	return unsetLine(shell, LoadedVar) + "\n"
}
