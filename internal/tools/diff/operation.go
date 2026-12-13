package diff

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

const (
	ModeAuto   = "auto"
	ModeText   = "text"
	ModeBinary = "binary"

	DefaultContext   = 3
	HardMaxContext   = 20
	DefaultMaxOutput = 65536
	HardMaxOutput    = 1048576

	// maxInputBytes bounds each compared file.
	maxInputBytes = 8 * 1024 * 1024
	// maxLCSCells bounds the quadratic work of the line diff.
	maxLCSCells = 1000000
	// binaryProbeBytes is the prefix checked for NUL bytes.
	binaryProbeBytes = 8192
)

// Input is the diff tool input. Both paths are root-relative and use the same
// root.
type Input struct {
	RootID         string `json:"root_id,omitempty"`
	PathA          string `json:"path_a"`
	PathB          string `json:"path_b"`
	Mode           string `json:"mode,omitempty"`
	Context        int    `json:"context,omitempty"`
	MaxOutputBytes int    `json:"max_output_bytes,omitempty"`
}

// Hunk is one block of changes with its surrounding context. Lines start with
// a space (context), "-" (only in path_a), or "+" (only in path_b).
type Hunk struct {
	OldStart int      `json:"old_start"`
	OldLines int      `json:"old_lines"`
	NewStart int      `json:"new_start"`
	NewLines int      `json:"new_lines"`
	Lines    []string `json:"lines"`
}

// Output is the structured diff result. It is a simple line diff, not a GNU
// unified diff.
type Output struct {
	PathA            string `json:"path_a"`
	PathB            string `json:"path_b"`
	Mode             string `json:"mode"`
	Identical        bool   `json:"identical"`
	FileSizeA        int64  `json:"file_size_a"`
	FileSizeB        int64  `json:"file_size_b"`
	LinesAdded       int    `json:"lines_added"`
	LinesRemoved     int    `json:"lines_removed"`
	Hunks            []Hunk `json:"hunks"`
	HunkCount        int    `json:"hunk_count"`
	Truncated        bool   `json:"truncated"`
	TruncationReason string `json:"truncation_reason,omitempty"`
}

type Operation struct {
	root *fsroot.Root
}

func NewOperation(root *fsroot.Root) *Operation {
	return &Operation{root: root}
}

type opKind byte

const (
	opEqual  opKind = ' '
	opDelete opKind = '-'
	opInsert opKind = '+'
)

type op struct {
	kind opKind
	text string
}

func (op *Operation) Run(ctx context.Context, in Input) (*Output, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if in.PathA == "" || in.PathB == "" {
		return nil, errs.New(errs.CodeInvalidInput, "path_a and path_b are required")
	}
	vA, err := fsroot.ValidatePath(in.PathA)
	if err != nil {
		return nil, err
	}
	vB, err := fsroot.ValidatePath(in.PathB)
	if err != nil {
		return nil, err
	}

	mode := strings.ToLower(in.Mode)
	if mode == "" {
		mode = ModeAuto
	}
	if mode != ModeAuto && mode != ModeText && mode != ModeBinary {
		return nil, errs.New(errs.CodeInvalidInput, "mode must be auto, text, or binary")
	}
	contextLines := in.Context
	if contextLines == 0 {
		contextLines = DefaultContext
	}
	if contextLines < 0 || contextLines > HardMaxContext {
		return nil, errs.New(errs.CodeInvalidInput, "context exceeds hard maximum of 20")
	}
	maxOut := in.MaxOutputBytes
	if maxOut == 0 {
		maxOut = DefaultMaxOutput
	}
	if maxOut > HardMaxOutput {
		return nil, errs.New(errs.CodeInvalidInput, "max_output_bytes exceeds hard maximum of 1048576")
	}

	infoA, dataA, err := op.read(vA)
	if err != nil {
		return nil, err
	}
	infoB, dataB, err := op.read(vB)
	if err != nil {
		return nil, err
	}

	out := &Output{PathA: vA, PathB: vB, FileSizeA: infoA.Size(), FileSizeB: infoB.Size()}
	isBinary := bytes.IndexByte(firstBytes(dataA, binaryProbeBytes), 0) >= 0 ||
		bytes.IndexByte(firstBytes(dataB, binaryProbeBytes), 0) >= 0
	if mode == ModeBinary || (mode == ModeAuto && isBinary) {
		out.Mode = ModeBinary
		out.Identical = bytes.Equal(dataA, dataB)
		return out, nil
	}
	out.Mode = ModeText

	linesA := splitLines(dataA)
	linesB := splitLines(dataB)

	if len(linesA)*len(linesB) > maxLCSCells {
		// The line diff would need too much quadratic work. Report that the
		// files differ, without hunks, and say why.
		out.Identical = bytes.Equal(dataA, dataB)
		if !out.Identical {
			out.Truncated = true
			out.TruncationReason = "complexity_limit"
		}
		out.Hunks = []Hunk{}
		return out, nil
	}

	ops := diffLines(linesA, linesB)
	for _, o := range ops {
		if o.kind == opInsert {
			out.LinesAdded++
		} else if o.kind == opDelete {
			out.LinesRemoved++
		}
	}
	out.Identical = out.LinesAdded == 0 && out.LinesRemoved == 0
	if out.Identical {
		out.Hunks = []Hunk{}
		return out, nil
	}
	out.Hunks = buildHunks(ops, contextLines)
	out.HunkCount = len(out.Hunks)

	if size := serializedSize(out); size > maxOut {
		out.Hunks = truncateHunks(out, maxOut)
		out.HunkCount = len(out.Hunks)
		out.Truncated = true
		out.TruncationReason = "max_output_bytes"
	}
	return out, nil
}

// read validates the entry, opens it and returns at most maxInputBytes.
func (op *Operation) read(vpath string) (os.FileInfo, []byte, error) {
	info, err := op.root.Stat(vpath)
	if err != nil {
		return nil, nil, mapFSError(err)
	}
	if !info.Mode().IsRegular() {
		return nil, nil, errs.New(errs.CodeNotFile, "path is not a regular file")
	}
	if info.Size() > maxInputBytes {
		return nil, nil, errs.New(errs.CodeResourceLimit, "file exceeds the 8 MiB diff input limit")
	}
	f, err := op.root.Open(vpath)
	if err != nil {
		return nil, nil, mapFSError(err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxInputBytes+1))
	if err != nil {
		return nil, nil, mapFSError(err)
	}
	if len(data) > maxInputBytes {
		return nil, nil, errs.New(errs.CodeResourceLimit, "file exceeds the 8 MiB diff input limit")
	}
	return info, data, nil
}

func firstBytes(b []byte, n int) []byte {
	if len(b) < n {
		return b
	}
	return b[:n]
}

// splitLines splits on LF only. A trailing newline does not create an empty
// final line, so "a\n" and "a" compare as the same single line. CR is kept,
// so a CRLF file differs from an LF file on every line.
func splitLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	trimmed := data
	if trimmed[len(trimmed)-1] == '\n' {
		trimmed = trimmed[:len(trimmed)-1]
	}
	parts := bytes.Split(trimmed, []byte{'\n'})
	lines := make([]string, len(parts))
	for i, p := range parts {
		lines[i] = string(p)
	}
	return lines
}

// diffLines returns an edit script from a longest-common-subsequence table.
func diffLines(a, b []string) []op {
	n, m := len(a), len(b)
	w := m + 1
	lcs := make([]int32, (n+1)*w)
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i*w+j] = lcs[(i+1)*w+j+1] + 1
			} else if lcs[(i+1)*w+j] >= lcs[i*w+j+1] {
				lcs[i*w+j] = lcs[(i+1)*w+j]
			} else {
				lcs[i*w+j] = lcs[i*w+j+1]
			}
		}
	}

	ops := make([]op, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			ops = append(ops, op{opEqual, a[i]})
			i++
			j++
		} else if lcs[(i+1)*w+j] >= lcs[i*w+j+1] {
			ops = append(ops, op{opDelete, a[i]})
			i++
		} else {
			ops = append(ops, op{opInsert, b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, op{opDelete, a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, op{opInsert, b[j]})
	}
	return ops
}

// buildHunks groups changes into hunks with up to context equal lines around
// them. Nearby hunks are merged.
func buildHunks(ops []op, contextLines int) []Hunk {
	oldAt := make([]int, len(ops)+1)
	newAt := make([]int, len(ops)+1)
	for i, o := range ops {
		oldAt[i+1] = oldAt[i]
		newAt[i+1] = newAt[i]
		switch o.kind {
		case opEqual:
			oldAt[i+1]++
			newAt[i+1]++
		case opDelete:
			oldAt[i+1]++
		case opInsert:
			newAt[i+1]++
		}
	}

	type window struct{ start, end int }
	var windows []window
	for i, o := range ops {
		if o.kind == opEqual {
			continue
		}
		start := i - contextLines
		if start < 0 {
			start = 0
		}
		end := i + 1 + contextLines
		if end > len(ops) {
			end = len(ops)
		}
		if len(windows) > 0 && start <= windows[len(windows)-1].end {
			if end > windows[len(windows)-1].end {
				windows[len(windows)-1].end = end
			}
			continue
		}
		windows = append(windows, window{start, end})
	}

	hunks := make([]Hunk, 0, len(windows))
	for _, w := range windows {
		h := Hunk{
			OldStart: oldAt[w.start] + 1,
			OldLines: oldAt[w.end] - oldAt[w.start],
			NewStart: newAt[w.start] + 1,
			NewLines: newAt[w.end] - newAt[w.start],
		}
		for _, o := range ops[w.start:w.end] {
			h.Lines = append(h.Lines, string(o.kind)+o.text)
		}
		hunks = append(hunks, h)
	}
	return hunks
}

func serializedSize(out *Output) int {
	b, err := json.Marshal(out)
	if err != nil {
		return 0
	}
	return len(b)
}

func truncateHunks(out *Output, maxOut int) []Hunk {
	kept := make([]Hunk, len(out.Hunks))
	copy(kept, out.Hunks)
	for len(kept) > 0 {
		out.Hunks = kept
		if size := serializedSize(out); size <= maxOut {
			return kept
		}
		kept = kept[:len(kept)-1]
	}
	out.Hunks = []Hunk{}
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
