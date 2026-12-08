// Package traversal provides a shared deterministic filesystem walker used by
// multiple tools (ls, grep, find, ...). All operations go through fsroot.Root
// for workspace confinement. Hidden-directory exclusion is applied before
// descent. Results are deterministic: entries are sorted by name within each
// directory.
package traversal

import (
	"context"
	"io/fs"
	"path"
	"sort"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

// TypeFilter controls which entry types are returned.
type TypeFilter int

const (
	TypeFilterAny TypeFilter = iota
	TypeFilterFile
	TypeFilterDirectory
	TypeFilterSymlink
)

// WalkOptions controls the traversal behavior.
type WalkOptions struct {
	StartPath      string     // root-relative starting path (default ".")
	Recursive      bool       // whether to recurse into directories
	MaxDepth       int        // max recursion depth (0 = unlimited)
	All            bool       // include hidden entries
	Include        []string   // glob patterns to include (matched against path)
	Exclude        []string   // glob patterns to exclude (exclude wins)
	TypeFilter     TypeFilter // file, directory, symlink, any
	FollowSymlinks bool       // whether to follow symlinks for recursion
	MaxEntries     int        // max total entries to return
}

// WalkResult contains the traversal results.
type WalkResult struct {
	Entries          []Entry
	TotalReturned    int
	EntriesInspected int
	Truncated        bool
	TruncationReason string
}

// Entry is a single traversal result.
type Entry struct {
	Path string // root-relative path (forward slashes)
	Name string // basename
	Type string // "file", "directory", "symlink"
}

// Walk traverses the filesystem starting at StartPath within root. Results are
// returned in deterministic order (name-sorted within each directory).
// Context cancellation is honored. Hidden directories are not traversed when
// All is false.
func Walk(ctx context.Context, root *fsroot.Root, opts WalkOptions) (*WalkResult, error) {
	start := opts.StartPath
	if start == "" {
		start = "."
	}
	start = path.Clean(start)

	result := &WalkResult{}
	remaining := opts.MaxEntries

	err := walkDir(ctx, root, start, 0, opts, result, &remaining)
	if err != nil {
		return nil, err
	}

	result.TotalReturned = len(result.Entries)
	if opts.MaxEntries > 0 && len(result.Entries) >= opts.MaxEntries {
		result.Truncated = true
		result.TruncationReason = "max_entries"
	}
	return result, nil
}

func walkDir(ctx context.Context, root *fsroot.Root, relPath string, depth int, opts WalkOptions, result *WalkResult, remaining *int) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}

	entries, err := root.ReadDir(relPath, -1)
	if err != nil {
		return errs.Wrap(errs.CodeIO, "read directory failed", err)
	}

	// Sort entries by name for deterministic output.
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	for _, de := range entries {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		name := de.Name()
		if !opts.All && isHidden(name) {
			continue
		}

		rel := relPath
		if rel == "." {
			rel = name
		} else {
			rel = rel + "/" + name
		}

		result.EntriesInspected++

		// Apply exclude filter first (exclude wins).
		if matchesAny(rel, opts.Exclude) {
			continue
		}
		// Apply include filter if supplied.
		if len(opts.Include) > 0 && !matchesAny(rel, opts.Include) {
			continue
		}

		// Determine type.
		entryType := entryTypeFromDirEntry(de)
		if !typeMatches(entryType, opts.TypeFilter) {
			continue
		}

		// Only add entries that pass the type filter.
		if opts.MaxEntries > 0 && *remaining <= 0 {
			result.Truncated = true
			result.TruncationReason = "max_entries"
			return nil
		}
		if opts.MaxEntries > 0 {
			*remaining--
		}

		result.Entries = append(result.Entries, Entry{
			Path: rel,
			Name: name,
			Type: entryType,
		})

		// Recurse into directories.
		if opts.Recursive && entryType == "directory" {
			// Hidden directories are not traversed when All=false (checked
			// above via isHidden).
			if opts.MaxDepth > 0 && depth >= opts.MaxDepth {
				continue
			}
			if err := walkDir(ctx, root, rel, depth+1, opts, result, remaining); err != nil {
				return err
			}
			if opts.MaxEntries > 0 && *remaining <= 0 {
				result.Truncated = true
				result.TruncationReason = "max_entries"
				return nil
			}
		}
	}
	return nil
}

func isHidden(name string) bool {
	return len(name) > 0 && name[0] == '.'
}

func entryTypeFromDirEntry(de fs.DirEntry) string {
	if de.IsDir() {
		return "directory"
	}
	if (de.Type() & fs.ModeSymlink) != 0 {
		return "symlink"
	}
	return "file"
}

func typeMatches(entryType string, filter TypeFilter) bool {
	switch filter {
	case TypeFilterAny:
		return true
	case TypeFilterFile:
		return entryType == "file"
	case TypeFilterDirectory:
		return entryType == "directory"
	case TypeFilterSymlink:
		return entryType == "symlink"
	}
	return true
}

func matchesAny(pth string, patterns []string) bool {
	for _, p := range patterns {
		if matched, _ := path.Match(p, pth); matched {
			return true
		}
		if matched, _ := path.Match(p, path.Base(pth)); matched {
			return true
		}
	}
	return false
}
