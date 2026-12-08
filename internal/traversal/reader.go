// Package traversal provides shared filesystem traversal primitives used by
// multiple tools (ls, grep, find, ...). This file contains a bounded,
// context-aware streaming line reader.

package traversal

import (
	"bytes"
	"context"
	"io"
	"sync"

	errs "github.com/u84u/coreutils.ai/internal/errors"
)

// LineReader reads lines from an io.Reader with bounded memory and context
// cancellation. Lines are terminated by LF (\n); CRLF (\r\n) is stripped to
// LF. The final line need not be terminated. Oversize lines yield a
// SCAN_LIMIT error rather than silent clipping.
//
// The reader does not use bufio.Scanner, avoiding its default 64 KiB token
// size limit. Max line size is configurable.
type LineReader struct {
	mu      sync.Mutex
	r       io.Reader
	buf     []byte // read-ahead buffer
	line    []byte // accumulated line data (no terminator yet)
	maxLine int    // maximum line bytes (0 = unlimited)
	eof     bool   // reached EOF
	err     error  // sticky error
}

// NewLineReader creates a line reader for r with the given maximum line size
// in bytes (0 means unlimited).
func NewLineReader(r io.Reader, maxLine int) *LineReader {
	return &LineReader{
		r:       r,
		buf:     make([]byte, 4096),
		maxLine: maxLine,
	}
}

// NextLine returns the next line without its terminator, or io.EOF at end of
// input. A SCAN_LIMIT error is returned if a line exceeds maxLine bytes.
// Context cancellation is checked between lines.
func (lr *LineReader) NextLine(ctx context.Context) ([]byte, error) {
	lr.mu.Lock()
	defer lr.mu.Unlock()

	if lr.err != nil {
		return nil, lr.err
	}
	if lr.eof && len(lr.line) == 0 {
		return nil, io.EOF
	}

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	for {
		idx := bytes.IndexByte(lr.line, '\n')
		if idx >= 0 {
			line := lr.line[:idx]
			// Strip trailing CR for CRLF.
			if len(line) > 0 && line[len(line)-1] == '\r' {
				line = line[:len(line)-1]
			}
			if lr.maxLine > 0 && len(line) > lr.maxLine {
				lr.err = errs.New(errs.CodeScanLimit, "line exceeds max bytes")
				return nil, lr.err
			}
			lr.line = lr.line[idx+1:]
			if len(lr.line) == 0 {
				lr.line = nil
			}
			return line, nil
		}

		// No terminator found. If at EOF, return remaining data as final line.
		if lr.eof {
			line := lr.line
			lr.line = nil
			if len(line) == 0 {
				return nil, io.EOF
			}
			if len(line) > 0 && line[len(line)-1] == '\r' {
				line = line[:len(line)-1]
			}
			if lr.maxLine > 0 && len(line) > lr.maxLine {
				lr.err = errs.New(errs.CodeScanLimit, "line exceeds max bytes")
				return nil, lr.err
			}
			return line, nil
		}

		// Prevent unbounded growth on unterminated lines.
		if lr.maxLine > 0 && len(lr.line) > lr.maxLine {
			lr.err = errs.New(errs.CodeScanLimit, "line exceeds max bytes")
			return nil, lr.err
		}

		n, err := lr.r.Read(lr.buf)
		if n > 0 {
			lr.line = append(lr.line, lr.buf[:n]...)
		}
		if err == io.EOF {
			lr.eof = true
		} else if err != nil {
			lr.err = err
			return nil, err
		}
	}
}
