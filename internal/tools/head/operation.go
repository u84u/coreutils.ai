package head

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

const (
	DefaultLines    = 10
	HardMaxLines    = 5000
	DefaultMaxBytes = 65536
	HardMaxBytes    = 1048576

	// BinaryProbeBytes is the prefix checked for NUL bytes. The same size is
	// used by grep, so both tools agree on the binary policy.
	BinaryProbeBytes = 8192
)

// Input is the head tool input. Path is required.
type Input struct {
	RootID   string `json:"root_id,omitempty"`
	Path     string `json:"path"`
	Lines    int    `json:"lines,omitempty"`
	MaxBytes int    `json:"max_bytes,omitempty"`
}

// Output is the structured head result. Content holds the first lines of the
// file with their original terminators.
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

// splitLine splits on LF only, keeping the terminator and any CR, so content
// is byte-exact. The final unterminated line is returned at EOF.
func splitLine(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		return i + 1, data[:i+1], nil
	}
	if atEOF {
		if len(data) > 0 {
			return len(data), data, nil
		}
		return 0, nil, nil
	}
	return 0, nil, nil
}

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

	// Validate the file type before opening, so a FIFO or device cannot block.
	info, err := op.root.Stat(vpath)
	if err != nil {
		return nil, mapFSError(err)
	}
	if !info.Mode().IsRegular() {
		return nil, errs.New(errs.CodeNotFile, "path is not a regular file")
	}

	f, err := op.root.Open(vpath)
	if err != nil {
		return nil, mapFSError(err)
	}
	defer f.Close()

	br := bufio.NewReaderSize(f, BinaryProbeBytes)
	// A short read at end of file returns io.EOF with the bytes it has, and a
	// smaller buffer reports ErrBufferFull; both still return the probe bytes.
	probe, perr := br.Peek(BinaryProbeBytes)
	if perr != nil && !errors.Is(perr, io.EOF) && !errors.Is(perr, bufio.ErrBufferFull) {
		return nil, mapFSError(perr)
	}
	if bytes.IndexByte(probe, 0) >= 0 {
		return nil, errs.New(errs.CodeBinaryFile, "file appears to be binary")
	}

	out := &Output{Path: vpath, FileSize: info.Size()}
	scanner := bufio.NewScanner(br)
	scanner.Buffer(make([]byte, 4096), maxBytes)
	scanner.Split(splitLine)

	var content strings.Builder
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line := scanner.Bytes()
		if out.LinesReturned >= lines {
			out.Truncated = true
			out.TruncationReason = "max_lines"
			break
		}
		if out.BytesReturned+len(line) > maxBytes {
			out.Truncated = true
			out.TruncationReason = "max_bytes"
			break
		}
		content.Write(line)
		out.BytesReturned += len(line)
		out.LinesReturned++
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			out.Truncated = true
			out.TruncationReason = "max_bytes"
		} else {
			return nil, mapFSError(err)
		}
	}
	out.Content = content.String()
	return out, nil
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
