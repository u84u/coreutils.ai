package find

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
	"github.com/u84u/coreutils.ai/internal/traversal"
)

const (
	DefaultMaxEntries     = 500
	HardMaxEntries        = 5000
	DefaultMaxDepth       = 16
	HardMaxDepth          = 64
	DefaultMaxOutputBytes = 65536
	HardMaxOutputBytes    = 1048576

	// Type values match ls and stat.
	TypeAny       = "any"
	TypeFile      = "file"
	TypeDirectory = "directory"
	TypeSymlink   = "symlink"
)

// Input is the find tool input. Find always traverses recursively; max_depth
// bounds the descent.
type Input struct {
	RootID         string   `json:"root_id,omitempty"`
	Path           string   `json:"path,omitempty"`
	Name           string   `json:"name,omitempty"`
	PathPattern    string   `json:"path_pattern,omitempty"`
	Type           string   `json:"type,omitempty"`
	Extension      string   `json:"extension,omitempty"`
	All            bool     `json:"all,omitempty"`
	Include        []string `json:"include,omitempty"`
	Exclude        []string `json:"exclude,omitempty"`
	MaxDepth       int      `json:"max_depth,omitempty"`
	MaxEntries     int      `json:"max_entries,omitempty"`
	MaxOutputBytes int      `json:"max_output_bytes,omitempty"`
}

// Entry is a single find result. Size is reported only for regular files.
type Entry struct {
	Path     string  `json:"path"`
	Type     string  `json:"type"`
	Size     *int64  `json:"size,omitempty"`
	Modified *string `json:"modified,omitempty"`
}

// Output is the structured find result.
type Output struct {
	Path             string  `json:"path"`
	Entries          []Entry `json:"entries"`
	TotalReturned    int     `json:"total_entries_returned"`
	EntriesInspected int     `json:"entries_inspected"`
	Truncated        bool    `json:"truncated"`
	TruncationReason string  `json:"truncation_reason,omitempty"`
}

type Operation struct {
	root *fsroot.Root
}

func NewOperation(root *fsroot.Root) *Operation {
	return &Operation{root: root}
}

func (op *Operation) Run(ctx context.Context, in Input) (*Output, error) {
	start := in.Path
	if start == "" {
		start = "."
	}
	vpath, err := fsroot.ValidatePath(start)
	if err != nil {
		return nil, err
	}

	typeFilter, err := parseType(in.Type)
	if err != nil {
		return nil, err
	}
	if in.Name != "" {
		if _, perr := path.Match(in.Name, ""); perr != nil {
			return nil, errs.Wrap(errs.CodeInvalidInput, "invalid name glob", perr)
		}
	}
	if in.PathPattern != "" {
		if _, perr := path.Match(in.PathPattern, ""); perr != nil {
			return nil, errs.Wrap(errs.CodeInvalidInput, "invalid path_pattern glob", perr)
		}
	}

	maxDepth := in.MaxDepth
	if maxDepth == 0 {
		maxDepth = DefaultMaxDepth
	}
	if maxDepth > HardMaxDepth {
		return nil, errs.New(errs.CodeInvalidInput, "max_depth exceeds hard maximum of 64")
	}
	maxEntries := in.MaxEntries
	if maxEntries == 0 {
		maxEntries = DefaultMaxEntries
	}
	if maxEntries > HardMaxEntries {
		return nil, errs.New(errs.CodeInvalidInput, "max_entries exceeds hard maximum of 5000")
	}
	maxOut := in.MaxOutputBytes
	if maxOut == 0 {
		maxOut = DefaultMaxOutputBytes
	}
	if maxOut > HardMaxOutputBytes {
		return nil, errs.New(errs.CodeInvalidInput, "max_output_bytes exceeds hard maximum of 1048576")
	}

	probe := &Output{Path: vpath, Entries: []Entry{}}
	if serializedSize(probe) > maxOut {
		return nil, errs.New(errs.CodeInvalidInput, "max_output_bytes too small for response metadata")
	}

	// A start path that is not a directory is matched as one entry, so
	// "find a single file" works like the real find.
	info, err := op.root.Lstat(vpath)
	if err != nil {
		return nil, mapFSError(err)
	}

	var candidates []traversal.Entry
	inspected := 0
	depthLimited := false
	if info.IsDir() {
		walk, werr := traversal.Walk(ctx, op.root, traversal.WalkOptions{
			StartPath:  vpath,
			Recursive:  true,
			MaxDepth:   maxDepth,
			All:        in.All,
			Include:    in.Include,
			Exclude:    in.Exclude,
			TypeFilter: typeFilter,
			MaxEntries: 0, // filtering happens after metadata matchers
		})
		if werr != nil {
			return nil, werr
		}
		candidates = walk.Entries
		inspected = walk.EntriesInspected
		depthLimited = walk.DepthLimited
	} else {
		candidates = []traversal.Entry{{Path: vpath, Name: filepath.Base(vpath), Type: lsType(info.Mode())}}
		inspected = 1
	}

	out := &Output{Path: vpath, Entries: []Entry{}}
	remaining := maxEntries
	for i, cand := range candidates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		typ := normalizeType(cand.Type)
		if !op.matches(cand.Path, cand.Name, typ, in) {
			continue
		}
		if remaining <= 0 {
			// Do not report truncation when no further entry matches.
			if op.anyMatch(candidates[i:], in) {
				out.Truncated = true
				out.TruncationReason = "max_entries"
			}
			break
		}

		entry, eerr := op.describe(cand.Path, typ)
		if eerr != nil {
			return nil, eerr
		}
		if entry == nil {
			continue // entry vanished between readdir and stat
		}
		out.Entries = append(out.Entries, *entry)
		remaining--
	}

	out.TotalReturned = len(out.Entries)
	out.EntriesInspected = inspected
	if !out.Truncated && depthLimited {
		out.Truncated = true
		out.TruncationReason = "max_depth"
	}

	if size := serializedSize(out); size > maxOut {
		out.Entries = truncateToBytes(out, maxOut)
		out.TotalReturned = len(out.Entries)
		out.Truncated = true
		out.TruncationReason = "output_bytes"
	}
	return out, nil
}

// anyMatch reports whether any candidate still matches the matchers.
func (op *Operation) anyMatch(candidates []traversal.Entry, in Input) bool {
	for _, cand := range candidates {
		if op.matches(cand.Path, cand.Name, normalizeType(cand.Type), in) {
			return true
		}
	}
	return false
}

// describe adds metadata for one matching entry.
func (op *Operation) describe(relPath, typ string) (*Entry, error) {
	info, err := op.root.Lstat(relPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, mapFSError(err)
	}
	mod := info.ModTime().UTC().Format(time.RFC3339)
	entry := &Entry{Path: relPath, Type: typ, Modified: &mod}
	if typ == TypeFile {
		size := info.Size()
		entry.Size = &size
	}
	return entry, nil
}

func (op *Operation) matches(relPath, name, typ string, in Input) bool {
	if in.Type != "" && in.Type != TypeAny && typ != in.Type {
		return false
	}
	if in.Extension != "" {
		ext := strings.TrimPrefix(in.Extension, ".")
		if ext == "" || typ != TypeFile || !strings.HasSuffix(name, "."+ext) {
			return false
		}
	}
	if in.Name != "" {
		ok, _ := path.Match(in.Name, name)
		if !ok {
			return false
		}
	}
	if in.PathPattern != "" {
		ok, _ := path.Match(in.PathPattern, relPath)
		if !ok {
			// Patterns without a separator usually target the base name.
			ok, _ = path.Match(in.PathPattern, name)
			if !ok {
				return false
			}
		}
	}
	return true
}

func parseType(t string) (traversal.TypeFilter, error) {
	switch t {
	case "", TypeAny:
		return traversal.TypeFilterAny, nil
	case TypeFile:
		return traversal.TypeFilterFile, nil
	case TypeDirectory:
		return traversal.TypeFilterDirectory, nil
	case TypeSymlink:
		return traversal.TypeFilterSymlink, nil
	default:
		return 0, errs.New(errs.CodeInvalidInput, "type must be one of any, file, directory, symlink")
	}
}

// normalizeType maps walker vocabulary ("special") to ls/stat vocabulary.
func normalizeType(typ string) string {
	if typ == "special" {
		return "other"
	}
	return typ
}

func lsType(m os.FileMode) string {
	switch {
	case m&os.ModeSymlink != 0:
		return TypeSymlink
	case m.IsDir():
		return TypeDirectory
	case m.IsRegular():
		return TypeFile
	default:
		return "other"
	}
}

func serializedSize(out *Output) int {
	b, err := json.Marshal(out)
	if err != nil {
		return 0
	}
	return len(b)
}

func truncateToBytes(out *Output, maxOut int) []Entry {
	kept := make([]Entry, len(out.Entries))
	copy(kept, out.Entries)
	for len(kept) > 0 {
		out.Entries = kept
		if size := serializedSize(out); size <= maxOut {
			return kept
		}
		kept = kept[:len(kept)-1]
	}
	out.Entries = []Entry{}
	return nil
}

func mapFSError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		return errs.Wrap(errs.CodeNotFound, "path not found", err)
	case errors.Is(err, os.ErrPermission):
		return errs.Wrap(errs.CodePermissionDenied, "permission denied", err)
	case errors.Is(err, syscall.ELOOP):
		return errs.Wrap(errs.CodeSymlinkLoop, "symlink loop detected", err)
	default:
		return errs.Wrap(errs.CodeIO, "filesystem operation failed", err)
	}
}
