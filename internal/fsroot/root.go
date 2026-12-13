package fsroot

import (
	"fmt"
	"io/fs"
	"os"
	"sync"
)

// Root is a workspace-confined filesystem handle backed by os.Root. All
// filesystem operations performed by tools must go through this handle.
//
// os.Root confines operations to the opened directory tree, including
// symlink resolutions that would otherwise escape the root. It is not a full
// OS sandbox: it does not prohibit every mount traversal or special
// filesystem object. Callers must still validate tool-supplied paths with
// ValidatePath before using them.
type Root struct {
	root *os.Root
	mu   sync.Mutex
}

// Open opens the workspace directory and returns a handle kept open for the
// application's lifetime. Close must be called during shutdown.
func Open(workspace string) (*Root, error) {
	r, err := os.OpenRoot(workspace)
	if err != nil {
		return nil, fmt.Errorf("open root: %w", err)
	}
	return &Root{root: r}, nil
}

// Close releases the root handle. It is safe to call after Close returns.
func (r *Root) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.root == nil {
		return nil
	}
	return r.root.Close()
}

// Open opens the named file relative to the workspace root.
func (r *Root) Open(name string) (*os.File, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.root == nil {
		return nil, fmt.Errorf("root closed: %w", fs.ErrClosed)
	}
	return r.root.Open(name)
}

// OpenDir opens the named directory relative to the workspace root as a
// bounded-iteration directory reader.
func (r *Root) OpenDir(name string) (fs.ReadDirFile, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.root == nil {
		return nil, fmt.Errorf("root closed: %w", fs.ErrClosed)
	}
	f, err := r.root.FS().Open(name)
	if err != nil {
		return nil, err
	}
	rd, ok := f.(fs.ReadDirFile)
	if !ok {
		f.Close()
		return nil, fmt.Errorf("%q: not a directory", name)
	}
	return rd, nil
}

// Stat returns file info for the named entry relative to the workspace root,
// following symlinks.
func (r *Root) Stat(name string) (os.FileInfo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.root == nil {
		return nil, fmt.Errorf("root closed: %w", fs.ErrClosed)
	}
	return r.root.Stat(name)
}

// Lstat returns file info for the named entry relative to the workspace root,
// without following symlinks.
func (r *Root) Lstat(name string) (os.FileInfo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.root == nil {
		return nil, fmt.Errorf("root closed: %w", fs.ErrClosed)
	}
	return r.root.Lstat(name)
}

// Readlink returns the target of the named symlink relative to the workspace
// root. The target is returned as stored and is not resolved or validated.
func (r *Root) Readlink(name string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.root == nil {
		return "", fmt.Errorf("root closed: %w", fs.ErrClosed)
	}
	return r.root.Readlink(name)
}

// ReadDir reads up to n entries from the named directory relative to the
// workspace root, supporting bounded iteration.
func (r *Root) ReadDir(name string, n int) ([]fs.DirEntry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.root == nil {
		return nil, fmt.Errorf("root closed: %w", fs.ErrClosed)
	}
	f, err := r.root.FS().Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	rd, ok := f.(fs.ReadDirFile)
	if !ok {
		return nil, fmt.Errorf("%q: not a directory", name)
	}
	return rd.ReadDir(n)
}
