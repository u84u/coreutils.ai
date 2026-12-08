package cat

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

// splitLine splits on '\n' only, keeping the terminator in the token and
// preserving '\r' and any final unterminated line, so CRLF and
// no-final-newline files round-trip byte-exact.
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

type Operation struct {
	root *fsroot.Root
}

func NewOperation(root *fsroot.Root) *Operation {
	return &Operation{root: root}
}

func (op *Operation) Run(ctx context.Context, in Input) (*Output, error) {
	vpath, err := fsroot.ValidatePath(in.Path)
	if err != nil {
		return nil, err
	}

	encoding := strings.ToLower(in.Encoding)
	if encoding == "" {
		encoding = DefaultEncoding
	}
	if encoding != "utf-8" {
		return nil, errs.New(errs.CodeInvalidInput, "only utf-8 encoding is supported")
	}

	startLine := in.StartLine
	if startLine < DefaultStartLine {
		startLine = DefaultStartLine
	}
	maxLines := in.MaxLines
	if maxLines == 0 {
		maxLines = DefaultMaxLines
	}
	if maxLines > HardMaxLines {
		return nil, errs.New(errs.CodeInvalidInput, "max_lines exceeds hard maximum of 5000")
	}
	maxBytes := in.MaxBytes
	if maxBytes == 0 {
		maxBytes = DefaultMaxBytes
	}
	if maxBytes > HardMaxBytes {
		return nil, errs.New(errs.CodeInvalidInput, "max_bytes exceeds hard maximum of 1048576")
	}
	maxScanBytes := in.MaxScanBytes
	if maxScanBytes == 0 {
		maxScanBytes = DefaultMaxScanBytes
	}
	if maxScanBytes > HardMaxScanBytes {
		return nil, errs.New(errs.CodeInvalidInput, "max_scan_bytes exceeds hard maximum of 67108864")
	}

	// Validate the file type before opening or scanning, so non-regular
	// objects (FIFOs, devices, sockets) are rejected without blocking on a
	// read. Stat follows in-root symlinks per the documented policy.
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

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 16), int(maxScanBytes))
	scanner.Split(splitLine)

	out := &Output{
		Path:          vpath,
		StartLine:     startLine,
		FileSize:      info.Size(),
		EndLine:       startLine - 1,
		NextStartLine: startLine,
	}

	var content strings.Builder
	var scannedBytes int64
	var returnedBytes int
	var linesReturned int
	var lineNum int
	truncated := false
	var reason string

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		lineNum++
		token := scanner.Bytes()
		scannedBytes += int64(len(token))

		if bytes.IndexByte(token, '\x00') >= 0 {
			return nil, errs.New(errs.CodeBinaryFile, "file contains a NUL byte")
		}
		if !utf8.Valid(token) {
			return nil, errs.New(errs.CodeMalformedEncoding, "invalid UTF-8 sequence")
		}

		// Source-scan accounting includes bytes consumed while locating
		// start_line. Exceeding the scan limit is a hard error: we cannot
		// guarantee we have reached start_line.
		if scannedBytes > int64(maxScanBytes) {
			return nil, errs.New(errs.CodeScanLimit, "scan limit exceeded")
		}

		// Skip lines before start_line; they still consume the scan budget.
		if lineNum < startLine {
			continue
		}

		lineBytes := len(token)
		if in.NumberLines {
			lineBytes += len(strconv.Itoa(lineNum)) + 1 // number + tab
		}
		if linesReturned >= maxLines {
			truncated = true
			reason = "max_lines"
			break
		}
		if returnedBytes+lineBytes > maxBytes {
			truncated = true
			reason = "max_bytes"
			break
		}

		if in.NumberLines {
			content.WriteString(strconv.Itoa(lineNum))
			content.WriteByte('\t')
		}
		content.Write(token)
		returnedBytes += lineBytes
		linesReturned++
		out.EndLine = lineNum
		out.NextStartLine = lineNum + 1
	}

	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return nil, errs.New(errs.CodeScanLimit, "scan limit exceeded")
		}
		return nil, errs.Wrap(errs.CodeIO, "read failed", err)
	}

	out.Content = content.String()
	out.BytesReturned = returnedBytes
	out.LinesReturned = linesReturned
	out.Truncated = truncated
	out.TruncationReason = reason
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
	default:
		return errs.Wrap(errs.CodeIO, "filesystem operation failed", err)
	}
}
