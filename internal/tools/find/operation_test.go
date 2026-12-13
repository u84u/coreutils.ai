package find

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

func newWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "aaa")
	write("b.go", "package b\n")
	write("sub/c.txt", "cc")
	write("sub/deep/d.go", "package d\n")
	write(".hidden/h.txt", "h")
	write("with space/ünïcode.txt", "u")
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

func paths(out *Output) []string {
	ps := make([]string, len(out.Entries))
	for i, e := range out.Entries {
		ps[i] = e.Path
	}
	return ps
}

func has(ps []string, want string) bool {
	for _, p := range ps {
		if p == want {
			return true
		}
	}
	return false
}

func TestFindAllRecursive(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{})
	ps := paths(out)
	for _, want := range []string{"a.txt", "b.go", "sub", "sub/c.txt", "sub/deep", "sub/deep/d.go", "with space", "with space/ünïcode.txt"} {
		if !has(ps, want) {
			t.Fatalf("missing %q in %v", want, ps)
		}
	}
	if has(ps, ".hidden") || has(ps, ".hidden/h.txt") {
		t.Fatalf("hidden entries leaked: %v", ps)
	}
	if out.TotalReturned != len(ps) || out.Truncated {
		t.Fatalf("unexpected totals: %+v", out)
	}
}

func TestFindHiddenIncluded(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{All: true})
	if !has(paths(out), ".hidden/h.txt") {
		t.Fatalf("hidden entries missing with all=true: %v", paths(out))
	}
}

func TestFindExtension(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Extension: ".go"})
	ps := paths(out)
	if len(ps) != 2 || !has(ps, "b.go") || !has(ps, "sub/deep/d.go") {
		t.Fatalf("extension filter wrong: %v", ps)
	}
	for _, e := range out.Entries {
		if e.Type != TypeFile || e.Size == nil || e.Modified == nil {
			t.Fatalf("file metadata missing: %+v", e)
		}
	}
}

func TestFindNameGlob(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Name: "*.txt"})
	ps := paths(out)
	if !has(ps, "a.txt") || !has(ps, "sub/c.txt") {
		t.Fatalf("name glob missed files: %v", ps)
	}
	if has(ps, "b.go") {
		t.Fatalf("name glob matched wrong file: %v", ps)
	}
}

func TestFindPathPattern(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{PathPattern: "sub/*"})
	ps := paths(out)
	if !has(ps, "sub/c.txt") || !has(ps, "sub/deep") {
		t.Fatalf("path pattern missed entries: %v", ps)
	}
	if has(ps, "a.txt") {
		t.Fatalf("path pattern matched unrelated entry: %v", ps)
	}
}

func TestFindTypeFilter(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Type: TypeDirectory})
	for _, e := range out.Entries {
		if e.Type != TypeDirectory {
			t.Fatalf("expected directories only: %+v", out.Entries)
		}
	}
	if !has(paths(out), "sub") || has(paths(out), "a.txt") {
		t.Fatalf("directory filter wrong: %v", paths(out))
	}
}

func TestFindInvalidType(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	_, err := NewOperation(root).Run(context.Background(), Input{Type: "banana"})
	if err == nil || !errors.IsCode(err, errors.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT, got %v", err)
	}
}

func TestFindNoMatchesIsSuccess(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Name: "*.nomatch"})
	if len(out.Entries) != 0 || out.TotalReturned != 0 || out.Truncated {
		t.Fatalf("expected clean empty result: %+v", out)
	}
	if out.Entries == nil {
		t.Fatal("entries must be an empty array, not null")
	}
}

func TestFindStartFile(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt"})
	if len(out.Entries) != 1 || out.Entries[0].Path != "a.txt" {
		t.Fatalf("single-file find wrong: %+v", out.Entries)
	}
}

func TestFindStartFileFilteredOut(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", Type: TypeDirectory})
	if len(out.Entries) != 0 {
		t.Fatalf("type filter should exclude the start file: %+v", out.Entries)
	}
}

func TestFindMaxDepthEmptyDirectoryNotTruncated(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "sub", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{MaxDepth: 1})
	if out.Truncated {
		t.Fatalf("empty directory at max_depth must not truncate: %q", out.TruncationReason)
	}
}

func TestFindMaxDepthNonEmptyDirectoryTruncated(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{MaxDepth: 1})
	if !out.Truncated || out.TruncationReason != "max_depth" {
		t.Fatalf("expected max_depth truncation, got truncated=%v reason=%q", out.Truncated, out.TruncationReason)
	}
}

func TestFindMaxEntriesExactFit(t *testing.T) {
	ws := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(ws, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{MaxEntries: 3})
	if out.Truncated {
		t.Fatalf("exact fit must not truncate: %q", out.TruncationReason)
	}
	if out.TotalReturned != 3 {
		t.Fatalf("returned %d, want 3", out.TotalReturned)
	}
}

func TestFindMaxEntriesTruncation(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{MaxEntries: 2})
	if !out.Truncated || out.TruncationReason != "max_entries" {
		t.Fatalf("expected max_entries truncation, got truncated=%v reason=%q", out.Truncated, out.TruncationReason)
	}
	if out.TotalReturned > 2 {
		t.Fatalf("returned %d with max_entries=2", out.TotalReturned)
	}
}

func TestFindMaxEntriesNoFalseTruncation(t *testing.T) {
	ws := t.TempDir()
	for _, name := range []string{"a.txt", "b.go", "c.go"} {
		if err := os.WriteFile(filepath.Join(ws, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := openRoot(t, ws)
	// One match fits the budget; the remaining candidates do not match.
	out := run(t, root, Input{Name: "*.txt", MaxEntries: 1})
	if out.Truncated {
		t.Fatalf("no matching candidate remains, but result is truncated: %q", out.TruncationReason)
	}
}

func TestFindOutputByteTruncation(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{MaxEntries: 1000, MaxOutputBytes: 300})
	if !out.Truncated || out.TruncationReason != "output_bytes" {
		t.Fatalf("expected output_bytes truncation, got truncated=%v reason=%q", out.Truncated, out.TruncationReason)
	}
}

func TestFindMaxOutputMetadataTooSmall(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	_, err := NewOperation(root).Run(context.Background(), Input{MaxOutputBytes: 1})
	if err == nil || !errors.IsCode(err, errors.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for tiny budget, got %v", err)
	}
}

func TestFindPathTraversalRejected(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	_, err := NewOperation(root).Run(context.Background(), Input{Path: "../.."})
	if err == nil || !errors.IsCode(err, errors.CodePathOutsideWorkspace) {
		t.Fatalf("expected PATH_OUTSIDE_WORKSPACE, got %v", err)
	}
}

func TestFindMissingPath(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	_, err := NewOperation(root).Run(context.Background(), Input{Path: "nope"})
	if err == nil || !errors.IsCode(err, errors.CodeNotFound) {
		t.Fatalf("expected NOT_FOUND, got %v", err)
	}
}

func TestFindDoesNotFollowSymlinks(t *testing.T) {
	ws := newWorkspace(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("s"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(ws, "escape")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{})
	ps := paths(out)
	if !has(ps, "escape") {
		t.Fatalf("symlink itself should be listed: %v", ps)
	}
	for _, p := range ps {
		if strings.Contains(p, "secret.txt") {
			t.Fatalf("symlink target was followed: %v", ps)
		}
		if strings.HasPrefix(p, "../") || strings.Contains(p, ":/") {
			t.Fatalf("path escapes workspace: %s", p)
		}
	}
	var typ string
	for _, e := range out.Entries {
		if e.Path == "escape" {
			typ = e.Type
		}
	}
	if typ != TypeSymlink {
		t.Fatalf("escape type=%q, want symlink", typ)
	}
}

func TestFindDeterministicOrder(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	first := paths(run(t, root, Input{}))
	second := paths(run(t, root, Input{}))
	if strings.Join(first, "\n") != strings.Join(second, "\n") {
		t.Fatalf("nondeterministic order:\n%v\n%v", first, second)
	}
	if !strings.HasPrefix(strings.Join(first, "\n"), "a.txt\nb.go\nsub") {
		t.Fatalf("unexpected order: %v", first)
	}
}

func TestFindCancellation(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := NewOperation(root).Run(ctx, Input{})
	if err == nil {
		t.Fatal("expected cancellation error")
	}
}
