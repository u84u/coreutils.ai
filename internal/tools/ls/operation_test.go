package ls

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

func newWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("aaa"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.txt"), []byte("bbbbbb"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".hidden"), []byte("h"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "c.txt"), []byte("cc"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "d.txt"), []byte("dddddddddd"), 0o644); err != nil {
		t.Fatal(err)
	}
	// mtx ordering: a.txt older than b.txt
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "a.txt"), old, old); err != nil {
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

func TestLSRoot(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "."})
	if out.Path != "." {
		t.Fatalf("path=%q", out.Path)
	}
	names := entryNames(out)
	if !contains(names, "a.txt") || !contains(names, "b.txt") || !contains(names, "sub") {
		t.Fatalf("unexpected entries: %v", names)
	}
	if contains(names, ".hidden") {
		t.Fatalf("hidden entry should be excluded by default: %v", names)
	}
	if out.TotalReturned != len(out.Entries) {
		t.Fatal("total_returned mismatch")
	}
}

func TestLSHidden(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", All: true})
	if !contains(entryNames(out), ".hidden") {
		t.Fatal("hidden entry should be included with all=true")
	}
}

func TestLSNested(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "sub"})
	if !contains(entryNames(out), "c.txt") || !contains(entryNames(out), "d.txt") {
		t.Fatalf("unexpected entries: %v", entryNames(out))
	}
	if contains(entryNames(out), "a.txt") {
		t.Fatal("parent entry leaked into nested listing")
	}
}

func TestLSRecursive(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Recursive: true, MaxEntries: 1000})
	paths := entryPaths(out)
	if !contains(paths, "sub/c.txt") || !contains(paths, "sub/d.txt") {
		t.Fatalf("recursive missing nested: %v", paths)
	}
	for _, p := range paths {
		if strings.Contains(p, "..") {
			t.Fatalf("traversal in output: %s", p)
		}
	}
}

func TestLSRecursiveNoSymlinkFollow(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	outside := filepath.Join(filepath.Dir(ws), "outside-target.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(ws, "escape.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}
	out := run(t, root, Input{Path: ".", Recursive: true, MaxEntries: 1000})
	var symlinkFound bool
	for _, e := range out.Entries {
		if e.Name == "escape.txt" {
			if e.Type != "symlink" {
				t.Fatalf("escape.txt should be a symlink, got %s", e.Type)
			}
			symlinkFound = true
		}
		if strings.HasPrefix(e.Path, "../") || strings.Contains(e.Path, ":/") {
			t.Fatalf("entry escapes workspace: %s", e.Path)
		}
	}
	if !symlinkFound {
		t.Fatalf("escape.txt symlink entry should be listed: %v", entryNames(out))
	}
	// The outside target must not appear as a followed directory entry.
	for _, e := range out.Entries {
		if e.Name == "outside-target.txt" {
			t.Fatal("symlink target was followed and listed")
		}
	}
}

func TestLSNameSort(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Sort: "name"})
	names := entryNames(out)
	if !sorted(names) {
		t.Fatalf("not name sorted: %v", names)
	}
}

func TestLSReverse(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Sort: "name", Reverse: true})
	names := entryNames(out)
	for i := 0; i+1 < len(names); i++ {
		if names[i] < names[i+1] {
			t.Fatalf("not reverse sorted: %v", names)
		}
	}
}

func TestLSSizeSort(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Sort: "size", Long: true})
	sizes := entrySizes(out)
	for i := 0; i+1 < len(sizes); i++ {
		if sizes[i] > sizes[i+1] {
			t.Fatalf("not size sorted ascending: %v", sizes)
		}
	}
}

func TestLSModifiedSort(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Sort: "modified", Long: true})
	mods := entryModified(out)
	for i := 0; i+1 < len(mods); i++ {
		if mods[i] > mods[i+1] {
			t.Fatalf("not modified sorted ascending: %v", mods)
		}
	}
}

func TestLSFilesOnly(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", FilesOnly: true})
	for _, e := range out.Entries {
		if e.Type != "file" {
			t.Fatalf("expected file only, got %s: %v", e.Type, entryNames(out))
		}
	}
}

func TestLSDirectoriesOnly(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", DirectoriesOnly: true})
	for _, e := range out.Entries {
		if e.Type != "directory" {
			t.Fatalf("expected directory only, got %s: %v", e.Type, entryNames(out))
		}
	}
}

func TestLSMutuallyExclusive(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	_, err := NewOperation(root).Run(context.Background(), Input{Path: ".", DirectoriesOnly: true, FilesOnly: true})
	if err == nil || !errors.IsCode(err, "INVALID_INPUT") {
		t.Fatalf("expected INVALID_INPUT, got %v", err)
	}
}

func TestLSMaxEntriesTruncation(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", MaxEntries: 2})
	if !out.Truncated || out.TruncationReason != "max_entries" {
		t.Fatalf("expected max_entries truncation, got truncated=%v reason=%q", out.Truncated, out.TruncationReason)
	}
	if out.TotalReturned > 2 {
		t.Fatalf("returned %d entries with max_entries=2", out.TotalReturned)
	}
	if out.EntriesInspected > 2 {
		t.Fatalf("inspected %d entries with max_entries=2", out.EntriesInspected)
	}
}

func TestLSOutputByteTruncation(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	// Tiny budget: only metadata + a couple entries fit.
	out := run(t, root, Input{Path: ".", MaxEntries: 1000, MaxOutputBytes: 200})
	if !out.Truncated || out.TruncationReason != "output_bytes" {
		t.Fatalf("expected output_bytes truncation, got truncated=%v reason=%q", out.Truncated, out.TruncationReason)
	}
}

func TestLSPathTraversalRejected(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	_, err := NewOperation(root).Run(context.Background(), Input{Path: "../.."})
	if err == nil || !errors.IsCode(err, "PATH_OUTSIDE_WORKSPACE") {
		t.Fatalf("expected PATH_OUTSIDE_WORKSPACE, got %v", err)
	}
}

func TestLSLongOutput(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Long: true})
	if len(out.Entries) == 0 {
		t.Fatal("no entries")
	}
	found := false
	for _, e := range out.Entries {
		if e.Name == "a.txt" {
			if e.Size == nil || e.Modified == nil {
				t.Fatal("long output missing size/modified")
			}
			found = true
		}
	}
	if !found {
		t.Fatal("a.txt not found")
	}
}

func TestLSMaxOutputMetadataTooSmall(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	_, err := NewOperation(root).Run(context.Background(), Input{Path: ".", MaxOutputBytes: 1})
	if err == nil || !errors.IsCode(err, "INVALID_INPUT") {
		t.Fatalf("expected INVALID_INPUT for tiny budget, got %v", err)
	}
}

func TestLSConcurrent(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	done := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() {
			_, err := NewOperation(root).Run(context.Background(), Input{Path: ".", Recursive: true, MaxEntries: 1000})
			done <- err
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-done; err != nil {
			t.Fatalf("concurrent call failed: %v", err)
		}
	}
}

func TestLSCancellation(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := NewOperation(root).Run(ctx, Input{Path: ".", Recursive: true, MaxEntries: 10000})
	if err == nil {
		t.Fatal("expected cancellation error")
	}
}

func entryNames(out *Output) []string {
	names := make([]string, len(out.Entries))
	for i, e := range out.Entries {
		names[i] = e.Name
	}
	return names
}

func entryPaths(out *Output) []string {
	paths := make([]string, len(out.Entries))
	for i, e := range out.Entries {
		paths[i] = e.Path
	}
	return paths
}

func entrySizes(out *Output) []int64 {
	sizes := make([]int64, len(out.Entries))
	for i, e := range out.Entries {
		if e.Size != nil {
			sizes[i] = *e.Size
		}
	}
	return sizes
}

func entryModified(out *Output) []string {
	mods := make([]string, len(out.Entries))
	for i, e := range out.Entries {
		if e.Modified != nil {
			mods[i] = *e.Modified
		}
	}
	return mods
}

func contains(names []string, want string) bool {
	for _, n := range names {
		if n == want {
			return true
		}
	}
	return false
}

func sorted(names []string) bool {
	for i := 0; i+1 < len(names); i++ {
		if names[i] > names[i+1] {
			return false
		}
	}
	return true
}
