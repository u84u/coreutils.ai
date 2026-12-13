package grep

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

// newWorkspace builds a deterministic fixture workspace:
//
//	a.txt              "alpha match here\nsecond line\nfunction run\n"
//	b.log              "alpha in log\n"
//	binary.bin         NUL byte plus "match" (must be skipped)
//	sub/c.txt          "nested match\n"
//	sub/deep/d.txt     "deep match here\n"
//	.hidden/secret.txt "hidden match\n"
func newWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel, content string) {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "alpha match here\nsecond line\nfunction run\n")
	write("b.log", "alpha in log\n")
	write("binary.bin", "match\x00binary\n")
	write("sub/c.txt", "nested match\n")
	write("sub/deep/d.txt", "deep match here\n")
	write(".hidden/secret.txt", "hidden match\n")
	return dir
}

func openRoot(t *testing.T, ws string) *fsroot.Root {
	t.Helper()
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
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

func matchPaths(out *Output) []string {
	var paths []string
	for _, m := range out.Matches {
		paths = append(paths, m.Path)
	}
	return paths
}

func TestGrepLiteral(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Pattern: "second line", FixedString: true, Path: "a.txt"})
	if len(out.Matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(out.Matches))
	}
	if out.Matches[0].Line != 2 || out.Matches[0].Text != "second line" {
		t.Fatalf("unexpected match: %+v", out.Matches[0])
	}
}

func TestGrepRegex(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Pattern: "^function .+", Path: "a.txt"})
	if len(out.Matches) != 1 || out.Matches[0].Line != 3 {
		t.Fatalf("expected line 3 match, got %+v", out.Matches)
	}
}

func TestGrepLiteralMetacharacters(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.txt"), []byte("a.b\naxb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, dir)
	out := run(t, root, Input{Pattern: "a.b", FixedString: true, Path: "x.txt"})
	if len(out.Matches) != 1 || out.Matches[0].Line != 1 {
		t.Fatalf("fixed string must not treat '.' as regex: %+v", out.Matches)
	}
}

func TestGrepCaseInsensitive(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Pattern: "ALPHA", FixedString: true, CaseInsensitive: true, Path: "a.txt"})
	if len(out.Matches) != 1 || out.Matches[0].Line != 1 {
		t.Fatalf("expected case-insensitive match on line 1, got %+v", out.Matches)
	}
}

func TestGrepEmptyPattern(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	_, err := NewOperation(root).Run(context.Background(), Input{Pattern: ""})
	if err == nil || !errors.IsCode(err, errors.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for empty pattern, got %v", err)
	}
}

func TestGrepInvalidRegex(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	_, err := NewOperation(root).Run(context.Background(), Input{Pattern: "[invalid"})
	if err == nil || !errors.IsCode(err, errors.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for invalid regex, got %v", err)
	}
}

func TestGrepNoMatch(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Pattern: "zzznomatchxyz", FixedString: true})
	if len(out.Matches) != 0 || out.TotalMatches != 0 {
		t.Fatalf("expected no matches, got %+v", out.Matches)
	}
}

func TestGrepRecursiveFindsNested(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Pattern: "match", FixedString: true, Recursive: true})
	paths := matchPaths(out)
	want := map[string]bool{"a.txt": true, "sub/c.txt": true, "sub/deep/d.txt": true}
	for _, p := range paths {
		delete(want, p)
	}
	if len(want) != 0 {
		t.Fatalf("recursive search missed %v (got %v)", want, paths)
	}
}

func TestGrepNonRecursiveOnlyTopLevel(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Pattern: "match", FixedString: true})
	for _, m := range out.Matches {
		if m.Path == "sub/c.txt" || m.Path == "sub/deep/d.txt" {
			t.Fatalf("non-recursive search must not descend: %s", m.Path)
		}
	}
}

func TestGrepHiddenExcluded(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Pattern: "hidden", FixedString: true, Recursive: true})
	if len(out.Matches) != 0 {
		t.Fatalf("hidden files must be skipped with all=false: %+v", out.Matches)
	}
}

func TestGrepHiddenIncluded(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Pattern: "hidden", FixedString: true, Recursive: true, All: true})
	if len(out.Matches) != 1 || out.Matches[0].Path != ".hidden/secret.txt" {
		t.Fatalf("expected hidden match with all=true, got %+v", out.Matches)
	}
}

func TestGrepIncludeGlobFindsNested(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Pattern: "match", FixedString: true, Recursive: true, Include: []string{"*.txt"}})
	paths := matchPaths(out)
	want := map[string]bool{"a.txt": true, "sub/c.txt": true, "sub/deep/d.txt": true}
	for _, p := range paths {
		if p == "b.log" {
			t.Fatalf("include *.txt must not match b.log")
		}
		delete(want, p)
	}
	if len(want) != 0 {
		t.Fatalf("include glob missed %v (got %v)", want, paths)
	}
}

func TestGrepExcludeGlob(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Pattern: "match", FixedString: true, Recursive: true, Exclude: []string{"sub", "*.log"}})
	for _, m := range out.Matches {
		if m.Path == "b.log" || m.Path == "sub/c.txt" || m.Path == "sub/deep/d.txt" {
			t.Fatalf("excluded path returned: %s", m.Path)
		}
	}
	if len(out.Matches) == 0 {
		t.Fatal("expected non-excluded matches")
	}
}

func TestGrepMaxMatches(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Pattern: "match", FixedString: true, Recursive: true, MaxMatches: 2})
	if len(out.Matches) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(out.Matches))
	}
	if !out.Truncated || out.TruncationReason != "max_matches" {
		t.Fatalf("expected max_matches truncation, got truncated=%v reason=%q", out.Truncated, out.TruncationReason)
	}
}

func TestGrepLineNumbers(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Pattern: "function", FixedString: true, Path: "a.txt"})
	if len(out.Matches) != 1 || out.Matches[0].Line != 3 {
		t.Fatalf("expected line 3, got %+v", out.Matches)
	}
}

func TestGrepBinarySkipped(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Pattern: "match", FixedString: true, Recursive: true})
	for _, m := range out.Matches {
		if m.Path == "binary.bin" {
			t.Fatal("binary file must be skipped")
		}
	}
}

func TestGrepPathTraversalRejected(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	_, err := NewOperation(root).Run(context.Background(), Input{Pattern: "x", Path: "../escape"})
	if err == nil || !errors.IsCode(err, errors.CodePathOutsideWorkspace) {
		t.Fatalf("expected PATH_OUTSIDE_WORKSPACE, got %v", err)
	}
}

func TestGrepOutputBudgetExact(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	for i := 0; i < 50; i++ {
		b.WriteString(`he said "match" \ here` + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "lines.txt"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, dir)

	const budget = 600
	out, err := NewOperation(root).Run(context.Background(), Input{
		Pattern:        "match",
		FixedString:    true,
		Path:           "lines.txt",
		MaxOutputBytes: budget,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	raw, merr := json.Marshal(out)
	if merr != nil {
		t.Fatal(merr)
	}
	if len(raw) > budget {
		t.Fatalf("serialized output is %d bytes, budget %d", len(raw), budget)
	}
	if !out.Truncated || out.TruncationReason != "max_output_bytes" {
		t.Fatalf("expected max_output_bytes truncation, got truncated=%v reason=%q", out.Truncated, out.TruncationReason)
	}
	if len(out.Matches) == 0 {
		t.Fatal("expected at least one match within budget")
	}
}

func TestGrepOutputBudgetTooSmall(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	_, err := NewOperation(root).Run(context.Background(), Input{
		Pattern:        "match",
		FixedString:    true,
		Path:           "a.txt",
		MaxOutputBytes: 10,
	})
	if err == nil || !errors.IsCode(err, errors.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for tiny output budget, got %v", err)
	}
}

func TestGrepMultipleFiles(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Pattern: "match", FixedString: true, Recursive: true})
	paths := map[string]bool{}
	for _, m := range out.Matches {
		paths[m.Path] = true
	}
	if len(paths) < 3 {
		t.Fatalf("expected matches in at least 3 files, got %v", paths)
	}
}
