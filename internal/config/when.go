package config

import "errors"

// When represents conditions that must be met for an alias to execute
type When struct {
	// Atomic conditions (syntactic sugar for single condition)
	File    string // Path to file that must exist (supports env var expansion)
	Var     string // Environment variable that must be set and non-empty
	Dir     string // Path to directory that must exist (supports env var expansion)
	Command string // Command that must exist in PATH

	// Composite conditions
	All []When // All conditions must be true (AND)
	Any []When // At least one condition must be true (OR)

	// Unreadable says what in the file could not be made into a condition.
	// It stays with the alias: a guard that cannot be read must stop the
	// command, not let it through unguarded.
	Unreadable string `json:",omitempty"`
}

// Check reports what makes this level of the conditions unusable, the nested
// ones aside
func (w *When) Check() error {
	atomic := w.File != "" || w.Var != "" || w.Dir != "" || w.Command != ""
	hasAll, hasAny := len(w.All) > 0, len(w.Any) > 0

	switch {
	case w.Unreadable != "":
		return errors.New(w.Unreadable)
	case !atomic && !hasAll && !hasAny:
		return errors.New("when block must specify at least one condition")
	case atomic && (hasAll || hasAny):
		return errors.New("cannot mix atomic conditions (file, var, dir, command) with composite conditions (all, any) at the same level")
	case hasAll && hasAny:
		return errors.New("cannot have both 'all' and 'any' at the same level")
	}
	return nil
}
