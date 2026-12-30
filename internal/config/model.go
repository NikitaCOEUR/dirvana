package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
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

// EnvVar is an environment variable: a static value, or a shell command
// whose output is the value
type EnvVar struct {
	Value string
	Sh    string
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
// static ones, name to shell command for the others
func (c *Config) GetEnvVars() (static, shell map[string]string) {
	static, shell = make(map[string]string), make(map[string]string)
	for name, v := range c.Env {
		if v.Sh != "" {
			shell[name] = v.Sh
		} else {
			static[name] = v.Value
		}
	}
	return static, shell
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
	maps.Copy(merged.Env, child.Env)

	return merged
}
