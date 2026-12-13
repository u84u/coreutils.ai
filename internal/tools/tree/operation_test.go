package tree

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

func newWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt")
	write("b.go")
	write("sub/c.txt")
	write("sub/deep/d.txt")
	write(".hidden/e.txt")
	if err := os.MkdirAll(filepath.Join(dir, "empty"), 0o755); err != nil {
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
		t.Fatalf("Run(%+v): %v", in, err)
	}
	return out
}

func wantErr(t *testing.T, root *fsroot.Root, in Input, code errs.Code) {
	t.Helper()
	_, err := NewOperation(root).Run(context.Background(), in)
	if err == nil {
		t.Fatalf("Run(%+v): expected error", in)
	}
	if !errs.IsCode(err, code) {
		t.Fatalf("Run(%+v): got %v, want %v", in, err, code)
	}
}

func byPath(out *Output) map[string]Entry {
	m := make(map[string]Entry, len(out.Entries))
	for _, e := range out.Entries {
		m[e.Path] = e
	}
	return m
}

func TestFullHierarchy(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{})
	if out.Truncated {
		t.Fatalf("unexpected truncation: %+v", out)
	}
	m := byPath(out)
	for _, p := range []string{"a.txt", "b.go", "sub", "sub/c.txt", "sub/deep", "sub/deep/d.txt", "empty"} {
		if _, ok := m[p]; !ok {
			t.Fatalf("missing %s in %v", p, out.Entries)
		}
	}
	if m["sub"].Depth != 1 || m["sub/c.txt"].Depth != 2 || m["sub/deep/d.txt"].Depth != 3 {
		t.Fatalf("depths wrong: %+v", m)
	}
	if m["sub"].Type != TypeDirectory || m["a.txt"].Type != TypeFile {
		t.Fatalf("types wrong: %+v", m)
	}
	if _, ok := m[".hidden"]; ok {
		t.Fatal("hidden entry returned without all=true")
	}
	if out.DirectoryCount != 3 || out.FileCount != 4 {
		t.Fatalf("counts: dirs=%d files=%d", out.DirectoryCount, out.FileCount)
	}
}

func TestDeterministicOrder(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	a := run(t, root, Input{})
	b := run(t, root, Input{})
	if len(a.Entries) != len(b.Entries) {
		t.Fatal("different entry counts")
	}
	for i := range a.Entries {
		if a.Entries[i] != b.Entries[i] {
			t.Fatalf("order differs at %d", i)
		}
	}
	if a.Entries[0].Path != ".hidden" && a.Entries[0].Name != "a.txt" {
		t.Fatalf("first entry %q", a.Entries[0].Path)
	}
}

func TestHiddenIncludedWithAll(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{All: true})
	if _, ok := byPath(out)[".hidden/e.txt"]; !ok {
		t.Fatalf("hidden entry missing: %v", out.Entries)
	}
}

func TestEmptyDirectory(t *testing.T) {
	ws := t.TempDir()
	root := openRoot(t, ws)
	out := run(t, root, Input{})
	if len(out.Entries) != 0 || out.Truncated {
		t.Fatalf("got %+v", out)
	}
	if out.TotalReturned != 0 || out.DirectoryCount != 0 || out.FileCount != 0 {
		t.Fatalf("got %+v", out)
	}
}

func TestDirectoriesOnly(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{DirectoriesOnly: true})
	for _, e := range out.Entries {
		if e.Type != TypeDirectory {
			t.Fatalf("non-directory entry %+v", e)
		}
	}
	m := byPath(out)
	if _, ok := m["sub/deep/d.txt"]; ok {
		t.Fatal("file returned with directories_only")
	}
	if out.FileCount != 0 {
		t.Fatalf("file count %d", out.FileCount)
	}
}

func TestStartSubdirectory(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Path: "sub"})
	m := byPath(out)
	if out.Path != "sub" {
		t.Fatalf("path %q", out.Path)
	}
	if _, ok := m["sub/c.txt"]; !ok {
		t.Fatalf("missing sub/c.txt: %v", out.Entries)
	}
	if m["sub/deep"].Depth != 1 || m["sub/deep/d.txt"].Depth != 2 {
		t.Fatalf("depths relative to start wrong: %+v", m)
	}
	if _, ok := m["a.txt"]; ok {
		t.Fatal("entry outside the start path returned")
	}
}

func TestMaxDepthTruncation(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{MaxDepth: 1})
	m := byPath(out)
	if _, ok := m["sub"]; !ok {
		t.Fatalf("missing sub: %v", out.Entries)
	}
	if _, ok := m["sub/c.txt"]; ok {
		t.Fatal("descended past max_depth")
	}
	if !out.Truncated || out.TruncationReason != "max_depth" {
		t.Fatalf("got %+v", out)
	}
}

// A depth limit with no children below it is not a truncation.
func TestMaxDepthNoChildrenNotTruncated(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{MaxDepth: 1})
	if out.Truncated {
		t.Fatalf("got %+v", out)
	}
}

func TestMaxEntriesExactNotTruncated(t *testing.T) {
	ws := t.TempDir()
	for _, n := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(ws, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{MaxEntries: 2})
	if out.Truncated || len(out.Entries) != 2 {
		t.Fatalf("got %+v", out)
	}
}

func TestMaxEntriesTruncation(t *testing.T) {
	ws := t.TempDir()
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(ws, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{MaxEntries: 2})
	if len(out.Entries) != 2 || !out.Truncated || out.TruncationReason != "max_entries" {
		t.Fatalf("got %+v", out)
	}
}

func TestOutputBytesTruncation(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	full := run(t, root, Input{})
	small := run(t, root, Input{MaxOutputBytes: 200})
	if !small.Truncated || small.TruncationReason != "output_bytes" {
		t.Fatalf("got %+v", small)
	}
	if len(small.Entries) >= len(full.Entries) {
		t.Fatalf("no entries dropped: %d vs %d", len(small.Entries), len(full.Entries))
	}
	if small.TotalReturned != len(small.Entries) {
		t.Fatalf("total returned %d", small.TotalReturned)
	}
}

func TestIncludeExclude(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Include: []string{"*.txt"}})
	for _, e := range out.Entries {
		if e.Type != TypeDirectory && filepath.Ext(e.Name) != ".txt" {
			t.Fatalf("unexpected entry %+v", e)
		}
	}
	out = run(t, root, Input{Exclude: []string{"sub"}})
	if _, ok := byPath(out)["sub/c.txt"]; ok {
		t.Fatal("excluded directory was traversed")
	}
}

func TestInvalidGlob(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	wantErr(t, root, Input{Include: []string{"["}}, errs.CodeInvalidInput)
}

func TestMissingPath(t *testing.T) {
	root := openRoot(t, t.TempDir())
	wantErr(t, root, Input{Path: "nope"}, errs.CodeNotFound)
}

func TestFileStartRejected(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	wantErr(t, root, Input{Path: "a.txt"}, errs.CodeInvalidInput)
}

func TestEscapeRejected(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	wantErr(t, root, Input{Path: "../x"}, errs.CodePathOutsideWorkspace)
}

func TestLimitsValidated(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	wantErr(t, root, Input{MaxDepth: HardMaxDepth + 1}, errs.CodeInvalidInput)
	wantErr(t, root, Input{MaxEntries: HardMaxEntries + 1}, errs.CodeInvalidInput)
	wantErr(t, root, Input{MaxOutputBytes: HardMaxOutputBytes + 1}, errs.CodeInvalidInput)
}

func TestSymlinkListedNotFollowed(t *testing.T) {
	ws := newWorkspace(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(ws, "link")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{All: true})
	m := byPath(out)
	if m["link"].Type != TypeSymlink {
		t.Fatalf("link type %q", m["link"].Type)
	}
	for _, e := range out.Entries {
		if len(e.Path) > 5 && e.Path[:5] == "link/" {
			t.Fatalf("followed symlink: %s", e.Path)
		}
	}
}

func TestCancelledContext(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewOperation(root).Run(ctx, Input{}); err == nil {
		t.Fatal("expected cancellation error")
	}
}
