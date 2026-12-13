package grep

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
	"github.com/u84u/coreutils.ai/internal/traversal"
)

// DefaultMaxScanBytes is the default maximum bytes per line for scanning.
const DefaultMaxScanBytes = 65536

// Operation performs grep searches within a workspace root.
type Operation struct {
	root *fsroot.Root
}

// NewOperation creates a grep operation bound to the given root.
func NewOperation(root *fsroot.Root) *Operation {
	return &Operation{root: root}
}

// Run executes the grep search. It streams files line by line, never loading
// a whole file into memory. Binary files (NUL byte detected) are skipped.
// Context cancellation is honored between files and lines.
func (op *Operation) Run(ctx context.Context, in Input) (*Output, error) {
	// Validate pattern.
	if in.Pattern == "" {
		return nil, errs.New(errs.CodeInvalidInput, "pattern is required")
	}

	// Compile matcher.
	var re *regexp.Regexp
	var err error
	if !in.FixedString {
		pattern := in.Pattern
		if in.CaseInsensitive {
			pattern = "(?i)" + pattern
		}
		re, err = regexp.Compile(pattern)
		if err != nil {
			return nil, errs.Wrap(errs.CodeInvalidInput, "invalid regex pattern", err)
		}
	}

	// Resolve search path. Tool paths are workspace-relative and must pass
	// the same validation as every other tool.
	searchPath := in.Path
	if searchPath == "" {
		searchPath = "."
	}
	vpath, err := fsroot.ValidatePath(searchPath)
	if err != nil {
		return nil, err
	}
	searchPath = vpath

	// Collect candidate file entries.
	var entries []traversal.Entry
	if searchPath != "." {
		info, statErr := op.root.Stat(searchPath)
		if statErr != nil {
			return nil, mapFSError(statErr)
		}
		if info.IsDir() {
			walkOpts := traversal.WalkOptions{
				StartPath:      searchPath,
				Recursive:      in.Recursive,
				All:            in.All,
				Include:        in.Include,
				Exclude:        in.Exclude,
				TypeFilter:     traversal.TypeFilterFile,
				FollowSymlinks: false,
				MaxEntries:     0,
			}
			walkResult, walkErr := traversal.Walk(ctx, op.root, walkOpts)
			if walkErr != nil {
				return nil, walkErr
			}
			entries = walkResult.Entries
		} else if info.Mode().IsRegular() {
			entries = []traversal.Entry{{Path: searchPath, Name: filepath.Base(searchPath), Type: "file"}}
		} else {
			// Never open FIFOs, devices, or sockets: a read could block.
			return nil, errs.New(errs.CodeNotFile, "path is not a regular file or directory")
		}
	} else {
		walkOpts := traversal.WalkOptions{
			StartPath:      searchPath,
			Recursive:      in.Recursive,
			All:            in.All,
			Include:        in.Include,
			Exclude:        in.Exclude,
			TypeFilter:     traversal.TypeFilterFile,
			FollowSymlinks: false,
			MaxEntries:     0,
		}
		walkResult, walkErr := traversal.Walk(ctx, op.root, walkOpts)
		if walkErr != nil {
			return nil, walkErr
		}
		entries = walkResult.Entries
	}

	maxMatches := in.MaxMatches
	if maxMatches <= 0 {
		maxMatches = HardMaxMatches
	}
	if maxMatches > HardMaxMatches {
		maxMatches = HardMaxMatches
	}

	maxOut := in.MaxOutputBytes
	if maxOut <= 0 {
		maxOut = HardMaxOutput
	}
	if maxOut > HardMaxOutput {
		maxOut = HardMaxOutput
	}

	out := &Output{Path: searchPath, Matches: []Match{}}
	matchesJSONLen := 0
	remainingMatches := maxMatches

	for _, entry := range entries {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		// Skip symlinks (only regular files).
		if entry.Type != "file" {
			continue
		}

		out.FilesSearched++

		// Open and check for binary content.
		f, err := op.root.Open(entry.Path)
		if err != nil {
			return nil, errs.Wrap(errs.CodeIO, "open failed", err)
		}

		isBinary, err := isBinaryFile(f)
		if err != nil {
			f.Close()
			return nil, errs.Wrap(errs.CodeIO, "read failed", err)
		}
		if isBinary {
			f.Close()
			continue // skip binary files
		}

		// Reset to beginning and search line by line.
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			f.Close()
			return nil, errs.Wrap(errs.CodeIO, "seek failed", err)
		}

		lr := traversal.NewLineReader(f, DefaultMaxScanBytes)
		lineNum := 0
		for {
			select {
			case <-ctx.Done():
				f.Close()
				return nil, ctx.Err()
			default:
			}

			line, err := lr.NextLine(ctx)
			if err == io.EOF {
				break
			}
			if err != nil {
				f.Close()
				if errs.IsCode(err, errs.CodeScanLimit) {
					// Oversize line: skip this file.
					break
				}
				return nil, errs.Wrap(errs.CodeIO, "read failed", err)
			}
			lineNum++

			if matches(line, re, in.Pattern, in.FixedString, in.CaseInsensitive) {
				if remainingMatches <= 0 {
					out.Truncated = true
					out.TruncationReason = "max_matches"
					f.Close()
					if err := finalize(out, maxOut); err != nil {
						return nil, err
					}
					return out, nil
				}

				m := Match{Path: entry.Path, Line: lineNum, Text: string(line)}
				encoded, merr := json.Marshal(m)
				if merr != nil {
					f.Close()
					return nil, errs.Wrap(errs.CodeIO, "encode match failed", merr)
				}
				sep := 0
				if len(out.Matches) > 0 {
					sep = 1
				}
				proposedLen := matchesJSONLen + sep + len(encoded)
				if projectedOutputSize(out.Path, proposedLen, len(out.Matches)+1, out.FilesSearched, false, "") > maxOut {
					out.Truncated = true
					out.TruncationReason = "max_output_bytes"
					f.Close()
					if err := finalize(out, maxOut); err != nil {
						return nil, err
					}
					return out, nil
				}

				out.Matches = append(out.Matches, m)
				matchesJSONLen = proposedLen
				remainingMatches--
				out.TotalMatches++
			}
		}
		f.Close()
	}

	out.TotalMatches = len(out.Matches)
	if err := finalize(out, maxOut); err != nil {
		return nil, err
	}
	return out, nil
}

// projectedOutputSize returns the exact JSON size of a grep Output with the
// given match payload, metadata counts, and truncation state. It is used for
// cheap per-match budget checks; finalize validates the real encoding.
func projectedOutputSize(path string, matchesJSONLen, total, files int, truncated bool, reason string) int {
	encodedPath, err := json.Marshal(path)
	if err != nil {
		return 0
	}
	tail, err := json.Marshal(struct {
		TotalMatches     int    `json:"total_matches"`
		FilesSearched    int    `json:"files_searched"`
		Truncated        bool   `json:"truncated"`
		TruncationReason string `json:"truncation_reason,omitempty"`
	}{total, files, truncated, reason})
	if err != nil {
		return 0
	}
	head := len(`{"path":`) + len(encodedPath) + len(`,"matches":[`)
	// Matches are followed by "]" and ",", then the tail without its "{".
	return head + matchesJSONLen + len(tail) + 1
}

// finalize trims matches until the serialized output fits maxOut. It never
// returns an output whose encoded form exceeds the budget. If the mandatory
// metadata cannot fit, the call fails with INVALID_INPUT.
func finalize(out *Output, maxOut int) error {
	for {
		b, err := json.Marshal(out)
		if err != nil {
			return errs.Wrap(errs.CodeIO, "encode output failed", err)
		}
		if len(b) <= maxOut {
			return nil
		}
		if len(out.Matches) == 0 {
			return errs.New(errs.CodeInvalidInput, "max_output_bytes too small for response metadata")
		}
		out.Matches = out.Matches[:len(out.Matches)-1]
		out.TotalMatches = len(out.Matches)
		out.Truncated = true
		if out.TruncationReason == "" {
			out.TruncationReason = "max_output_bytes"
		}
	}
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

// isBinaryFile reads the first 8192 bytes and returns true if a NUL byte is
// found. The file position is left at the start after the check.
func isBinaryFile(f *os.File) (bool, error) {
	buf := make([]byte, 8192)
	n, err := f.Read(buf)
	if err != nil && err != io.EOF {
		return false, err
	}
	if bytes.IndexByte(buf[:n], '\x00') >= 0 {
		return true, nil
	}
	_, err = f.Seek(0, io.SeekStart)
	return false, err
}

// matches reports whether line matches the pattern.
func matches(line []byte, re *regexp.Regexp, pattern string, fixedString, caseInsensitive bool) bool {
	if fixedString {
		if caseInsensitive {
			return strings.Contains(strings.ToLower(string(line)), strings.ToLower(pattern))
		}
		return bytes.Contains(line, []byte(pattern))
	}
	if re != nil {
		return re.Match(line)
	}
	return false
}
