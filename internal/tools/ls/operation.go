package ls

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sort"
	"time"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

const (
	DefaultMaxEntries     = 500
	HardMaxEntries        = 5000
	DefaultMaxDepth       = 16
	HardMaxDepth          = 64
	DefaultMaxOutputBytes = 65536
	HardMaxOutputBytes    = 1048576

	readBatch = 256
)

// Entry is a single directory entry in the ls output.
type Entry struct {
	Name     string  `json:"name"`
	Path     string  `json:"path"`
	Type     string  `json:"type"`
	Size     *int64  `json:"size,omitempty"`
	Modified *string `json:"modified,omitempty"`

	// Sort keys are always recorded so sort=size/modified works without
	// long=true. They are never serialized.
	sortSize     int64
	sortModified time.Time
}

// Output is the structured ls result.
type Output struct {
	Path             string  `json:"path"`
	Entries          []Entry `json:"entries"`
	TotalReturned    int     `json:"total_entries_returned"`
	EntriesInspected int     `json:"entries_inspected"`
	Truncated        bool    `json:"truncated"`
	TruncationReason string  `json:"truncation_reason,omitempty"`
}

// Input is the ls tool input.
type Input struct {
	RootID          string `json:"root_id,omitempty"`
	Path            string `json:"path,omitempty"`
	All             bool   `json:"all,omitempty"`
	Long            bool   `json:"long,omitempty"`
	Recursive       bool   `json:"recursive,omitempty"`
	Sort            string `json:"sort,omitempty"`
	Reverse         bool   `json:"reverse,omitempty"`
	DirectoriesOnly bool   `json:"directories_only,omitempty"`
	FilesOnly       bool   `json:"files_only,omitempty"`
	MaxEntries      int    `json:"max_entries,omitempty"`
	MaxDepth        int    `json:"max_depth,omitempty"`
	MaxOutputBytes  int    `json:"max_output_bytes,omitempty"`
}

type dirEntry struct {
	entry Entry
	isDir bool
}

type collectState struct {
	budget       int
	inspected    int
	maxDepth     int
	recursive    bool
	reverse      bool
	sortKey      string
	exhausted    bool
	depthLimited bool
}

type Operation struct {
	root *fsroot.Root
}

func NewOperation(root *fsroot.Root) *Operation {
	return &Operation{root: root}
}

func (op *Operation) Run(ctx context.Context, in Input) (*Output, error) {
	path := in.Path
	if path == "" {
		path = "."
	}
	vpath, err := fsroot.ValidatePath(path)
	if err != nil {
		return nil, err
	}

	sortKey := in.Sort
	if sortKey == "" {
		sortKey = "name"
	}
	if sortKey != "name" && sortKey != "size" && sortKey != "modified" {
		return nil, errs.New(errs.CodeInvalidInput, "sort must be one of name, size, modified")
	}
	if in.DirectoriesOnly && in.FilesOnly {
		return nil, errs.New(errs.CodeInvalidInput, "directories_only and files_only are mutually exclusive")
	}

	maxEntries := in.MaxEntries
	if maxEntries == 0 {
		maxEntries = DefaultMaxEntries
	}
	if maxEntries > HardMaxEntries {
		return nil, errs.New(errs.CodeInvalidInput, "max_entries exceeds hard maximum of 5000")
	}
	maxDepth := in.MaxDepth
	if maxDepth == 0 {
		maxDepth = DefaultMaxDepth
	}
	if maxDepth > HardMaxDepth {
		return nil, errs.New(errs.CodeInvalidInput, "max_depth exceeds hard maximum of 64")
	}
	maxOut := in.MaxOutputBytes
	if maxOut == 0 {
		maxOut = DefaultMaxOutputBytes
	}
	if maxOut > HardMaxOutputBytes {
		return nil, errs.New(errs.CodeInvalidInput, "max_output_bytes exceeds hard maximum of 1048576")
	}

	probe := &Output{Path: vpath}
	if serializedSize(probe) > maxOut {
		return nil, errs.New(errs.CodeInvalidInput, "max_output_bytes too small for response metadata")
	}

	st := &collectState{
		budget:    maxEntries,
		maxDepth:  maxDepth,
		recursive: in.Recursive,
		reverse:   in.Reverse,
		sortKey:   sortKey,
	}

	flat, err := op.collect(ctx, vpath, 0, in, st)
	if err != nil {
		return nil, err
	}

	out := &Output{Path: vpath}
	for _, de := range flat {
		if op.filter(de.entry, in) {
			out.Entries = append(out.Entries, de.entry)
		}
	}
	out.TotalReturned = len(out.Entries)
	out.EntriesInspected = st.inspected

	if st.exhausted {
		out.Truncated = true
		out.TruncationReason = "max_entries"
	} else if st.depthLimited {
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

func (op *Operation) collect(ctx context.Context, relPath string, depth int, in Input, st *collectState) ([]dirEntry, error) {
	rd, err := op.root.OpenDir(relPath)
	if err != nil {
		return nil, mapFSError(err)
	}
	defer rd.Close()

	var pending []dirEntry
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		batch, rerr := rd.ReadDir(readBatch)
		for _, de := range batch {
			st.inspected++
			name := de.Name()
			entry, isDir, cerr := op.classify(relPath, name, in.Long)
			if cerr != nil {
				return nil, cerr
			}
			if entry == nil {
				continue
			}

			// Only entries that pass the output filter consume max_entries.
			// Skipped hidden or filtered-out entries must not starve the
			// visible result set.
			listed := op.filter(*entry, in)
			if listed {
				if st.budget <= 0 {
					st.exhausted = true
					break
				}
				st.budget--
			}

			if listed || (st.recursive && isDir) {
				pending = append(pending, dirEntry{entry: *entry, isDir: isDir})
			}

			// A directory at the depth limit is only truncation if it
			// actually contains an entry that would have been listed.
			if st.recursive && isDir && depth >= st.maxDepth && !st.depthLimited && (in.All || !isHidden(name)) {
				found, herr := op.hasListedChild(entry.Path, in)
				if herr != nil {
					return nil, herr
				}
				if found {
					st.depthLimited = true
				}
			}
		}
		if st.exhausted {
			break
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return nil, mapFSError(rerr)
		}
	}

	sortPending(pending, st.sortKey, st.reverse)

	var out []dirEntry
	for _, de := range pending {
		out = append(out, de)
		// Hidden directories are never traversed when all=false, so visible
		// descendants of hidden directories cannot leak into the output.
		if st.recursive && de.isDir && depth < st.maxDepth && st.budget > 0 && (in.All || !isHidden(de.entry.Name)) {
			children, cerr := op.collect(ctx, de.entry.Path, depth+1, in, st)
			if cerr != nil {
				return nil, cerr
			}
			out = append(out, children...)
			if st.exhausted {
				break
			}
		}
	}
	return out, nil
}

// isHidden reports whether a path entry name is hidden (dot-prefixed).
func isHidden(name string) bool {
	return len(name) > 0 && name[0] == '.'
}

func (op *Operation) classify(dir string, name string, long bool) (*Entry, bool, error) {
	full := joinPath(dir, name)
	info, err := op.root.Lstat(full)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, mapFSError(err)
	}
	typ := entryType(info.Mode())
	entry := &Entry{
		Name:         name,
		Path:         full,
		Type:         typ,
		sortSize:     info.Size(),
		sortModified: info.ModTime(),
	}
	if long {
		size := entry.sortSize
		entry.Size = &size
		mod := entry.sortModified.UTC().Format(time.RFC3339)
		entry.Modified = &mod
	}
	return entry, typ == "directory", nil
}

func entryType(m os.FileMode) string {
	switch {
	case m&os.ModeSymlink != 0:
		return "symlink"
	case m.IsDir():
		return "directory"
	case m.IsRegular():
		return "file"
	default:
		return "other"
	}
}

// hasListedChild reports whether dir contains at least one entry that the
// given input's filter would return. It is used to decide whether hitting
// max_depth actually dropped content.
func (op *Operation) hasListedChild(relPath string, in Input) (bool, error) {
	rd, err := op.root.OpenDir(relPath)
	if err != nil {
		// If the directory cannot be read, content was not listed either way;
		// treat it as limited rather than failing the whole listing.
		return true, nil
	}
	defer rd.Close()

	for {
		batch, rerr := rd.ReadDir(readBatch)
		for _, de := range batch {
			probe := Entry{Name: de.Name(), Type: entryType(de.Type())}
			if op.filter(probe, in) {
				return true, nil
			}
		}
		if rerr == io.EOF {
			return false, nil
		}
		if rerr != nil {
			return true, nil
		}
	}
}

func (op *Operation) filter(entry Entry, in Input) bool {
	if !in.All && len(entry.Name) > 0 && entry.Name[0] == '.' {
		return false
	}
	if in.DirectoriesOnly && entry.Type != "directory" {
		return false
	}
	if in.FilesOnly && entry.Type != "file" {
		return false
	}
	return true
}

func joinPath(dir, name string) string {
	if dir == "." {
		return name
	}
	return dir + "/" + name
}

func sortPending(entries []dirEntry, sortKey string, reverse bool) {
	sort.SliceStable(entries, func(i, j int) bool {
		switch sortKey {
		case "size":
			if si, sj := entries[i].entry.sizeValue(), entries[j].entry.sizeValue(); si != sj {
				return si < sj
			}
			// Deterministic tie-break for equal sizes.
			return entries[i].entry.Name < entries[j].entry.Name
		case "modified":
			mi, mj := entries[i].entry.sortModified, entries[j].entry.sortModified
			if !mi.Equal(mj) {
				return mi.Before(mj)
			}
			// Deterministic tie-break for equal modification times.
			return entries[i].entry.Name < entries[j].entry.Name
		default:
			return entries[i].entry.Name < entries[j].entry.Name
		}
	})
	if reverse {
		for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
			entries[i], entries[j] = entries[j], entries[i]
		}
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
	out.Entries = nil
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
	default:
		return errs.Wrap(errs.CodeIO, "filesystem operation failed", err)
	}
}

func (e Entry) sizeValue() int64 {
	return e.sortSize
}
