// Package roots provides a concurrency-safe registry of workspace roots.
//
// Each root is assigned a stable session ID (root-1, root-2, ...) and is
// backed by an fsroot.Root. Startup roots (from COREUTILS_WORKSPACE) are
// protected and cannot be removed at runtime. Runtime-added roots can be
// listed, added, and removed via the workspace_list / workspace_add /
// workspace_remove MCP operations.
//
// The registry lock is held only during map lookups; it is never held during
// filesystem traversal or reads. Each root keeps a use count: Resolve counts a
// use and returns a release function. A removed root stays open until its last
// use is released, so in-flight requests on a removed root continue to work
// and the handle closes as soon as they finish.
package roots

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

// RootInfo describes an active root for workspace_list output. Full absolute
// paths are hidden by default; only root-relative identification is exposed.
type RootInfo struct {
	RootID    string `json:"root_id"`
	Origin    string `json:"origin"` // "startup" or "runtime"
	Protected bool   `json:"protected"`
}

// Registry maps stable root IDs to opened fsroot roots.
type Registry struct {
	mu     sync.RWMutex
	roots  map[string]*entry
	order  []string // root IDs in insertion order
	nextID int
}

type entry struct {
	root      *fsroot.Root
	path      string // cleaned absolute path, used for duplicate detection
	origin    string // "startup" or "runtime"
	protected bool
	refs      int  // active uses returned by Resolve; guarded by Registry.mu
	removed   bool // unlinked from the registry; close after the last use
}

// NewRegistry creates an empty root registry.
func NewRegistry() *Registry {
	return &Registry{
		roots: make(map[string]*entry),
	}
}

// Add opens the given path as a startup root and registers it. If protected is
// true, the root cannot be removed at workspace_remove time. Returns the
// assigned root ID.
func (r *Registry) Add(path string, protected bool) (string, error) {
	return r.add(path, protected, true)
}

// AddRuntime validates and registers a runtime-added root. The path must be
// absolute, must not be a drive/filesystem root or the home directory, and must
// not duplicate an already-active root. Runtime roots are not protected.
func (r *Registry) AddRuntime(path string) (string, error) {
	abs, err := ensureAbs(path)
	if err != nil {
		return "", err
	}
	broad, err := isBroadRoot(abs)
	if err != nil {
		return "", err
	}
	if broad {
		return "", errors.New(errors.CodeInvalidInput, "root path is too broad; add a specific project directory")
	}
	return r.add(abs, false, false)
}

func (r *Registry) add(path string, protected, startup bool) (string, error) {
	root, err := fsroot.Open(path)
	if err != nil {
		return "", errors.Wrap(errors.CodeIO, "failed to open root", err)
	}
	cleaned := filepath.Clean(path)

	r.mu.Lock()
	defer r.mu.Unlock()

	// Duplicate roots would make root_id selection ambiguous; deduplicate.
	for _, e := range r.roots {
		if e.path == cleaned {
			_ = root.Close()
			return "", errors.New(errors.CodeInvalidInput, "workspace root is already active")
		}
	}

	origin := "runtime"
	if startup {
		origin = "startup"
	}

	rootID := fmt.Sprintf("root-%d", r.nextID)
	r.nextID++
	r.roots[rootID] = &entry{
		root:      root,
		path:      cleaned,
		origin:    origin,
		protected: protected,
	}
	r.order = append(r.order, rootID)
	return rootID, nil
}

// Remove unlinks the root with the given ID from the registry. Startup
// (protected) roots cannot be removed. The handle stays open while a request
// uses the root and closes when the last use is released. Returns an error if
// the ID is unknown or the root is protected.
func (r *Registry) Remove(rootID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.roots[rootID]
	if !ok {
		return errors.New(errors.CodeNotFound, "root not found")
	}
	if e.protected {
		return errors.New(errors.CodeInvalidInput, "startup roots are protected and cannot be removed")
	}
	delete(r.roots, rootID)
	for i, id := range r.order {
		if id == rootID {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
	e.removed = true
	if e.refs == 0 {
		// No request is using the root, so the handle can close now. A close
		// error here is not reported: the root is already unlinked, and a
		// deferred close after the last use cannot report one either.
		_ = e.root.Close()
	}
	return nil
}

// List returns a snapshot of all active root infos in insertion order.
func (r *Registry) List() []RootInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	infos := make([]RootInfo, 0, len(r.order))
	for _, id := range r.order {
		e := r.roots[id]
		infos = append(infos, RootInfo{
			RootID:    id,
			Origin:    e.origin,
			Protected: e.protected,
		})
	}
	return infos
}

// Close closes all roots in the registry. After Close, Get returns false for
// all IDs. It is safe to call Close multiple times.
func (r *Registry) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var firstErr error
	for _, e := range r.roots {
		if err := e.root.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	r.roots = make(map[string]*entry)
	r.order = nil
	return firstErr
}

// Resolve selects a root for a tool call and counts one use of it. If rootID
// is non-empty, it looks up that specific root. If rootID is empty and there
// is exactly one root, that root is returned. If rootID is empty and there are
// multiple roots, an INVALID_INPUT error is returned (callers must not
// silently choose).
//
// On success the caller must call release exactly once when the request no
// longer uses the root. The root must not be used after release. release is
// safe to call more than once.
func (r *Registry) Resolve(rootID string) (*fsroot.Root, func(), error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var e *entry
	if rootID != "" {
		var ok bool
		e, ok = r.roots[rootID]
		if !ok {
			return nil, nil, errors.New(errors.CodeNotFound, "root not found")
		}
	} else {
		if len(r.roots) == 0 {
			return nil, nil, errors.New(errors.CodeInvalidInput, "no workspace roots configured")
		}
		if len(r.roots) > 1 {
			return nil, nil, errors.New(errors.CodeInvalidInput, "multiple workspace roots configured; root_id is required")
		}
		for _, cand := range r.roots {
			e = cand
			break
		}
	}
	e.refs++
	return e.root, r.releaseFunc(e), nil
}

// releaseFunc returns a release function that ends one use of e. When the last
// use of a removed root ends, the handle closes.
func (r *Registry) releaseFunc(e *entry) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			e.refs--
			if e.refs == 0 && e.removed {
				_ = e.root.Close()
			}
		})
	}
}

// ensureAbs validates that path is an absolute path and returns it cleaned.
func ensureAbs(path string) (string, error) {
	if path == "" {
		return "", errors.New(errors.CodeInvalidInput, "path is empty")
	}
	if !filepath.IsAbs(path) {
		return "", errors.New(errors.CodeInvalidInput, "path must be absolute")
	}
	return filepath.Clean(path), nil
}

// isBroadRoot rejects overly broad roots: drive root, filesystem root, or home
// directory, unless explicitly allowed.
func isBroadRoot(path string) (bool, error) {
	cleaned := filepath.Clean(path)
	vol := filepath.VolumeName(cleaned)
	rest := strings.TrimPrefix(cleaned, vol)
	// Drive root on Windows (e.g. "C:\") or filesystem root on Unix ("/").
	if rest == "" || rest == string(os.PathSeparator) {
		return true, nil
	}
	// Home directory.
	home, err := os.UserHomeDir()
	if err == nil {
		homeCleaned := filepath.Clean(home)
		if cleaned == homeCleaned {
			return true, nil
		}
	}
	return false, nil
}
