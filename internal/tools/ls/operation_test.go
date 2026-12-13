package ls

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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
	if err == nil || !errors.IsCode(err, errors.CodeInvalidInput) {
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
	// Filtered-out entries do not consume max_entries, so inspection can
	// pass the result budget while it determines whether more results exist.
	if out.EntriesInspected < out.TotalReturned {
		t.Fatalf("inspected %d entries but returned %d", out.EntriesInspected, out.TotalReturned)
	}
}

func TestLSExactMaxEntriesNotTruncated(t *testing.T) {
	ws := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(ws, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", MaxEntries: 3})
	if out.Truncated {
		t.Fatalf("exact fit should not truncate: reason=%q", out.TruncationReason)
	}
	if out.TotalReturned != 3 {
		t.Fatalf("returned %d entries, want 3", out.TotalReturned)
	}
}

func TestLSHiddenEntriesDoNotConsumeBudget(t *testing.T) {
	ws := t.TempDir()
	// Hidden names sort before visible names, so they are read first.
	for i := 0; i < 20; i++ {
		name := fmt.Sprintf(".hidden-%02d", i)
		if err := os.WriteFile(filepath.Join(ws, name), []byte("h"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(ws, name), []byte("v"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", All: false, MaxEntries: 2})
	names := entryNames(out)
	if len(names) != 2 || !contains(names, "a.txt") || !contains(names, "b.txt") {
		t.Fatalf("hidden entries starved visible results: %v", names)
	}
	if out.Truncated {
		t.Fatalf("unexpected truncation for two visible entries: %q", out.TruncationReason)
	}
}

func TestLSSizeSortWithoutLong(t *testing.T) {
	ws := t.TempDir()
	// Sizes: b=1, c=2, a=3. Name order would be a, b, c.
	for name, size := range map[string]int{"a.txt": 3, "b.txt": 1, "c.txt": 2} {
		if err := os.WriteFile(filepath.Join(ws, name), bytes.Repeat([]byte("x"), size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Sort: "size"})
	want := []string{"b.txt", "c.txt", "a.txt"}
	names := entryNames(out)
	for i, w := range want {
		if names[i] != w {
			t.Fatalf("expected %q at %d, got %v", w, i, names)
		}
	}
	for _, e := range out.Entries {
		if e.Size != nil || e.Modified != nil {
			t.Fatalf("long=false must not expose size/modified: %+v", e)
		}
	}
}

func TestLSModifiedSortWithoutLong(t *testing.T) {
	ws := t.TempDir()
	// b oldest, c middle, a newest. Name order would be a, b, c.
	times := map[string]time.Time{
		"a.txt": time.Now().Add(-1 * time.Hour),
		"b.txt": time.Now().Add(-3 * time.Hour),
		"c.txt": time.Now().Add(-2 * time.Hour),
	}
	for name, mod := range times {
		path := filepath.Join(ws, name)
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Sort: "modified"})
	want := []string{"b.txt", "c.txt", "a.txt"}
	names := entryNames(out)
	for i, w := range want {
		if names[i] != w {
			t.Fatalf("expected %q at %d, got %v", w, i, names)
		}
	}
}

func TestLSMaxDepthEmptyDirectoryNotTruncated(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "sub", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Recursive: true, MaxDepth: 1, MaxEntries: 100})
	if out.Truncated {
		t.Fatalf("empty directory at max_depth must not truncate: %q", out.TruncationReason)
	}
}

func TestLSMaxDepthNonEmptyDirectoryTruncated(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "sub", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "sub", "nested", "leaf.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Recursive: true, MaxDepth: 1, MaxEntries: 100})
	if !out.Truncated || out.TruncationReason != "max_depth" {
		t.Fatalf("expected max_depth truncation, got truncated=%v reason=%q", out.Truncated, out.TruncationReason)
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
	if err == nil || !errors.IsCode(err, errors.CodePathOutsideWorkspace) {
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
	if err == nil || !errors.IsCode(err, errors.CodeInvalidInput) {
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

// sameMtimeWorkspace creates files with identical modification times so that
// sort tie-breaking is exercised deterministically.
func sameMtimeWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	same := time.Now().Add(-24 * time.Hour)
	for _, name := range []string{"b.txt", "a.txt", "c.txt"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, same, same); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLSModifiedSortEqualTiesDeterministic(t *testing.T) {
	ws := sameMtimeWorkspace(t)
	root := openRoot(t, ws)
	// Run twice; results must be identical (deterministic tie-break by name).
	out1 := run(t, root, Input{Path: ".", Sort: "modified", Long: true})
	out2 := run(t, root, Input{Path: ".", Sort: "modified", Long: true})
	names1 := entryNames(out1)
	names2 := entryNames(out2)
	if len(names1) != len(names2) {
		t.Fatalf("length mismatch: %v vs %v", names1, names2)
	}
	for i := range names1 {
		if names1[i] != names2[i] {
			t.Fatalf("nondeterministic order at %d: %v vs %v", i, names1, names2)
		}
	}
	// Tie-break by name ascending: a.txt, b.txt, c.txt.
	want := []string{"a.txt", "b.txt", "c.txt"}
	for i, w := range want {
		if names1[i] != w {
			t.Fatalf("expected %q at %d, got %v", w, i, names1)
		}
	}
}

func TestLSModifiedSortReverseWithTies(t *testing.T) {
	ws := sameMtimeWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Sort: "modified", Reverse: true, Long: true})
	names := entryNames(out)
	// Reverse of name-ascending tie-break: c.txt, b.txt, a.txt.
	want := []string{"c.txt", "b.txt", "a.txt"}
	for i, w := range want {
		if names[i] != w {
			t.Fatalf("expected %q at %d, got %v", w, i, names)
		}
	}
}

func TestLSSizeSortEqualTiesDeterministic(t *testing.T) {
	ws := t.TempDir()
	for _, name := range []string{"b.txt", "a.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(ws, name), []byte("same"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Sort: "size", Long: true})
	names := entryNames(out)
	want := []string{"a.txt", "b.txt", "c.txt"}
	for i, w := range want {
		if names[i] != w {
			t.Fatalf("expected %q at %d, got %v", w, i, names)
		}
	}
}

func TestLSRecursiveSortIsPerDirectory(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "bbb"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, "aaa"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "bbb", "z.txt"), []byte("z"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "aaa", "z.txt"), []byte("z"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Recursive: true, MaxEntries: 1000})
	paths := entryPaths(out)
	// Root-level directories are sorted: aaaa... actually "aaa" < "bbb".
	// Output order: aaa (dir), aaa/z.txt, bbb (dir), bbb/z.txt (per-directory sort).
	if len(paths) < 4 {
		t.Fatalf("expected at least 4 entries, got %v", paths)
	}
	if paths[0] != "aaa" || paths[1] != "aaa/z.txt" || paths[2] != "bbb" || paths[3] != "bbb/z.txt" {
		t.Fatalf("expected per-directory sort, got %v", paths)
	}
}

func TestLSDeterministicTruncation(t *testing.T) {
	ws := t.TempDir()
	for i := 0; i < 10; i++ {
		if err := os.WriteFile(filepath.Join(ws, strconv.Itoa(i)+".txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := openRoot(t, ws)
	out1 := run(t, root, Input{Path: ".", MaxEntries: 4})
	out2 := run(t, root, Input{Path: ".", MaxEntries: 4})
	if len(out1.Entries) != len(out2.Entries) {
		t.Fatalf("nondeterministic truncation: %d vs %d", len(out1.Entries), len(out2.Entries))
	}
	for i := range out1.Entries {
		if out1.Entries[i].Name != out2.Entries[i].Name {
			t.Fatalf("nondeterministic truncation at %d: %v vs %v", i, out1.Entries, out2.Entries)
		}
	}
	if !out1.Truncated || out1.TruncationReason != "max_entries" {
		t.Fatalf("expected max_entries truncation, got %v %q", out1.Truncated, out1.TruncationReason)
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

// newHiddenWorkspace creates a workspace with:
//
//	.hidden/visible.txt            visible-named file inside hidden dir
//	.hidden/nested/visible.txt     visible-named file inside nested hidden dir
//	.hidden/.deep/visible.txt      deeply hidden file
//	visible/visible.txt            visible-named file in visible dir
//	a.txt                          top-level visible file
func newHiddenWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile := func(rel, content string) {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("a.txt", "a")
	writeFile("visible/visible.txt", "v")
	writeFile(".hidden/visible.txt", "hv")
	writeFile(".hidden/nested/visible.txt", "hnv")
	writeFile(".hidden/.deep/visible.txt", "hdv")
	return dir
}

func entryNamesSet(out *Output) map[string]bool {
	s := make(map[string]bool, len(out.Entries))
	for _, e := range out.Entries {
		s[e.Name] = true
	}
	return s
}

func entryPathsSet(out *Output) map[string]bool {
	s := make(map[string]bool, len(out.Entries))
	for _, e := range out.Entries {
		s[e.Path] = true
	}
	return s
}

func TestLSHiddenDirExcludedNonRecursive(t *testing.T) {
	ws := newHiddenWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", All: false, MaxEntries: 1000})
	paths := entryPathsSet(out)
	if paths[".hidden"] {
		t.Fatalf("hidden directory should not appear with all=false: %v", paths)
	}
	if paths[".hidden/visible.txt"] {
		t.Fatalf("visible file inside hidden dir should not appear with all=false: %v", paths)
	}
	if !paths["a.txt"] || !paths["visible"] {
		t.Fatalf("visible entries missing: %v", paths)
	}
}

func TestLSHiddenDirIncludedAllTrue(t *testing.T) {
	ws := newHiddenWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", All: true, MaxEntries: 1000})
	paths := entryPathsSet(out)
	if !paths[".hidden"] {
		t.Fatalf("hidden directory should appear with all=true: %v", paths)
	}
	// Non-recursive mode does not descend into directories.
	if paths[".hidden/visible.txt"] {
		t.Fatalf("non-recursive mode should not list directory contents: %v", paths)
	}
}

func TestLSHiddenDirNotTraversedRecursiveAllFalse(t *testing.T) {
	ws := newHiddenWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Recursive: true, All: false, MaxEntries: 1000})
	paths := entryPathsSet(out)
	// Hidden directory itself must not appear.
	if paths[".hidden"] {
		t.Fatalf("hidden directory should not appear with all=false: %v", paths)
	}
	// Visible descendants of hidden directories must not appear.
	if paths[".hidden/visible.txt"] {
		t.Fatalf("visible descendant of hidden dir must not appear with all=false: %v", paths)
	}
	if paths[".hidden/nested/visible.txt"] {
		t.Fatalf("nested visible descendant of hidden dir must not appear with all=false: %v", paths)
	}
	if paths[".hidden/.deep/visible.txt"] {
		t.Fatalf("deeply hidden descendant must not appear with all=false: %v", paths)
	}
	// Visible non-hidden traversal remains unchanged.
	if !paths["visible/visible.txt"] {
		t.Fatalf("visible nested file missing: %v", paths)
	}
}

func TestLSHiddenDirTraversedRecursiveAllTrue(t *testing.T) {
	ws := newHiddenWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Recursive: true, All: true, MaxEntries: 1000})
	paths := entryPathsSet(out)
	if !paths[".hidden"] {
		t.Fatalf("hidden directory should appear with all=true recursive: %v", paths)
	}
	if !paths[".hidden/visible.txt"] {
		t.Fatalf("visible descendant of hidden dir should appear with all=true recursive: %v", paths)
	}
	if !paths[".hidden/nested/visible.txt"] {
		t.Fatalf("nested visible descendant of hidden dir should appear with all=true recursive: %v", paths)
	}
}

func TestLSHiddenDirResourceLimitAllFalse(t *testing.T) {
	ws := newHiddenWorkspace(t)
	root := openRoot(t, ws)
	// Tiny budget: hidden dir must not consume budget for traversal.
	out := run(t, root, Input{Path: ".", Recursive: true, All: false, MaxEntries: 2})
	paths := entryPathsSet(out)
	if paths[".hidden"] || paths[".hidden/visible.txt"] {
		t.Fatalf("hidden dir or descendant consumed budget with all=false: %v", paths)
	}
}

func TestLSHiddenDirResourceLimitAllTrue(t *testing.T) {
	ws := newHiddenWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: ".", Recursive: true, All: true, MaxEntries: 2})
	paths := entryPathsSet(out)
	// Hidden dir traversal counts against the budget under all=true.
	if !paths[".hidden"] {
		t.Fatalf("hidden directory should be inspected with all=true: %v", paths)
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
