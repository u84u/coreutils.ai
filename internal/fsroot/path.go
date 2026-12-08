package fsroot

import (
	"os"
	"path/filepath"
	"strings"

	errs "github.com/u84u/coreutils.ai/internal/errors"
)

// Error codes returned by path validation are centralized in the errors
// package; these aliases keep call sites readable.
const (
	CodeInvalidInput         = errs.CodeInvalidInput
	CodePathOutsideWorkspace = errs.CodePathOutsideWorkspace
)

// ValidatePath checks a workspace-relative POSIX path supplied by a tool
// argument. It returns the normalized POSIX path (forward slashes) or a coded
// error. It never accepts absolute, volume-qualified, traversal, NUL, or
// malformed paths.
func ValidatePath(path string) (string, error) {
	if path == "" {
		return "", errs.New(CodeInvalidInput, "path is empty")
	}
	if strings.IndexByte(path, '\x00') >= 0 {
		return "", errs.New(CodeInvalidInput, "path contains NUL byte")
	}
	// Absolute paths: a leading separator on any platform, or a drive/UNC path
	// on Windows, is never allowed as a tool argument.
	if filepath.IsAbs(path) || (len(path) > 0 && os.IsPathSeparator(path[0])) {
		return "", errs.New(CodePathOutsideWorkspace, "absolute paths are not allowed")
	}
	// Volume-qualified paths (e.g. "C:..." on Windows) cannot bypass validation.
	if filepath.VolumeName(path) != "" {
		return "", errs.New(CodePathOutsideWorkspace, "volume-qualified paths are not allowed")
	}

	normalized := toPOSIX(path)
	parts := strings.Split(normalized, "/")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		switch part {
		case "", ".":
			// Empty segments (from "//") are malformed; "." is collapsed.
			if part == "" {
				return "", errs.New(CodeInvalidInput, "path contains empty segment")
			}
		case "..":
			return "", errs.New(CodePathOutsideWorkspace, "path traversal via '..' is not allowed")
		default:
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return ".", nil
	}
	return strings.Join(out, "/"), nil
}

// toPOSIX converts path separators to forward slashes. On Windows both "/" and
// "\" are separators; on other platforms only "/" is a separator and "\" is a
// regular filename character.
func toPOSIX(path string) string {
	if os.IsPathSeparator('\\') {
		return strings.ReplaceAll(path, "\\", "/")
	}
	return path
}
