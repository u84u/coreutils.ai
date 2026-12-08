package traversal

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/u84u/coreutils.ai/internal/fsroot"
)

func newTestWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	mkdir := func(rel string) {
		if err := os.MkdirAll(filepath.Join(dir, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel, content string) {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mkdir("subdir")
	mkdir(".hidden")
	write("a.txt", "a")
	write("b.txt", "b")
	write("subdir/c.txt", "c")
	write("subdir/d.txt", "d")
	write(".hidden/e.txt", "e")
	write(".hidden/f.txt", "f")
	mkdir("subdir/nested")
	write("subdir/nested/g.txt", "g")
	return dir
}

func paths(result *WalkResult) []string {
	var p []string
	for _, e := range result.Entries {
		p = append(p, e.Path)
	}
	return p
}

func TestWalkNonRecursive(t *testing.T) {
	ws := newTestWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	res, err := Walk(context.Background(), root, WalkOptions{StartPath: "."})
	if err != nil {
		t.Fatal(err)
	}
	got := paths(res)
	// Non-recursive: only top-level entries, hidden excluded by default.
	want := []string{"a.txt", "b.txt", "subdir"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestWalkRecursive(t *testing.T) {
	ws := newTestWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	res, err := Walk(context.Background(), root, WalkOptions{StartPath: ".", Recursive: true})
	if err != nil {
		t.Fatal(err)
	}
	got := paths(res)
	// All entries, sorted per directory, hidden excluded by default:
	// a.txt, b.txt, subdir, subdir/c.txt, subdir/d.txt, subdir/nested, subdir/nested/g.txt
	want := []string{
		"a.txt", "b.txt", "subdir",
		"subdir/c.txt", "subdir/d.txt", "subdir/nested",
		"subdir/nested/g.txt",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestWalkHiddenExcludedAllFalse(t *testing.T) {
	ws := newTestWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	res, err := Walk(context.Background(), root, WalkOptions{StartPath: ".", Recursive: true, All: false})
	if err != nil {
		t.Fatal(err)
	}
	got := paths(res)
	for _, p := range got {
		if p == ".hidden" || p == ".hidden/e.txt" || p == ".hidden/f.txt" {
			t.Fatalf("hidden entry should not appear with all=false: %s", p)
		}
	}
	// Visible entries should still be present.
	foundA := false
	foundSubdirC := false
	for _, p := range got {
		if p == "a.txt" {
			foundA = true
		}
		if p == "subdir/c.txt" {
			foundSubdirC = true
		}
	}
	if !foundA || !foundSubdirC {
		t.Fatalf("visible entries missing: %v", got)
	}
}

func TestWalkHiddenIncludedAllTrue(t *testing.T) {
	ws := newTestWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	res, err := Walk(context.Background(), root, WalkOptions{StartPath: ".", Recursive: true, All: true})
	if err != nil {
		t.Fatal(err)
	}
	got := paths(res)
	foundHidden := false
	foundHiddenE := false
	for _, p := range got {
		if p == ".hidden" {
			foundHidden = true
		}
		if p == ".hidden/e.txt" {
			foundHiddenE = true
		}
	}
	if !foundHidden || !foundHiddenE {
		t.Fatalf("hidden entries should appear with all=true: %v", got)
	}
}

func TestWalkMaxEntries(t *testing.T) {
	ws := newTestWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	res, err := Walk(context.Background(), root, WalkOptions{StartPath: ".", Recursive: true, MaxEntries: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(res.Entries))
	}
	if !res.Truncated || res.TruncationReason != "max_entries" {
		t.Fatalf("expected truncated with max_entries, got truncated=%v reason=%q", res.Truncated, res.TruncationReason)
	}
}

func TestWalkTypeFilterFile(t *testing.T) {
	ws := newTestWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	res, err := Walk(context.Background(), root, WalkOptions{StartPath: ".", Recursive: true, TypeFilter: TypeFilterFile})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range res.Entries {
		if e.Type != "file" {
			t.Fatalf("expected file type, got %s for %s", e.Type, e.Path)
		}
	}
}

func TestWalkTypeFilterDirectory(t *testing.T) {
	ws := newTestWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	res, err := Walk(context.Background(), root, WalkOptions{StartPath: ".", Recursive: true, TypeFilter: TypeFilterDirectory})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range res.Entries {
		if e.Type != "directory" {
			t.Fatalf("expected directory type, got %s for %s", e.Type, e.Path)
		}
	}
}

func TestWalkIncludeExclude(t *testing.T) {
	ws := newTestWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	// Include only .txt files.
	res, err := Walk(context.Background(), root, WalkOptions{StartPath: ".", Recursive: true, Include: []string{"*.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range res.Entries {
		if e.Type != "file" {
			t.Fatalf("include *.txt should only match files, got %s for %s", e.Type, e.Path)
		}
	}

	// Exclude subdir.
	res2, err := Walk(context.Background(), root, WalkOptions{StartPath: ".", Recursive: true, Exclude: []string{"subdir*"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range res2.Entries {
		if e.Path == "subdir" || e.Path == "subdir/c.txt" || e.Path == "subdir/d.txt" || e.Path == "subdir/nested" || e.Path == "subdir/nested/g.txt" {
			t.Fatalf("exclude subdir* should not match %s", e.Path)
		}
	}
}

func TestWalkDeterministicOrder(t *testing.T) {
	ws := newTestWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	res1, err := Walk(context.Background(), root, WalkOptions{StartPath: ".", Recursive: true})
	if err != nil {
		t.Fatal(err)
	}
	res2, err := Walk(context.Background(), root, WalkOptions{StartPath: ".", Recursive: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res1.Entries) != len(res2.Entries) {
		t.Fatalf("nondeterministic length: %d vs %d", len(res1.Entries), len(res2.Entries))
	}
	for i := range res1.Entries {
		if res1.Entries[i].Path != res2.Entries[i].Path {
			t.Fatalf("nondeterministic order at %d: %s vs %s", i, res1.Entries[i].Path, res2.Entries[i].Path)
		}
	}
}

func TestWalkContextCancellation(t *testing.T) {
	ws := newTestWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = Walk(ctx, root, WalkOptions{StartPath: ".", Recursive: true})
	if err == nil {
		t.Fatal("expected context cancellation error")
	}
}
