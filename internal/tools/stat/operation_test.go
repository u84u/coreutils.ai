package stat

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

func newWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func openRoot(t *testing.T, ws string) *fsroot.Root {
	t.Helper()
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

func run(t *testing.T, root *fsroot.Root, in Input) *Output {
	t.Helper()
	out, err := NewOperation(root).Run(context.Background(), in)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out
}

func TestStatRegularFile(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)

	out := run(t, root, Input{Path: "a.txt"})
	if out.Path != "a.txt" {
		t.Fatalf("path=%q", out.Path)
	}
	if out.Type != TypeFile {
		t.Fatalf("type=%q", out.Type)
	}
	if out.Size == nil || *out.Size != 5 {
		t.Fatalf("size=%v, want 5", out.Size)
	}
	if out.Mode == "" {
		t.Fatal("mode is empty")
	}
	mod, err := time.Parse(time.RFC3339, out.Modified)
	if err != nil {
		t.Fatalf("modified not RFC3339: %q (%v)", out.Modified, err)
	}
	if mod.Location() != time.UTC {
		t.Fatalf("modified not UTC: %q", out.Modified)
	}
}

func TestStatPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits are not reported on Windows")
	}
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "secret.txt"), []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "secret.txt"})
	if out.Mode != "0600" {
		t.Fatalf("mode=%q, want 0600", out.Mode)
	}
}

func TestStatDirectory(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)

	out := run(t, root, Input{Path: "sub"})
	if out.Type != TypeDirectory {
		t.Fatalf("type=%q", out.Type)
	}
	if out.Size != nil {
		t.Fatalf("directory must not report a byte size: %d", *out.Size)
	}
}

func TestStatMissingPath(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)

	_, err := NewOperation(root).Run(context.Background(), Input{Path: "nope.txt"})
	if err == nil || !errs.IsCode(err, errs.CodeNotFound) {
		t.Fatalf("expected NOT_FOUND, got %v", err)
	}
}

func TestStatEmptyPath(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)

	_, err := NewOperation(root).Run(context.Background(), Input{})
	if err == nil || !errs.IsCode(err, errs.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT, got %v", err)
	}
}

func TestStatTraversalRejected(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)

	_, err := NewOperation(root).Run(context.Background(), Input{Path: "../a.txt"})
	if err == nil || !errs.IsCode(err, errs.CodePathOutsideWorkspace) {
		t.Fatalf("expected PATH_OUTSIDE_WORKSPACE, got %v", err)
	}
	_, err = NewOperation(root).Run(context.Background(), Input{Path: ws + "/a.txt"})
	if err == nil || !errs.IsCode(err, errs.CodePathOutsideWorkspace) {
		t.Fatalf("expected PATH_OUTSIDE_WORKSPACE for absolute path, got %v", err)
	}
}

func TestStatNoAbsolutePathLeak(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)

	out := run(t, root, Input{Path: "a.txt"})
	if strings.Contains(out.Path, ws) || strings.Contains(out.Path, "\\") || strings.Contains(out.Path, ":") {
		t.Fatalf("path leaks workspace location: %q", out.Path)
	}
}

func TestStatSymlinkNotFollowed(t *testing.T) {
	ws := newWorkspace(t)
	if err := os.Symlink("a.txt", filepath.Join(ws, "link.txt")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	root := openRoot(t, ws)

	out := run(t, root, Input{Path: "link.txt"})
	if out.Type != TypeSymlink {
		t.Fatalf("type=%q, want symlink", out.Type)
	}
	if out.SymlinkTarget == nil || *out.SymlinkTarget != "a.txt" {
		t.Fatalf("symlink_target=%v, want a.txt", out.SymlinkTarget)
	}
	if out.SymlinkTargetOutsideWorkspace {
		t.Fatal("target is inside the workspace")
	}
	if out.Size != nil {
		t.Fatalf("unfollowed symlink must not report the target size: %d", *out.Size)
	}
	if out.FollowedSymlink {
		t.Fatal("followed_symlink must be false")
	}
}

func TestStatSymlinkFollowed(t *testing.T) {
	ws := newWorkspace(t)
	if err := os.Symlink("a.txt", filepath.Join(ws, "link.txt")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	root := openRoot(t, ws)

	out := run(t, root, Input{Path: "link.txt", FollowSymlink: true})
	if out.Type != TypeFile {
		t.Fatalf("type=%q, want file", out.Type)
	}
	if out.Size == nil || *out.Size != 5 {
		t.Fatalf("size=%v, want 5", out.Size)
	}
	if !out.FollowedSymlink {
		t.Fatal("followed_symlink must be true")
	}
	if out.SymlinkTarget == nil || *out.SymlinkTarget != "a.txt" {
		t.Fatalf("symlink_target=%v, want a.txt", out.SymlinkTarget)
	}
}

func TestStatSymlinkNestedRelativeTarget(t *testing.T) {
	ws := newWorkspace(t)
	if err := os.Symlink("../a.txt", filepath.Join(ws, "sub", "up.txt")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	root := openRoot(t, ws)

	out := run(t, root, Input{Path: "sub/up.txt"})
	if out.SymlinkTarget == nil || *out.SymlinkTarget != "a.txt" {
		t.Fatalf("symlink_target=%v, want a.txt", out.SymlinkTarget)
	}
	if out.SymlinkTargetOutsideWorkspace {
		t.Fatal("target is inside the workspace")
	}
}

func TestStatSymlinkOutsideWorkspace(t *testing.T) {
	ws := newWorkspace(t)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(ws, "escape.txt")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	root := openRoot(t, ws)

	out := run(t, root, Input{Path: "escape.txt"})
	if !out.SymlinkTargetOutsideWorkspace {
		t.Fatal("expected symlink_target_outside_workspace")
	}
	if out.SymlinkTarget != nil {
		t.Fatalf("outside target must not be printed: %q", *out.SymlinkTarget)
	}

	_, err := NewOperation(root).Run(context.Background(), Input{Path: "escape.txt", FollowSymlink: true})
	if err == nil || !errs.IsCode(err, errs.CodeSymlinkNotAllowed) {
		t.Fatalf("expected SYMLINK_NOT_ALLOWED, got %v", err)
	}
}

func TestStatBrokenSymlinkFollowed(t *testing.T) {
	ws := newWorkspace(t)
	if err := os.Symlink("missing.txt", filepath.Join(ws, "broken.txt")); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	root := openRoot(t, ws)

	// Without following, a broken link is still a valid entry.
	out := run(t, root, Input{Path: "broken.txt"})
	if out.Type != TypeSymlink {
		t.Fatalf("type=%q, want symlink", out.Type)
	}

	_, err := NewOperation(root).Run(context.Background(), Input{Path: "broken.txt", FollowSymlink: true})
	if err == nil || !errs.IsCode(err, errs.CodeNotFound) {
		t.Fatalf("expected NOT_FOUND, got %v", err)
	}
}

func TestStatCancellation(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewOperation(root).Run(ctx, Input{Path: "a.txt"}); err == nil {
		t.Fatal("expected cancellation error")
	}
}
