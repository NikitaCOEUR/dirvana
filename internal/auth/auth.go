// Package auth provides authorization management for Dirvana projects.
package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/NikitaCOEUR/dirvana/internal/fsutil"
)

const currentAuthVersion = 2

// GetAuth returns the DirAuth structure for a given directory path
func (a *Auth) GetAuth(path string) *DirAuth {
	a.mu.RLock()
	defer a.mu.RUnlock()
	auth, _ := a.lookup(path)
	return auth
}

// lookup finds the entry for a directory under the name given or under the one
// every symlink along it resolves to, and returns the key it was filed under -
// or the key a new entry should take.
//
// An authorization identifies a directory, not one of the names leading to it:
// a shell keeps the logical path in $PWD and os.Getwd honours it, so the same
// project reaches dirvana under whichever name the user typed. Looking the
// literal name up first keeps entries written by earlier versions working.
//
// The caller must hold the lock.
func (a *Auth) lookup(path string) (*DirAuth, string) {
	normalized := fsutil.NormalizePath(path)
	if auth := a.authorized[normalized]; auth != nil {
		return auth, normalized
	}

	resolved := fsutil.ResolvePath(path)
	if resolved != normalized {
		if auth := a.authorized[resolved]; auth != nil {
			return auth, resolved
		}
	}

	// Nothing yet: a new entry is filed under the resolved name, so it holds
	// wherever the directory is reached from - and stops holding if the
	// symlink that led to it is later pointed somewhere else
	return nil, resolved
}

// RequiresShellApproval returns true if shell command approval is needed for the directory
func (a *Auth) RequiresShellApproval(dir string, shellCmds map[string]string) bool {
	if len(shellCmds) == 0 {
		return false
	}
	auth := a.GetAuth(dir)
	if auth == nil || !auth.Allowed {
		return false // Directory authorization required first
	}
	return auth.ShellCommandsHash != hashShellCommands(shellCmds)
}

// ShellCommandsApproved reports whether exactly these commands were approved
// for dir: an approval given for other commands does not count
func (a *Auth) ShellCommandsApproved(dir string, shellCmds map[string]string) bool {
	auth := a.GetAuth(dir)
	return auth != nil && auth.ShellCommandsHash == hashShellCommands(shellCmds)
}

// hashShellCommands computes a deterministic hash of shell commands. Names and
// commands are quoted: written bare, a command holding a newline hashed like
// two separate ones, and approving either approved both.
func hashShellCommands(cmds map[string]string) string {
	h := sha256.New()
	for _, k := range slices.Sorted(maps.Keys(cmds)) {
		// Write to hash (error can be safely ignored as hash.Hash.Write never fails)
		_, _ = fmt.Fprintf(h, "%q=%q\n", k, cmds[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ApproveShellCommands saves shell command approval for a directory
func (a *Auth) ApproveShellCommands(dir string, shellCmds map[string]string) error {
	return a.update(func() (bool, error) {
		auth, _ := a.lookup(dir)
		if auth == nil {
			return false, fmt.Errorf("directory not authorized")
		}
		auth.ShellCommandsHash = hashShellCommands(shellCmds)
		auth.ShellApprovedAt = time.Now()
		return true, nil
	})
}

// DirAuth stores the authorization state of a directory, including dynamic shell command approval
type DirAuth struct {
	Allowed           bool      `json:"allowed"`
	AllowedAt         time.Time `json:"allowed_at,omitempty"`
	ShellCommandsHash string    `json:"shell_commands_hash,omitempty"`
	ShellApprovedAt   time.Time `json:"shell_approved_at,omitempty"`
	// SeenFile identifies the content of the config the user was last told
	// about, and Seen what it defines (config.Definitions). Empty for a
	// directory allowed by a dirvana that kept none.
	SeenFile string `json:"seen_file,omitempty"`
	// Kept as it is in the file: every cd reads those of all projects, and
	// needs those of one, once its config changed
	Seen json.RawMessage `json:"seen,omitempty"`
}

// Definitions returns what the user was last told the config defines
func (d *DirAuth) Definitions() map[string]string {
	var definitions map[string]string
	_ = json.Unmarshal(d.Seen, &definitions) // what cannot be read was not seen
	return definitions
}

// File represents the v2 auth file structure with version metadata
type File struct {
	Version     int                 `json:"_version"`
	Directories map[string]*DirAuth `json:"directories"`
}

// Auth manages project directory authorization and shell command approval
type Auth struct {
	path       string
	mu         sync.RWMutex
	authorized map[string]*DirAuth
	// loadErr is why an existing auth file could not be read. Nothing is
	// authorized then, and nothing may be written: persisting the empty
	// state would wipe every authorization the file still holds.
	loadErr error
}

// New creates or loads an Auth instance from the given auth file path
func New(path string) (*Auth, error) {
	a := &Auth{
		path:       path,
		authorized: make(map[string]*DirAuth),
	}

	// Ensure directory exists
	if err := os.MkdirAll(filepath.Dir(path), fsutil.StateDirPerm); err != nil {
		return nil, err
	}

	a.reload()

	return a, nil
}

// reload replaces the state with what the file holds now
func (a *Auth) reload() {
	// Fail closed for reads: nothing is authorized unless the file says so
	a.authorized = make(map[string]*DirAuth)
	a.loadErr = nil
	if err := a.load(); err != nil && !os.IsNotExist(err) {
		a.loadErr = err
	}
}

// update applies change to the file's current content and writes it back when
// change reports there is something to write. Every shell runs its own dirvana
// and each write replaces the whole file, so without the lock and the reload
// two of them at once would drop each other's authorizations - or bring back
// one that was just revoked.
func (a *Auth) update(change func() (bool, error)) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	unlock, err := fsutil.Lock(a.path)
	if err != nil {
		return err
	}
	defer unlock()

	a.reload()
	changed, err := change()
	if err != nil || !changed {
		return err
	}
	return a.persist()
}

// Allow adds a directory to the authorized list
func (a *Auth) Allow(path string) error {
	return a.update(func() (bool, error) {
		entry, key := a.lookup(path)
		if entry == nil {
			entry = &DirAuth{}
			a.authorized[key] = entry
		} else if entry.Allowed {
			return false, nil
		}
		entry.Allowed = true
		entry.AllowedAt = time.Now()
		return true, nil
	})
}

// IsAllowed checks if a directory is authorized
func (a *Auth) IsAllowed(path string) (bool, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	auth, _ := a.lookup(path)
	return auth != nil && auth.Allowed, nil
}

// RecordSeen saves what the user was told the config of a directory defines
func (a *Auth) RecordSeen(dir, file string, definitions map[string]string) error {
	seen, err := json.Marshal(definitions)
	if err != nil {
		return err
	}
	return a.update(func() (bool, error) {
		entry, _ := a.lookup(dir)
		if entry == nil {
			return false, nil // revoked meanwhile
		}
		entry.SeenFile, entry.Seen = file, seen
		return true, nil
	})
}

// Revoke removes a directory from the authorized list
func (a *Auth) Revoke(path string) error {
	return a.update(func() (bool, error) {
		// Both spellings go: an entry left under the other one would keep the
		// directory authorized after the user asked for that to stop
		delete(a.authorized, fsutil.NormalizePath(path))
		delete(a.authorized, fsutil.ResolvePath(path))
		return true, nil
	})
}

// List returns all authorized directories, sorted
func (a *Auth) List() []string {
	a.mu.RLock()
	defer a.mu.RUnlock()

	return slices.Sorted(maps.Keys(a.authorized))
}

// Clear removes all authorized directories
func (a *Auth) Clear() error {
	return a.update(func() (bool, error) {
		clear(a.authorized)
		return true, nil
	})
}

// load reads authorized directories from disk
func (a *Auth) load() error {
	data, err := os.ReadFile(a.path)
	if err != nil {
		return err
	}

	var authFile File
	if err := json.Unmarshal(data, &authFile); err != nil {
		return fmt.Errorf("invalid auth file: %w", err)
	}

	if authFile.Version != currentAuthVersion {
		return fmt.Errorf("unsupported auth file version: %d", authFile.Version)
	}

	for path, auth := range authFile.Directories {
		if auth != nil {
			a.authorized[fsutil.NormalizePath(path)] = auth
		}
	}

	return nil
}

// persist writes authorized directories to disk
func (a *Auth) persist() error {
	if a.loadErr != nil {
		return fmt.Errorf("refusing to overwrite %s, which could not be read (%w): fix or remove it first", a.path, a.loadErr)
	}

	authFile := File{
		Version:     currentAuthVersion,
		Directories: a.authorized,
	}

	data, err := json.Marshal(authFile)
	if err != nil {
		return err
	}
	return fsutil.AtomicWrite(a.path, data, fsutil.StateFilePerm)
}
