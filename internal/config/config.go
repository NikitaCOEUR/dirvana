// Package config handles loading and parsing of Dirvana configuration files.
package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/Masterminds/sprig/v3"
	"github.com/knadh/koanf/parsers/json"
	"github.com/knadh/koanf/parsers/toml/v2"
	"github.com/knadh/koanf/providers/rawbytes"
	"github.com/knadh/koanf/v2"
)

// AuthChecker defines the interface for checking directory authorization
type AuthChecker interface {
	IsAllowed(path string) (bool, error)
}

// SupportedConfigNames contains supported configuration file names (in order of preference)
var SupportedConfigNames = []string{
	".dirvana.yml",
	".dirvana.yaml",
	".dirvana.toml",
	".dirvana.json",
}

// FindConfigInDir returns the path of the config file in dir, or "" if none exists.
// When several supported names are present, the first match in SupportedConfigNames wins.
func FindConfigInDir(dir string) string {
	for _, name := range SupportedConfigNames {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

// HasLocalConfig checks if a directory has a local configuration file
func HasLocalConfig(dir string) bool {
	return FindConfigInDir(dir) != ""
}

const (
	// GlobalConfigName is the name of the global config file
	GlobalConfigName = "global.yml"
)

// When represents conditions that must be met for an alias to execute.
// parseWhen builds it from the raw alias map: aliases are not unmarshaled
// into structs, so it carries no koanf tags.
type When struct {
	// Atomic conditions (syntactic sugar for single condition)
	File    string // Path to file that must exist (supports env var expansion)
	Var     string // Environment variable that must be set and non-empty
	Dir     string // Path to directory that must exist (supports env var expansion)
	Command string // Command that must exist in PATH

	// Composite conditions
	All []When // All conditions must be true (AND)
	Any []When // At least one condition must be true (OR)
}

// AliasConfig represents an alias with optional completion override
type AliasConfig struct {
	Command    string      // The command to execute
	Completion interface{} // Can be: string (inherit) or false (disable)
	When       *When       // Conditions that must be met for the alias to execute
	Else       string      // Fallback command if conditions are not met
}

// Config represents a dirvana configuration
type Config struct {
	Aliases      map[string]interface{} `koanf:"aliases"` // Can be string or AliasConfig struct
	Functions    map[string]string      `koanf:"functions"`
	Env          map[string]interface{} `koanf:"env"` // Can be string or a map with sh/value
	LocalOnly    bool                   `koanf:"local_only"`
	IgnoreGlobal bool                   `koanf:"ignore_global"`
	ConfigDir    string                 // Directory containing the config file (not persisted in YAML)
	// selfTemplates holds the env variables whose template reads the
	// variable itself (PATH: '/x:{{ env "PATH" }}'), which expanding it hides
	selfTemplates map[string]bool
}

// sprigFuncMap is initialized once and reused across all template expansions.
// sprig.TxtFuncMap() allocates ~9.5KB per call; caching it avoids repeated work.
var (
	sprigOnce    sync.Once
	sprigFuncMap template.FuncMap
)

func getSprigFuncMap() template.FuncMap {
	sprigOnce.Do(func() {
		sprigFuncMap = sprig.TxtFuncMap()
	})
	return sprigFuncMap
}

// templateVars returns the variables templates can use, aligned with
// Taskfile conventions (TASKFILE_DIR, USER_WORKING_DIR):
//   - {{.DIRVANA_DIR}} - Directory containing the .dirvana.yml file
//   - {{.USER_WORKING_DIR}} - Directory where the command was invoked
func (c *Config) templateVars() map[string]string {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = ""
	}
	return map[string]string{
		"DIRVANA_DIR":      c.ConfigDir,
		"USER_WORKING_DIR": cwd,
	}
}

// expandTemplate expands a template string using Sprig functions and vars.
func expandTemplate(tmplStr string, vars map[string]string) string {
	// Building a template costs ~40µs and ~44KB (Funcs reflects over every
	// Sprig function), and export pays it for each string of each config on
	// every cd, while most strings hold no template at all.
	if !strings.Contains(tmplStr, "{{") {
		return tmplStr
	}

	// missingkey=error: a key dirvana does not define belongs to another tool's
	// template (docker --format "{{.Names}}", kubectl -o go-template=...), so
	// the string must come back untouched instead of rendering "<no value>".
	tmpl, err := template.New("dirvana").Funcs(getSprigFuncMap()).Option("missingkey=error").Parse(tmplStr)
	if err != nil {
		// If template parsing fails, return original string
		// This allows non-template strings to pass through
		return tmplStr
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, vars); err != nil {
		return tmplStr
	}

	return buf.String()
}

// ExpandVars expands all Dirvana template variables in the config
// This should be called after loading the config and before merging
func (c *Config) ExpandVars() {
	// One Getwd per config, not one per string
	vars := c.templateVars()
	c.expandAliasVars(vars)
	c.expandFunctionVars(vars)
	c.expandEnvVars(vars)
}

// expandAliasVars expands template variables in aliases
func (c *Config) expandAliasVars(vars map[string]string) {
	for name, value := range c.Aliases {
		switch v := value.(type) {
		case string:
			c.Aliases[name] = expandTemplate(v, vars)
		case map[string]interface{}:
			if cmd, ok := v["command"].(string); ok {
				v["command"] = expandTemplate(cmd, vars)
			}
			if elseCmd, ok := v["else"].(string); ok {
				v["else"] = expandTemplate(elseCmd, vars)
			}
			if whenData, ok := v["when"].(map[string]interface{}); ok {
				expandWhenVars(whenData, vars)
			}
		}
	}
}

// expandFunctionVars expands template variables in functions
func (c *Config) expandFunctionVars(vars map[string]string) {
	for name, body := range c.Functions {
		c.Functions[name] = expandTemplate(body, vars)
	}
}

// expandEnvVars expands template variables in environment variables
func (c *Config) expandEnvVars(vars map[string]string) {
	expand := func(key, text string) string {
		if strings.Contains(text, "{{") && mentions(text, key) {
			if c.selfTemplates == nil {
				c.selfTemplates = make(map[string]bool)
			}
			c.selfTemplates[key] = true
		}
		return expandTemplate(text, vars)
	}
	for key, value := range c.Env {
		switch v := value.(type) {
		case string:
			c.Env[key] = expand(key, v)
		case map[string]interface{}:
			if sh, ok := v["sh"].(string); ok {
				v["sh"] = expand(key, sh)
			}
			if val, ok := v["value"].(string); ok {
				v["value"] = expand(key, val)
			}
		}
	}
}

// expandWhenVars recursively expands Dirvana template variables in condition maps
func expandWhenVars(when map[string]interface{}, vars map[string]string) {
	if file, ok := when["file"].(string); ok {
		when["file"] = expandTemplate(file, vars)
	}
	if dir, ok := when["dir"].(string); ok {
		when["dir"] = expandTemplate(dir, vars)
	}

	for _, key := range []string{"all", "any"} {
		items, _ := when[key].([]interface{})
		for _, item := range items {
			if itemMap, ok := item.(map[string]interface{}); ok {
				expandWhenVars(itemMap, vars)
			}
		}
	}
}

// GetAliases returns a normalized map of alias name to AliasConfig
func (c *Config) GetAliases() map[string]AliasConfig {
	result := make(map[string]AliasConfig)

	for name, value := range c.Aliases {
		switch v := value.(type) {
		case string:
			// Simple string format: "alias: command"
			result[name] = AliasConfig{
				Command:    v,
				Completion: nil, // Auto-detect
			}
		case map[string]interface{}:
			// Object format with command and optional completion
			alias := AliasConfig{}

			if cmd, ok := v["command"].(string); ok {
				alias.Command = cmd
			}

			if comp, exists := v["completion"]; exists {
				switch c := comp.(type) {
				case string:
					// Inherit from command: "completion: git"
					alias.Completion = c
				case bool:
					// Disable: "completion: false"
					if !c {
						alias.Completion = false
					}
				}
			}

			// Parse 'when' conditions
			if whenData := v["when"]; whenData != nil {
				alias.When = parseWhenValue(whenData)
			}

			// Parse 'else' fallback command
			if elseCmd, ok := v["else"].(string); ok {
				alias.Else = elseCmd
			}

			result[name] = alias
		}
	}

	return result
}

// parseWhenValue parses a when condition of any shape. One that is not a map
// gives an empty When, which condition.Parse refuses: a guard that cannot be
// read must stop the command, not let it through unguarded.
func parseWhenValue(value interface{}) *When {
	m, ok := value.(map[string]interface{})
	if !ok {
		return &When{}
	}
	return parseWhen(m)
}

// parseWhen recursively parses a when condition map into a When struct
func parseWhen(m map[string]interface{}) *When {
	when := &When{}

	// Dropping what cannot be read - a misspelled key, a value of another
	// type - would leave a weaker guard than the one written
	for key, value := range m {
		var ok bool
		switch key {
		case "file", "var", "dir", "command":
			_, ok = value.(string)
		case "all", "any":
			_, ok = value.([]interface{})
		}
		if !ok {
			return &When{}
		}
	}

	// Parse atomic conditions
	if file, ok := m["file"].(string); ok {
		when.File = file
	}
	if varName, ok := m["var"].(string); ok {
		when.Var = varName
	}
	if dir, ok := m["dir"].(string); ok {
		when.Dir = dir
	}
	if cmd, ok := m["command"].(string); ok {
		when.Command = cmd
	}

	// Parse composite conditions (all)
	if allData, ok := m["all"].([]interface{}); ok {
		for _, item := range allData {
			when.All = append(when.All, *parseWhenValue(item))
		}
	}

	// Parse composite conditions (any)
	if anyData, ok := m["any"].([]interface{}); ok {
		for _, item := range anyData {
			when.Any = append(when.Any, *parseWhenValue(item))
		}
	}

	return when
}

// envScalar renders an unquoted env value as the string the shell gets.
// It refuses a decimal number: the parser already turned 1.20 into 1.2, so
// the spelling the user meant is gone. JSON has one number type, so an
// integral JSON number is an integer the user wrote, not a decimal.
func envScalar(v interface{}, jsonNumbers bool) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case int, int64, uint64:
		return fmt.Sprint(x), true
	case float64:
		if jsonNumbers && x == math.Trunc(x) && !math.IsInf(x, 0) {
			return strconv.FormatFloat(x, 'f', -1, 64), true
		}
	}
	return "", false
}

// normalizeEnvScalars turns unquoted numbers and booleans in env into the
// strings GetEnvVars expects. Values envScalar refuses stay as parsed for
// Validate to report.
func (c *Config) normalizeEnvScalars(jsonNumbers bool) {
	for key, value := range c.Env {
		if m, ok := value.(map[string]interface{}); ok {
			if s, ok := envScalar(m["value"], jsonNumbers); ok {
				m["value"] = s
			}
			continue
		}
		if s, ok := envScalar(value, jsonNumbers); ok {
			c.Env[key] = s
		}
	}
}

var (
	// envName is what every shell accepts as a variable name
	envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// unusableName matches alias and function names that are more than one
	// literal shell word. ~ and ^ are in there for zsh, where they are glob
	// operators under extendedglob, and for a leading ~, a home directory.
	unusableName = regexp.MustCompile("^-|^$|[\\s\\x00-\\x1f\\x7f\"'`$\\\\;&|<>(){}\\[\\]*?!#=/~^]")
)

// dropUnusableNames removes the definitions whose name no shell can hold.
// Names are written bare into the generated code, where such a one would be
// read as code: at best a syntax error that loses every other definition, at
// worst a command run on cd without the approval sh: values need. 'dirvana
// validate' reports them through the schema.
func (c *Config) dropUnusableNames() {
	maps.DeleteFunc(c.Aliases, func(name string, _ interface{}) bool { return unusableName.MatchString(name) })
	maps.DeleteFunc(c.Functions, func(name, _ string) bool { return unusableName.MatchString(name) })
	maps.DeleteFunc(c.Env, func(name string, _ interface{}) bool { return !envName.MatchString(name) })
}

// GetEnvVars returns a map of environment variable names to their resolved values or shell commands
func (c *Config) GetEnvVars() (map[string]string, map[string]string) {
	staticVars := make(map[string]string)
	shellVars := make(map[string]string)

	for key, value := range c.Env {
		switch v := value.(type) {
		case string:
			// Simple string value
			staticVars[key] = v
		case map[string]interface{}:
			// Map form: {sh: ...} or {value: ...}
			if sh, ok := v["sh"].(string); ok && sh != "" {
				shellVars[key] = sh
			} else if val, ok := v["value"].(string); ok {
				staticVars[key] = val
			}
		}
	}

	return staticVars, shellVars
}

// SelfReferencingEnv returns the env variables defined from their own value,
// such as a PATH that puts a directory in front of $PATH
func (c *Config) SelfReferencingEnv() map[string]bool {
	names := maps.Clone(c.selfTemplates)
	if names == nil {
		names = make(map[string]bool)
	}
	_, shellVars := c.GetEnvVars()
	for name, command := range shellVars {
		if mentions(command, name) {
			names[name] = true
		}
	}
	return names
}

// mentions reports whether text holds name as a whole word
func mentions(text, name string) bool {
	return strings.Contains(text, name) &&
		regexp.MustCompile(`\b`+regexp.QuoteMeta(name)+`\b`).MatchString(text)
}

// cachedConfig stores a parsed config with its modification time and hash
type cachedConfig struct {
	config  *Config
	modTime time.Time
	size    int64
	hash    string
}

// describes reports whether the entry was made from the file as info shows it
func (c *cachedConfig) describes(info os.FileInfo) bool {
	return info.ModTime().Equal(c.modTime) && info.Size() == c.size
}

// hashContent returns the hex SHA-256 of a config file's content
func hashContent(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

// Loader handles loading and parsing configuration files
type Loader struct {
	// Cache for parsed configs with modtime validation
	parsedCache map[string]*cachedConfig
	// Mutex to protect cache access for thread safety
	mu sync.RWMutex
}

// New creates a new config loader
func New() *Loader {
	return &Loader{
		parsedCache: make(map[string]*cachedConfig),
	}
}

// FindConfigs finds all config directories from root to the given directory
// Implements ConfigProvider interface from context package
func (l *Loader) FindConfigs(dir string) []string {
	configFiles := FindConfigFiles(dir)
	var dirs []string
	for _, configFile := range configFiles {
		dirs = append(dirs, filepath.Dir(configFile))
	}
	return dirs
}

// IsLocalOnly checks if a directory's config has the local_only flag set
// Implements ConfigProvider interface from context package
func (l *Loader) IsLocalOnly(dir string) bool {
	configPath := FindConfigInDir(dir)
	if configPath == "" {
		return false
	}

	// Load caches by path and notices when the file changes
	cfg, err := l.Load(configPath)
	if err != nil {
		return false
	}
	return cfg.LocalOnly
}

// Load reads and parses a configuration file
func (l *Loader) Load(path string) (*Config, error) {
	// Get file info first (single stat call)
	fileInfo, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("failed to stat config file: %w", err)
	}

	// Check cache with read lock.
	// cached.config may be nil when Hash() populated the entry before any
	// Load() — a hash-only entry must not short-circuit parsing.
	l.mu.RLock()
	cached := l.parsedCache[path]
	l.mu.RUnlock()
	if cached != nil && cached.config != nil && cached.describes(fileInfo) {
		return cached.config, nil
	}

	// File was modified or not cached, need to load it
	// Read file once for both parsing and hashing
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	// Create a new koanf instance for isolated loading
	k := koanf.New(".")

	parser, format, err := parserFor(path)
	if err != nil {
		return nil, err
	}

	// Load from already-read data instead of reading file again
	if err := k.Load(rawbytes.Provider(data), parser); err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}

	// Unmarshal into Config struct
	cfg := &Config{
		Aliases:   make(map[string]interface{}),
		Functions: make(map[string]string),
		Env:       make(map[string]interface{}),
	}

	if err := k.Unmarshal("", cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	if format == "YAML" {
		cfg.keepYAMLEnvLiterals(data)
	}
	// In YAML, what is left is a scalar behind an anchor or an alias
	cfg.normalizeEnvScalars(format == "JSON")
	cfg.dropUnusableNames()

	// Store the config directory for template expansion
	cfg.ConfigDir = filepath.Dir(path)

	// Expand template variables ({{.DIRVANA_DIR}}, {{.USER_WORKING_DIR}}, etc.)
	cfg.ExpandVars()

	// Cache the parsed config with write lock
	l.mu.Lock()
	l.parsedCache[path] = &cachedConfig{
		config:  cfg,
		modTime: fileInfo.ModTime(),
		size:    fileInfo.Size(),
		hash:    hashContent(data),
	}
	l.mu.Unlock()

	return cfg, nil
}

// parserFor returns the parser for a config file, chosen by its extension,
// and the format name syntax errors report
func parserFor(path string) (koanf.Parser, string, error) {
	switch ext := strings.ToLower(filepath.Ext(path)); ext {
	case ".yml", ".yaml":
		return yamlParser{}, "YAML", nil
	case ".toml":
		return toml.Parser(), "TOML", nil
	case ".json":
		return json.Parser(), "JSON", nil
	default:
		return nil, "", fmt.Errorf("unsupported config format: %s", ext)
	}
}

// Hash computes SHA-256 hash of a config file
func (l *Loader) Hash(path string) (string, error) {
	// Check if we have it cached with the same modtime and size
	fileInfo, err := os.Stat(path)
	if err != nil {
		return "", err
	}

	// Check cache with read lock
	l.mu.RLock()
	cached := l.parsedCache[path]
	l.mu.RUnlock()
	if cached != nil && cached.describes(fileInfo) {
		return cached.hash, nil
	}

	// Compute hash
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}

	hashStr := hashContent(data)

	// Any entry here is missing or describes an older file, so its config
	// is stale too: replace it whole, and Load will reparse.
	l.mu.Lock()
	l.parsedCache[path] = &cachedConfig{
		hash:    hashStr,
		modTime: fileInfo.ModTime(),
		size:    fileInfo.Size(),
	}
	l.mu.Unlock()

	return hashStr, nil
}

// Merge merges parent and child configs, with child taking precedence.
// local_only is not applied here: it drops the parent directories' configs,
// which LoadHierarchyWithAuth leaves out of the chain, while the global
// config is governed by ignore_global alone.
//
// Aliases and functions share one namespace, the shell's: a child defining an
// alias replaces the parent's function of that name, and the other way round.
func Merge(parent, child *Config) *Config {
	merged := &Config{
		Aliases:      make(map[string]interface{}),
		Functions:    make(map[string]string),
		Env:          make(map[string]interface{}),
		LocalOnly:    child.LocalOnly,
		IgnoreGlobal: child.IgnoreGlobal,

		selfTemplates: make(map[string]bool),
	}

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
	for name := range merged.Env {
		definer := parent
		if _, ok := child.Env[name]; ok {
			definer = child
		}
		if definer.selfTemplates[name] {
			merged.selfTemplates[name] = true
		}
	}

	return merged
}

// UserConfigHome returns the base directory of per-user configuration:
// $XDG_CONFIG_HOME, or ~/.config when it is unset or empty. Other tools (fish
// among them) resolve their own config the same way, so files written for
// them must be placed from here too.
func UserConfigHome() (string, error) {
	if configHome := os.Getenv("XDG_CONFIG_HOME"); configHome != "" {
		return configHome, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get home directory: %w", err)
	}
	return filepath.Join(home, ".config"), nil
}

// Dir returns dirvana's configuration directory, which holds the global
// config and the shell hook files.
func Dir() (string, error) {
	configHome, err := UserConfigHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(configHome, "dirvana"), nil
}

// GetGlobalConfigPath returns the path to the global config file
func GetGlobalConfigPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, GlobalConfigName), nil
}

// FindConfigFiles searches for config files from current dir up to root
// Returns paths in order from root to leaf (for proper merging)
func FindConfigFiles(startDir string) []string {
	var configs []string
	currentDir := startDir

	// Walk up directory tree
	for {
		if path := FindConfigInDir(currentDir); path != "" {
			configs = append(configs, path)
		}

		// Move up to parent directory
		parent := filepath.Dir(currentDir)
		if parent == currentDir {
			// Reached root
			break
		}
		currentDir = parent
	}

	// Reverse to get root-to-leaf order
	slices.Reverse(configs)

	return configs
}

// LoadHierarchyWithAuth loads and merges all configs from global to current directory
// with authorization checks for each directory in the hierarchy
// Order: global config → root → ... → parent → current
func (l *Loader) LoadHierarchyWithAuth(dir string, auth AuthChecker) (*Config, []string, error) {
	// First pass: load the authorized local configs (root → leaf).
	// A local_only config discards everything above it, matching
	// core.ActiveConfigChain ("only use this directory's config").
	type loadedConfig struct {
		path string
		cfg  *Config
	}
	var chain []loadedConfig

	for _, path := range FindConfigFiles(dir) {
		configDir := filepath.Dir(path)

		// If auth checker is provided, verify authorization for this directory
		if auth != nil {
			allowed, err := auth.IsAllowed(configDir)
			if err != nil {
				return nil, nil, fmt.Errorf("failed to check authorization for %s: %w", configDir, err)
			}
			if !allowed {
				// Skip unauthorized config files
				continue
			}
		}

		cfg, err := l.Load(path)
		if err != nil {
			return nil, nil, err
		}

		if cfg.LocalOnly {
			// local_only discards parent configs (children below still merge)
			chain = chain[:0]
		}
		chain = append(chain, loadedConfig{path: path, cfg: cfg})
	}

	// The global config applies unless any config of the effective chain
	// opts out with ignore_global
	ignoreGlobal := false
	for _, lc := range chain {
		if lc.cfg.IgnoreGlobal {
			ignoreGlobal = true
			break
		}
	}

	var allConfigFiles []string
	var merged *Config

	if !ignoreGlobal {
		globalPath, err := GetGlobalConfigPath()
		if err == nil {
			if _, statErr := os.Stat(globalPath); statErr == nil {
				if globalCfg, loadErr := l.Load(globalPath); loadErr == nil {
					merged = globalCfg
					allConfigFiles = append(allConfigFiles, globalPath)
				}
				// If global config is invalid, just skip it - user can still use local configs
			}
		}
	}

	// If no local configs and no global config, return empty config
	if len(chain) == 0 && merged == nil {
		return &Config{
			Aliases:   make(map[string]interface{}),
			Functions: make(map[string]string),
			Env:       make(map[string]interface{}),
		}, nil, nil
	}

	// Second pass: merge root → leaf on top of the global config
	for _, lc := range chain {
		if merged == nil {
			merged = lc.cfg
		} else {
			merged = Merge(merged, lc.cfg)
		}
		allConfigFiles = append(allConfigFiles, lc.path)
	}

	return merged, allConfigFiles, nil
}
