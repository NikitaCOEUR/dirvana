package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/NikitaCOEUR/dirvana/internal/auth"
	"github.com/NikitaCOEUR/dirvana/internal/cache"
	"github.com/NikitaCOEUR/dirvana/internal/config"
	"github.com/NikitaCOEUR/dirvana/internal/trace"
	"github.com/NikitaCOEUR/dirvana/pkg/version"
)

// cacheValidationTTL is the time during which we trust the cache without
// revalidating. This avoids expensive hash recalculation on every
// completion keystroke and every aliased command execution.
const cacheValidationTTL = 2 * time.Second

// FunctionPrefix marks function entries in the command map so exec knows
// to run them as shell functions instead of commands.
const FunctionPrefix = "__dirvana_function__"

// Context is the merged dirvana configuration applicable to a directory:
// the full alias specs (conditions and completion overrides included) and
// the function bodies.
type Context struct {
	Aliases   map[string]config.AliasConfig
	Functions map[string]string

	commandMap    map[string]string
	completionMap map[string]string
}

// NewContext builds a Context, normalizing nil maps to empty ones
func NewContext(aliases map[string]config.AliasConfig, functions map[string]string) *Context {
	if aliases == nil {
		aliases = make(map[string]config.AliasConfig)
	}
	if functions == nil {
		functions = make(map[string]string)
	}
	return &Context{Aliases: aliases, Functions: functions}
}

// Empty reports whether no alias or function applies to the directory
func (c *Context) Empty() bool {
	return len(c.Aliases) == 0 && len(c.Functions) == 0
}

// CommandMap maps alias/function names to the command exec should run.
// Functions are marked with FunctionPrefix. Derived lazily and memoized.
func (c *Context) CommandMap() map[string]string {
	if c.commandMap == nil {
		m := make(map[string]string, len(c.Aliases)+len(c.Functions))
		for name, aliasConf := range c.Aliases {
			m[name] = aliasConf.Command
		}
		for name := range c.Functions {
			m[name] = FunctionPrefix + name
		}
		c.commandMap = m
	}
	return c.commandMap
}

// CompletionMap maps alias names to the command used for completion:
// the explicit completion override when set, the alias command otherwise,
// nothing when completion is disabled. Derived lazily and memoized.
func (c *Context) CompletionMap() map[string]string {
	if c.completionMap == nil {
		m := make(map[string]string, len(c.Aliases))
		for name, aliasConf := range c.Aliases {
			switch {
			case aliasConf.NoCompletion:
			case aliasConf.Completion != "":
				m[name] = aliasConf.Completion
			default:
				m[name] = aliasConf.Command
			}
		}
		c.completionMap = m
	}
	return c.completionMap
}

// Engine resolves the merged context for directories, backed by the
// persistent cache so the exec and completion hot paths avoid re-reading
// the whole config hierarchy on every invocation.
type Engine struct {
	CachePath string
	AuthPath  string
	// Changed is set by Load when a config is not what the cache had
	Changed bool
	// LeaveChanged keeps a changed config out of the cache, for whoever tells
	// the user of the change to find it
	LeaveChanged bool
}

// NewEngine creates an Engine using the given state file paths
func NewEngine(cachePath, authPath string) *Engine {
	return &Engine{CachePath: cachePath, AuthPath: authPath}
}

// Load returns the merged context for dir.
//
// Resolution is three-tier:
//  1. fast path: a cache entry newer than cacheValidationTTL is trusted
//     without touching auth or config files (zero file I/O beyond the
//     cache itself);
//  2. validated path: an older entry is kept if the hierarchy hash still
//     matches the config files on disk;
//  3. slow path: the hierarchy is fully re-loaded and the refreshed
//     snapshot is written back so the next call hits the fast path.
func (e *Engine) Load(dir string) (*Context, error) {
	ctx := context.Background()
	defer trace.Region(ctx, "core.Load")()

	var cacheStore *cache.Cache
	trace.WithRegion(ctx, "cache.New", func() {
		// Without one, everything is worked out again each time
		cacheStore, _ = cache.New(e.CachePath)
	})

	// FAST PATH: check cache TTL before loading heavy components (auth, config)
	entry, found := cacheStore.Get(dir)
	if found && entryValidFast(entry) {
		trace.Log(ctx, "cache", "hit-fast")
		return NewContext(entry.MergedAliases, entry.MergedFunctions), nil
	}

	// SLOW PATH: cache miss or TTL expired - load auth and config
	authMgr, err := auth.New(e.AuthPath)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize auth: %w", err)
	}
	loader := config.New()

	if found {
		var valid bool
		trace.WithRegion(ctx, "EntryUpToDate", func() {
			valid = EntryUpToDate(entry, dir, loader, authMgr)
		})
		if valid {
			trace.Log(ctx, "cache", "hit-validated")
			return NewContext(entry.MergedAliases, entry.MergedFunctions), nil
		}
		trace.Log(ctx, "cache", "invalid")
		e.Changed = true
	} else {
		trace.Log(ctx, "cache", "miss")
	}

	var merged *config.Config
	trace.WithRegion(ctx, "LoadHierarchyWithAuth", func() {
		merged, _, err = loader.LoadHierarchyWithAuth(dir, authMgr)
	})
	if err != nil {
		return nil, err
	}
	if merged == nil {
		return NewContext(nil, nil), nil
	}

	c := NewContext(merged.Aliases, merged.Functions)

	// Write the refreshed snapshot back so the next exec/completion hits
	// the fast path
	if !e.Changed || !e.LeaveChanged {
		e.writeBack(cacheStore, loader, authMgr, dir, c, merged.LocalOnly)
	}

	return c, nil
}

// StoreMerged caches the merged snapshot of dir, unless the cache already
// holds it: the same hierarchy hash under the same version is the same
// snapshot, and every write rewrites the whole cache file. Without a
// hierarchy hash nothing could tell the entry is stale, so nothing is stored.
func StoreMerged(cacheStore *cache.Cache, dir, hierarchyHash string, c *Context, localOnly bool) error {
	if hierarchyHash == "" {
		return nil
	}
	// The content is compared too: the same files can expand to other
	// values, through a template reading the environment ({{ env "FOO" }})
	if old, found := cacheStore.Get(dir); found &&
		old.Version == version.Version &&
		old.HierarchyHash == hierarchyHash &&
		old.LocalOnly == localOnly &&
		old.MergedAliases != nil &&
		reflect.DeepEqual(old.MergedAliases, c.Aliases) &&
		reflect.DeepEqual(old.MergedFunctions, c.Functions) {
		return nil
	}
	return cacheStore.Set(&cache.Entry{
		Path:            dir,
		Timestamp:       time.Now(),
		Version:         version.Version,
		LocalOnly:       localOnly,
		MergedAliases:   c.Aliases,
		MergedFunctions: c.Functions,
		HierarchyHash:   hierarchyHash,
	})
}

// Fingerprint identifies the configuration that applies in a directory: the
// authorized directories above it, for templates and sibling projects with
// the same files, the content of their configs, and the dirvana reading them.
// Two directories with the same one are given the same definitions.
func Fingerprint(configDirs []string, hierarchyHash, binary string) string {
	sum := sha256.New()
	for _, part := range append([]string{version.Version, binary, hierarchyHash}, configDirs...) {
		// Quoted, so no two lists of parts read the same
		sum.Write([]byte(strconv.Quote(part) + "\n"))
	}
	return hex.EncodeToString(sum.Sum(nil)[:16])
}

// ShareMerged gives dir the snapshot cached for from, which the same
// configuration applies to, so the first exec there need not build it
func ShareMerged(cacheStore *cache.Cache, from, dir, hierarchyHash string) error {
	if entry, found := cacheStore.Get(dir); found && entry.Version == version.Version && entry.HierarchyHash == hierarchyHash {
		return nil
	}
	entry, found := cacheStore.Get(from)
	if !found || entry.HierarchyHash != hierarchyHash || entry.MergedAliases == nil {
		return nil
	}
	return StoreMerged(cacheStore, dir, hierarchyHash, NewContext(entry.MergedAliases, entry.MergedFunctions), entry.LocalOnly)
}

// writeBack refreshes the cached merged snapshot for dir
func (e *Engine) writeBack(cacheStore *cache.Cache, loader *config.Loader, authMgr *auth.Auth, dir string, c *Context, localOnly bool) {
	hierarchyHash, err := HierarchyHash(AuthorizedConfigDirs(dir, authMgr, loader), loader)
	if err != nil {
		return
	}

	// Best effort: a failed write only costs the next call a slow path
	_ = StoreMerged(cacheStore, dir, hierarchyHash, c, localOnly)
}

// entryValidFast performs quick validation without file I/O:
// version match, merged snapshot present, and entry newer than the TTL
func entryValidFast(entry *cache.Entry) bool {
	return entry.Version == version.Version &&
		entry.MergedAliases != nil &&
		entry.HierarchyHash != "" &&
		// A clock set back leaves entries from the future, which would
		// otherwise be trusted until it catches up with them
		time.Since(entry.Timestamp).Abs() < cacheValidationTTL
}

// EntryUpToDate checks an entry against the config files on disk: it stays
// valid while the hierarchy hash matches. Everything that reports on the
// cache must ask this, so it agrees with what export and exec will serve.
func EntryUpToDate(entry *cache.Entry, dir string, loader *config.Loader, authMgr *auth.Auth) bool {
	if entry.Version != version.Version || entry.MergedAliases == nil || entry.HierarchyHash == "" {
		return false
	}

	currentHash, err := HierarchyHash(AuthorizedConfigDirs(dir, authMgr, loader), loader)
	if err != nil {
		return false
	}

	return currentHash == entry.HierarchyHash
}

// HierarchyHash computes a composite hash from the global config and the
// configs of the given directories: the colon-joined hashes of each path and
// content, sensitive to changes in any file the merged context
// can come from.
//
// It is given every authorized directory (AuthorizedConfigDirs) and takes the
// global config along, whether or not local_only or ignore_global leaves some
// of them out: telling would mean parsing them all, which every exec would
// pay, and an opted-out project only pays a needless rebuild when one changes.
func HierarchyHash(configDirs []string, loader *config.Loader) (string, error) {
	configPaths := make([]string, 0, len(configDirs)+1)
	if globalPath, err := config.GetGlobalConfigPath(); err == nil {
		if _, err := os.Stat(globalPath); err == nil {
			configPaths = append(configPaths, globalPath)
		}
	}
	for _, configDir := range configDirs {
		if configPath := config.FindConfigInDir(configDir); configPath != "" {
			configPaths = append(configPaths, configPath)
		}
	}

	hashes := make([]string, 0, len(configPaths))
	for _, configPath := range configPaths {
		hash, err := loader.Hash(configPath)
		if err != nil {
			return "", fmt.Errorf("failed to hash %s: %w", configPath, err)
		}
		// With the path: moved to another directory, the same file can expand
		// to something else ({{ .DIRVANA_DIR }})
		sum := sha256.Sum256([]byte(hash + configPath))
		hashes = append(hashes, hex.EncodeToString(sum[:]))
	}

	return strings.Join(hashes, ":"), nil
}
