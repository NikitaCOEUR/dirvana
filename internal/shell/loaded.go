package shell

import (
	"os"
	"slices"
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
	// Refresh names the variables to compute again on every cd. Only names:
	// their commands come from the config, which has to be authorized.
	Refresh []string
}

// SessionLoaded reads what the session was given, the zero value when unknown
func SessionLoaded() Loaded {
	fields := strings.Split(os.Getenv(LoadedVar), ":")
	loaded := Loaded{Fingerprint: fields[0]}
	if len(fields) > 1 {
		loaded.Refresh = fields[1:]
	}
	return loaded
}

// Has reports whether l is known to be what other identifies
func (l Loaded) Has(other Loaded) bool {
	return other.Fingerprint != "" && l.Fingerprint == other.Fingerprint
}

// GenerateLoaded generates the code recording l, to run last
func GenerateLoaded(l Loaded, shell string) string {
	return exportLine(shell, LoadedVar, strings.Join(append([]string{l.Fingerprint}, l.Refresh...), ":")) + "\n"
}

// GenerateUnloaded generates the code dropping the record, to run first, or
// nothing when the session has none
func GenerateUnloaded(shell string) string {
	if _, ok := os.LookupEnv(LoadedVar); !ok {
		return ""
	}
	return unsetLine(shell, LoadedVar) + "\n"
}

// Only is the state reduced to the given variables
func (s State) Only(envVars []string) State {
	only := State{Env: make(map[string]*string), recorded: s.recorded}
	for name, origin := range s.Env {
		if slices.Contains(envVars, name) {
			only.Env[name] = origin
		}
	}
	return only
}
