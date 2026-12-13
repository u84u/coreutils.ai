package wc

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"syscall"
	"unicode"
	"unicode/utf8"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

const (
	DefaultMaxScanBytes = 8 * 1024 * 1024
	HardMaxScanBytes    = 64 * 1024 * 1024

	// readChunk bounds the memory used by the scan.
	readChunk = 64 * 1024
)

// Input is the wc tool input. Path is required. When no count is requested,
// lines, words, and bytes are reported.
type Input struct {
	RootID       string `json:"root_id,omitempty"`
	Path         string `json:"path"`
	Lines        bool   `json:"lines,omitempty"`
	Words        bool   `json:"words,omitempty"`
	Bytes        bool   `json:"bytes,omitempty"`
	Runes        bool   `json:"runes,omitempty"`
	MaxScanBytes int    `json:"max_scan_bytes,omitempty"`
}

// Output is the structured wc result. Only requested counts are set. Counts
// cover the scanned prefix when ScanComplete is false.
type Output struct {
	Path             string `json:"path"`
	Lines            *int64 `json:"lines,omitempty"`
	Words            *int64 `json:"words,omitempty"`
	Bytes            int64  `json:"bytes"`
	Runes            *int64 `json:"runes,omitempty"`
	FileSize         int64  `json:"file_size"`
	ScannedBytes     int64  `json:"scanned_bytes"`
	ScanComplete     bool   `json:"scan_complete"`
	TruncationReason string `json:"truncation_reason,omitempty"`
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
	if in.Path == "" {
		return nil, errs.New(errs.CodeInvalidInput, "path is required")
	}
	vpath, err := fsroot.ValidatePath(in.Path)
	if err != nil {
		return nil, err
	}

	countLines, countWords, countBytes, countRunes := in.Lines, in.Words, in.Bytes, in.Runes
	if !countLines && !countWords && !countBytes && !countRunes {
		countLines, countWords, countBytes = true, true, true
	}
	maxScan := in.MaxScanBytes
	if maxScan <= 0 {
		maxScan = DefaultMaxScanBytes
	}
	if maxScan > HardMaxScanBytes {
		return nil, errs.New(errs.CodeInvalidInput, "max_scan_bytes exceeds hard maximum of 67108864")
	}

	info, err := op.root.Stat(vpath)
	if err != nil {
		return nil, mapFSError(err)
	}
	if !info.Mode().IsRegular() {
		return nil, errs.New(errs.CodeNotFile, "path is not a regular file")
	}

	// Byte count comes from metadata for a regular file, so no read is needed
	// when bytes are the only requested count.
	out := &Output{Path: vpath, FileSize: info.Size(), Bytes: info.Size()}
	if countBytes && !countLines && !countWords && !countRunes {
		out.ScanComplete = true
		return out, nil
	}

	f, err := op.root.Open(vpath)
	if err != nil {
		return nil, mapFSError(err)
	}
	defer f.Close()

	var lines, words, runes int64
	inWord := false
	var carry []byte // incomplete UTF-8 sequence at a chunk boundary
	buf := make([]byte, readChunk)
	remaining := int64(maxScan)

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if remaining <= 0 {
			break
		}
		want := int64(len(buf))
		if want > remaining {
			want = remaining
		}
		n, rerr := f.Read(buf[:want])
		if n > 0 {
			chunk := buf[:n]
			out.ScannedBytes += int64(n)
			remaining -= int64(n)
			if countLines {
				lines += int64(bytes.Count(chunk, []byte{'\n'}))
			}
			if countWords {
				for _, r := range string(chunk) {
					if unicode.IsSpace(r) {
						inWord = false
					} else if !inWord {
						words++
						inWord = true
					}
				}
			}
			if countRunes {
				data := chunk
				if len(carry) > 0 {
					joined := make([]byte, 0, len(carry)+len(chunk))
					joined = append(joined, carry...)
					joined = append(joined, chunk...)
					data = joined
					carry = nil
				}
				i := 0
				for i < len(data) {
					// Hold back a rune that a chunk boundary cut, but only when
					// more data can still arrive.
					if !utf8.FullRune(data[i:]) && n == int(want) && remaining > 0 {
						carry = append([]byte{}, data[i:]...)
						break
					}
					_, size := utf8.DecodeRune(data[i:])
					i += size
					runes++
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return nil, mapFSError(rerr)
		}
	}
	// A rune left in the carry buffer at end of input counts as one rune.
	if countRunes && len(carry) > 0 {
		runes++
	}

	out.ScanComplete = out.ScannedBytes >= info.Size()
	if !out.ScanComplete {
		out.TruncationReason = "scan_limit"
	}
	if countLines {
		out.Lines = &lines
	}
	if countWords {
		out.Words = &words
	}
	if countRunes {
		out.Runes = &runes
	}
	if !countBytes {
		out.Bytes = 0
	}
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
