package grep

import (
	"bytes"
	"context"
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

	// Resolve search path.
	searchPath := in.Path
	if searchPath == "" {
		searchPath = "."
	}

	// Collect candidate file entries.
	var entries []traversal.Entry
	if searchPath != "." {
		info, statErr := op.root.Stat(searchPath)
		if statErr != nil {
			return nil, errs.Wrap(errs.CodeIO, "stat failed", statErr)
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
		} else {
			entries = []traversal.Entry{{Path: searchPath, Name: filepath.Base(searchPath), Type: "file"}}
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

	out := &Output{Path: searchPath}
	outBytes := 0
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
					return out, nil
				}

				// Estimate output bytes for this match.
				matchBytes := len(entry.Path) + len(string(line)) + 32 // overhead
				if maxOut > 0 && outBytes+matchBytes > maxOut {
					out.Truncated = true
					out.TruncationReason = "max_output_bytes"
					f.Close()
					return out, nil
				}

				out.Matches = append(out.Matches, Match{
					Path: entry.Path,
					Line: lineNum,
					Text: string(line),
				})
				outBytes += matchBytes
				remainingMatches--
				out.TotalMatches++
			}
		}
		f.Close()
	}

	out.TotalMatches = len(out.Matches)
	return out, nil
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
