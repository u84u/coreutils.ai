package stat

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

// Entry type values match ls, so agents see one vocabulary across tools.
const (
	TypeFile      = "file"
	TypeDirectory = "directory"
	TypeSymlink   = "symlink"
	TypeOther     = "other"
)

// Input is the stat tool input. Path is required: stat reports one entry.
type Input struct {
	RootID        string `json:"root_id,omitempty"`
	Path          string `json:"path"`
	FollowSymlink bool   `json:"follow_symlink,omitempty"`
}

// Output is the structured stat result. Size is reported only for regular
// files, because it is not meaningful for the other entry types.
type Output struct {
	Path     string `json:"path"`
	Type     string `json:"type"`
	Size     *int64 `json:"size,omitempty"`
	Modified string `json:"modified"`
	Mode     string `json:"mode"`

	// FollowedSymlink is set when follow_symlink resolved a symlink and the
	// reported metadata belongs to the target.
	FollowedSymlink bool `json:"followed_symlink,omitempty"`

	// Symlink detail is root-relative when the target stays inside the
	// workspace. An absolute or escaping target is never printed; the call
	// reports only that it points outside.
	SymlinkTarget                 *string `json:"symlink_target,omitempty"`
	SymlinkTargetOutsideWorkspace bool    `json:"symlink_target_outside_workspace,omitempty"`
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

	// Lstat first so a symlink is identified without being followed.
	info, err := op.root.Lstat(vpath)
	if err != nil {
		return nil, mapFSError(err)
	}

	out := &Output{Path: vpath}
	isLink := info.Mode()&os.ModeSymlink != 0
	if isLink {
		target, rerr := op.root.Readlink(vpath)
		if rerr != nil {
			return nil, mapFSError(rerr)
		}
		rel, inside := classifyTarget(vpath, target)
		if inside {
			out.SymlinkTarget = &rel
		} else {
			out.SymlinkTargetOutsideWorkspace = true
		}
	}

	if isLink && in.FollowSymlink {
		if out.SymlinkTargetOutsideWorkspace {
			return nil, errs.New(errs.CodeSymlinkNotAllowed, "symlink target is outside the workspace")
		}
		followed, ferr := op.root.Stat(vpath)
		if ferr != nil {
			return nil, mapFSError(ferr)
		}
		info = followed
		out.FollowedSymlink = true
	}

	out.Type = entryType(info.Mode())
	out.Modified = info.ModTime().UTC().Format(time.RFC3339)
	out.Mode = fmt.Sprintf("%04o", info.Mode().Perm())
	if out.Type == TypeFile {
		size := info.Size()
		out.Size = &size
	}
	return out, nil
}

// classifyTarget maps a symlink target to a root-relative path. It reports
// inside=false for absolute targets and for targets that resolve above the
// workspace root. The check is for reporting only: os.Root still enforces
// confinement on every access.
func classifyTarget(linkPath, target string) (string, bool) {
	norm := filepath.ToSlash(target)
	if norm == "" || filepath.IsAbs(target) || filepath.VolumeName(target) != "" || strings.HasPrefix(norm, "/") {
		return "", false
	}
	cleaned := path.Clean(path.Join(path.Dir(linkPath), norm))
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", false
	}
	return cleaned, true
}

func entryType(m os.FileMode) string {
	switch {
	case m&os.ModeSymlink != 0:
		return TypeSymlink
	case m.IsDir():
		return TypeDirectory
	case m.IsRegular():
		return TypeFile
	default:
		return TypeOther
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
	case errors.Is(err, syscall.ELOOP):
		return errs.Wrap(errs.CodeSymlinkLoop, "symlink loop detected", err)
	default:
		return errs.Wrap(errs.CodeIO, "filesystem operation failed", err)
	}
}
