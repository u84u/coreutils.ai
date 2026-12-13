package tree

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"strings"
	"syscall"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
	"github.com/u84u/coreutils.ai/internal/traversal"
)

const (
	DefaultMaxDepth       = 16
	HardMaxDepth          = 64
	DefaultMaxEntries     = 500
	HardMaxEntries        = 5000
	DefaultMaxOutputBytes = 65536
	HardMaxOutputBytes    = 1048576

	// Type values match ls, stat and find.
	TypeFile      = "file"
	TypeDirectory = "directory"
	TypeSymlink   = "symlink"
	TypeOther     = "other"
)

// Input is the tree tool input. Path defaults to the workspace root.
type Input struct {
	RootID          string   `json:"root_id,omitempty"`
	Path            string   `json:"path,omitempty"`
	MaxDepth        int      `json:"max_depth,omitempty"`
	All             bool     `json:"all,omitempty"`
	Include         []string `json:"include,omitempty"`
	Exclude         []string `json:"exclude,omitempty"`
	MaxEntries      int      `json:"max_entries,omitempty"`
	MaxOutputBytes  int      `json:"max_output_bytes,omitempty"`
	DirectoriesOnly bool     `json:"directories_only,omitempty"`
}

// Entry is one node in the returned hierarchy. Depth is relative to the start
// path: direct children of the start path are depth 1.
type Entry struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Type  string `json:"type"`
	Depth int    `json:"depth"`
}

// Output is the structured tree result. DirectoryCount and FileCount cover the
// returned entries only, so they are partial when Truncated is true.
type Output struct {
	Path             string  `json:"path"`
	Entries          []Entry `json:"entries"`
	TotalReturned    int     `json:"total_entries_returned"`
	EntriesInspected int     `json:"entries_inspected"`
	DirectoryCount   int     `json:"directory_count"`
	FileCount        int     `json:"file_count"`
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
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	start := in.Path
	if start == "" {
		start = "."
	}
	vpath, err := fsroot.ValidatePath(start)
	if err != nil {
		return nil, err
	}

	// tree lists a directory, so a file start path is an input error rather
	// than a walk failure.
	info, err := op.root.Stat(vpath)
	if err != nil {
		return nil, mapFSError(err)
	}
	if !info.IsDir() {
		return nil, errs.New(errs.CodeInvalidInput, "path is not a directory")
	}

	for _, pattern := range append(append([]string{}, in.Include...), in.Exclude...) {
		if _, perr := path.Match(pattern, ""); perr != nil {
			return nil, errs.Wrap(errs.CodeInvalidInput, "invalid glob pattern", perr)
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

	typeFilter := traversal.TypeFilterAny
	if in.DirectoriesOnly {
		typeFilter = traversal.TypeFilterDirectory
	}

	// The walker's depth counts directory descents, so it yields one level more
	// than maxDepth. That extra level shows whether the depth limit dropped
	// anything. The walker's entry budget counts every yielded entry, so one
	// extra entry is requested to tell a full result from a truncated one.
	res, err := traversal.Walk(ctx, op.root, traversal.WalkOptions{
		StartPath:  vpath,
		Recursive:  true,
		MaxDepth:   maxDepth,
		All:        in.All,
		Include:    in.Include,
		Exclude:    in.Exclude,
		TypeFilter: typeFilter,
		MaxEntries: maxEntries + 1,
	})
	if err != nil {
		return nil, mapFSError(err)
	}

	out := &Output{Path: vpath, EntriesInspected: res.EntriesInspected}
	baseDepth := pathDepth(vpath)
	depthDropped := false
	for _, cand := range res.Entries {
		depth := pathDepth(cand.Path) - baseDepth
		if depth > maxDepth {
			depthDropped = true
			continue
		}
		typ := normalizeType(cand.Type)
		out.Entries = append(out.Entries, Entry{
			Path:  cand.Path,
			Name:  cand.Name,
			Type:  typ,
			Depth: depth,
		})
		switch typ {
		case TypeDirectory:
			out.DirectoryCount++
		case TypeFile:
			out.FileCount++
		}
	}
	if depthDropped {
		out.Truncated = true
		out.TruncationReason = "max_depth"
	}
	if len(out.Entries) > maxEntries {
		out.Entries = out.Entries[:maxEntries]
		out.DirectoryCount, out.FileCount = countTypes(out.Entries)
		out.Truncated = true
		out.TruncationReason = "max_entries"
	} else if res.Truncated && res.TruncationReason == "max_entries" {
		out.Truncated = true
		out.TruncationReason = "max_entries"
	}
	out.TotalReturned = len(out.Entries)

	if size := serializedSize(out); size > maxOut {
		out.Entries = truncateToBytes(out, maxOut)
		out.TotalReturned = len(out.Entries)
		out.DirectoryCount, out.FileCount = countTypes(out.Entries)
		out.Truncated = true
		out.TruncationReason = "output_bytes"
	}
	return out, nil
}

// pathDepth counts path segments. The workspace root (".") has depth 0.
func pathDepth(p string) int {
	if p == "" || p == "." {
		return 0
	}
	return strings.Count(p, "/") + 1
}

func countTypes(entries []Entry) (dirs, files int) {
	for _, e := range entries {
		switch e.Type {
		case TypeDirectory:
			dirs++
		case TypeFile:
			files++
		}
	}
	return dirs, files
}

// normalizeType maps walker vocabulary ("special") to ls/stat vocabulary.
func normalizeType(typ string) string {
	if typ == "special" {
		return TypeOther
	}
	return typ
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
