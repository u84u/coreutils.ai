package tail

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"syscall"
	"unicode/utf8"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

const (
	DefaultLines    = 10
	HardMaxLines    = 5000
	DefaultMaxBytes = 65536
	HardMaxBytes    = 1048576

	// readBlock is the reverse-scan block size.
	readBlock = 32 * 1024
	// hardMaxScanBytes bounds the reverse scan, so a huge file without
	// newlines cannot make the call read the whole file.
	hardMaxScanBytes = 8 * 1024 * 1024
)

// Input is the tail tool input. Path is required.
type Input struct {
	RootID   string `json:"root_id,omitempty"`
	Path     string `json:"path"`
	Lines    int    `json:"lines,omitempty"`
	MaxBytes int    `json:"max_bytes,omitempty"`
}

// Output is the structured tail result. Content holds complete trailing lines
// with their original terminators.
type Output struct {
	Path             string `json:"path"`
	Content          string `json:"content"`
	LinesReturned    int    `json:"lines_returned"`
	BytesReturned    int    `json:"bytes_returned"`
	FileSize         int64  `json:"file_size"`
	Truncated        bool   `json:"truncated"`
	TruncationReason string `json:"truncation_reason,omitempty"`
}

type Operation struct {
	root *fsroot.Root
}

func NewOperation(root *fsroot.Root) *Operation {
	return &Operation{root: root}
}

type span struct{ start, end int }

func (op *Operation) Run(ctx context.Context, in Input) (*Output, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if in.Path == "" {
		return nil, errs.New(errs.CodeInvalidInput, "path is required")
	}
	vpath, err := fsroot.ValidatePath(in.Path)
	if err != nil {
		return nil, err
	}

	lines := in.Lines
	if lines <= 0 {
		lines = DefaultLines
	}
	if lines > HardMaxLines {
		return nil, errs.New(errs.CodeInvalidInput, "lines exceeds hard maximum of 5000")
	}
	maxBytes := in.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if maxBytes > HardMaxBytes {
		return nil, errs.New(errs.CodeInvalidInput, "max_bytes exceeds hard maximum of 1048576")
	}

	info, err := op.root.Stat(vpath)
	if err != nil {
		return nil, mapFSError(err)
	}
	if !info.Mode().IsRegular() {
		return nil, errs.New(errs.CodeNotFile, "path is not a regular file")
	}

	out := &Output{Path: vpath, FileSize: info.Size()}
	if info.Size() == 0 {
		return out, nil
	}

	f, err := op.root.Open(vpath)
	if err != nil {
		return nil, mapFSError(err)
	}
	defer f.Close()

	data, fromStart, err := readTail(ctx, f, info.Size(), lines)
	if err != nil {
		return nil, err
	}

	spans := lineSpans(data)
	// A buffer that starts mid-file begins with a partial line, which is not a
	// line of the file and must not be returned.
	partial := false
	if !fromStart && len(spans) > 0 {
		spans = spans[1:]
		partial = true
	}
	droppedLines := 0
	if len(spans) > lines {
		droppedLines = len(spans) - lines
		spans = spans[len(spans)-lines:]
	}

	// Drop leading lines until the content fits the byte budget. A single line
	// larger than the budget is not partially returned.
	start := len(data)
	if len(spans) > 0 {
		start = spans[0].start
	}
	droppedBytes := 0
	for len(spans) > 1 && len(data)-start > maxBytes {
		spans = spans[1:]
		start = spans[0].start
		droppedBytes++
	}
	if len(spans) == 1 && len(data)-start > maxBytes {
		spans = nil
		start = len(data)
		droppedBytes++
	}

	switch {
	case !fromStart && len(spans) < lines && droppedBytes == 0 && droppedLines == 0:
		// The scan cap stopped the reverse read before enough lines were seen.
		out.Truncated, out.TruncationReason = true, "scan_limit"
	case droppedBytes > 0:
		out.Truncated, out.TruncationReason = true, "max_bytes"
	case droppedLines > 0, partial:
		out.Truncated, out.TruncationReason = true, "max_lines"
	}

	content := data[start:]
	if bytes.IndexByte(content, 0) >= 0 {
		return nil, errs.New(errs.CodeBinaryFile, "file appears to be binary")
	}
	if !utf8.Valid(content) {
		return nil, errs.New(errs.CodeMalformedEncoding, "content is not valid UTF-8")
	}

	out.Content = string(content)
	out.BytesReturned = len(content)
	out.LinesReturned = len(spans)
	return out, nil
}

// readTail reads at most hardMaxScanBytes from the end of the file, stopping
// once lines+1 newlines are found. It reports whether the buffer starts at the
// beginning of the file.
func readTail(ctx context.Context, f *os.File, size int64, lines int) ([]byte, bool, error) {
	want := lines + 1
	var chunks [][]byte
	pos := size
	scanned := int64(0)
	newlines := 0
	for pos > 0 && newlines < want && scanned < hardMaxScanBytes {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		n := int64(readBlock)
		if n > pos {
			n = pos
		}
		pos -= n
		if _, err := f.Seek(pos, io.SeekStart); err != nil {
			return nil, false, mapFSError(err)
		}
		chunk := make([]byte, n)
		if _, err := io.ReadFull(f, chunk); err != nil {
			return nil, false, mapFSError(err)
		}
		newlines += bytes.Count(chunk, []byte{'\n'})
		chunks = append(chunks, chunk)
		scanned += n
	}

	data := make([]byte, 0, scanned)
	for i := len(chunks) - 1; i >= 0; i-- {
		data = append(data, chunks[i]...)
	}
	return data, pos == 0, nil
}

// lineSpans splits data into lines by LF. Each span includes its terminator;
// a trailing newline does not create an empty final line.
func lineSpans(data []byte) []span {
	var spans []span
	i := 0
	for i < len(data) {
		j := bytes.IndexByte(data[i:], '\n')
		if j < 0 {
			spans = append(spans, span{i, len(data)})
			break
		}
		spans = append(spans, span{i, i + j + 1})
		i += j + 1
	}
	return spans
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
