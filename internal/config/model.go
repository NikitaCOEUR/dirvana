package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

// Config is a dirvana configuration as the rest of dirvana uses it: every
// value has its final type, templates are expanded, and what no shell could
// hold is gone. decode builds it from a file, Merge from two others.
type Config struct {
	Aliases      map[string]AliasConfig
	Functions    map[string]string
	Env          map[string]EnvVar
	LocalOnly    bool
	IgnoreGlobal bool
	// Templated says a template was expanded: the same files can give
	// something else from another directory or with another environment
	Templated bool
}

// AliasConfig is an alias. The persistent cache stores it as is.
type AliasConfig struct {
	Command string // The command to execute
	// Completion is the command whose completion the alias uses, its own
	// command when empty
	Completion   string
	NoCompletion bool   // completion: false
	When         *When  // Conditions that must be met for the alias to execute
	Else         string // Fallback command if conditions are not met
}

// EnvVar is an environment variable: a static value, a shell command whose
// output is the value, or entries to put in front of whatever the session
// has. Merging can leave entries to put in front of a command's output.
type EnvVar struct {
	Value   string
	Sh      string
	Prepend []string
	// SelfReferencing says the definition reads the variable itself, such as
	// a PATH that puts a directory in front of $PATH
	SelfReferencing bool
}

// newConfig returns an empty configuration
func newConfig() *Config {
	return &Config{
		Aliases:   make(map[string]AliasConfig),
		Functions: make(map[string]string),
		Env:       make(map[string]EnvVar),
	}
}

// GetEnvVars returns the environment variables apart: name to value for the
// static ones, name to shell command for the others. Lists has those that
// only add entries to what the session has.
func (c *Config) GetEnvVars() (static, shell map[string]string) {
	static, shell = make(map[string]string), make(map[string]string)
	for name, v := range c.Env {
		switch {
		case v.Sh != "":
			shell[name] = v.Sh
		case len(v.Prepend) == 0:
			static[name] = v.Value
		}
	}
	return static, shell
}

// Lists returns the entries to put in front of what the session has, by
// variable
func (c *Config) Lists() map[string][]string {
	lists := make(map[string][]string)
	for name, v := range c.Env {
		if v.Sh == "" && len(v.Prepend) > 0 {
			lists[name] = v.Prepend
		}
	}
	return lists
}

// ShPrefixes returns what goes in front of the output of commands, for the
// variables a parent sets with one and a child adds entries to
func (c *Config) ShPrefixes() map[string]string {
	prefixes := make(map[string]string)
	for name, v := range c.Env {
		if v.Sh != "" && len(v.Prepend) > 0 {
			prefixes[name] = strings.Join(v.Prepend, ListSeparator) + ListSeparator
		}
	}
	return prefixes
}

// over returns v as a child defines it where the parent has another. Only
// entries add up: anything else replaces the variable.
func (v EnvVar) over(parent EnvVar) EnvVar {
	if len(v.Prepend) == 0 {
		return v
	}
	if parent.Sh == "" && len(parent.Prepend) == 0 {
		// Added at two levels, an entry is there once, as with those a
		// command's output gets
		rest := slices.DeleteFunc(strings.Split(parent.Value, ListSeparator), func(entry string) bool {
			return slices.Contains(v.Prepend, entry)
		})
		parent.Value = JoinList(v.Prepend, strings.Join(rest, ListSeparator))
		return parent
	}
	parent.Prepend = unique(append(slices.Clone(v.Prepend), parent.Prepend...))
	return parent
}

// ListSeparator separates the entries of PATH and its like
const ListSeparator = ":"

// JoinList puts entries in front of a list, which may be empty
func JoinList(entries []string, list string) string {
	joined := strings.Join(entries, ListSeparator)
	if list == "" {
		// Nothing after a separator would mean the current directory
		return joined
	}
	return joined + ListSeparator + list
}

// unique drops the entries already seen
func unique(entries []string) []string {
	var kept []string
	for _, entry := range entries {
		if !slices.Contains(kept, entry) {
			kept = append(kept, entry)
		}
	}
	return kept
}

// Digest identifies everything the configuration defines, templates expanded
func (c *Config) Digest() string {
	// Marshalling strings, booleans and maps cannot fail; map keys come sorted
	data, _ := json.Marshal([]any{c.Aliases, c.Functions, c.Env})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

// SelfReferencingEnv returns the variables defined from their own value
func (c *Config) SelfReferencingEnv() map[string]bool {
	names := make(map[string]bool)
	for name, v := range c.Env {
		if v.SelfReferencing {
			names[name] = true
		}
	}
	return names
}

// Merge merges parent and child configs, with child taking precedence.
// local_only is not applied here: it drops the parent directories' configs,
// which LoadHierarchyWithAuth leaves out of the chain, while the global
// config is governed by ignore_global alone.
//
// Aliases and functions share one namespace, the shell's: a child defining an
// alias replaces the parent's function of that name, and the other way round.
func Merge(parent, child *Config) *Config {
	merged := newConfig()
	merged.LocalOnly = child.LocalOnly
	merged.IgnoreGlobal = child.IgnoreGlobal
	merged.Templated = parent.Templated || child.Templated

	// Parent first, child overrides
	maps.Copy(merged.Aliases, parent.Aliases)
	maps.Copy(merged.Functions, parent.Functions)
	maps.Copy(merged.Env, parent.Env)
	for name := range child.Aliases {
		delete(merged.Functions, name)
	}
	for name := range child.Functions {
		delete(merged.Aliases, name)
	}
	maps.Copy(merged.Aliases, child.Aliases)
	maps.Copy(merged.Functions, child.Functions)
	for name, v := range child.Env {
		if inherited, ok := parent.Env[name]; ok {
			v = v.over(inherited)
		}
		merged.Env[name] = v
	}

	return merged
}
