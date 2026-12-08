package grep

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

// repoRoot finds the go module root by walking up from the test directory.
func repoRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// referenceWorkspace returns the FableCut clone path as a real reference repo.
// FableCut is gitignored and untracked (read-only benchmark clone).
func referenceWorkspace(t *testing.T) string {
	t.Helper()
	root := repoRoot()
	if root == "" {
		t.Skip("could not find go module root")
	}
	ws := filepath.Join(root, "FableCut")
	if _, err := os.Stat(ws); os.IsNotExist(err) {
		t.Skip("FableCut reference repo not found at " + ws)
	}
	return ws
}

func matchCount(out *Output) int {
	return len(out.Matches)
}

func TestGrepLiteral(t *testing.T) {
	ws := referenceWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	out, err := NewOperation(root).Run(context.Background(), Input{
		Pattern:     "function run(",
		FixedString: true,
		Path:        "analyze.js",
	})
	if err != nil {
		t.Fatal(err)
	}
	if matchCount(out) != 1 {
		t.Fatalf("expected 1 match for 'function run(', got %d", matchCount(out))
	}
	if out.Matches[0].Line != 24 {
		t.Fatalf("expected line 24, got %d", out.Matches[0].Line)
	}
	if out.Matches[0].Text != "function run(cmd, args, { binary = false } = {}) {" {
		t.Fatalf("unexpected match text: %q", out.Matches[0].Text)
	}
}

func TestGrepRegex(t *testing.T) {
	ws := referenceWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	out, err := NewOperation(root).Run(context.Background(), Input{
		Pattern: "async function",
		Path:    "analyze.js",
	})
	if err != nil {
		t.Fatal(err)
	}
	if matchCount(out) < 3 {
		t.Fatalf("expected at least 3 async functions in analyze.js, got %d: %v", matchCount(out), out.Matches)
	}
}

func TestGrepCaseInsensitive(t *testing.T) {
	ws := referenceWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	out, err := NewOperation(root).Run(context.Background(), Input{
		Pattern:         "FUNCTION",
		FixedString:     true,
		CaseInsensitive: true,
		Path:            "analyze.js",
	})
	if err != nil {
		t.Fatal(err)
	}
	if matchCount(out) < 5 {
		t.Fatalf("expected at least 5 function declarations (case-insensitive), got %d", matchCount(out))
	}
}

func TestGrepEmptyPattern(t *testing.T) {
	ws := referenceWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	_, err = NewOperation(root).Run(context.Background(), Input{Pattern: ""})
	if err == nil || !errors.IsCode(err, errors.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for empty pattern, got %v", err)
	}
}

func TestGrepInvalidRegex(t *testing.T) {
	ws := referenceWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	_, err = NewOperation(root).Run(context.Background(), Input{Pattern: "[invalid"})
	if err == nil || !errors.IsCode(err, errors.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for invalid regex, got %v", err)
	}
}

func TestGrepNoMatch(t *testing.T) {
	ws := referenceWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	out, err := NewOperation(root).Run(context.Background(), Input{
		Pattern:     "zzznomatchxyz",
		FixedString: true,
		Path:        "analyze.js",
	})
	if err != nil {
		t.Fatal(err)
	}
	if matchCount(out) != 0 {
		t.Fatalf("expected 0 matches, got %d", matchCount(out))
	}
}

func TestGrepRecursive(t *testing.T) {
	ws := referenceWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	out, err := NewOperation(root).Run(context.Background(), Input{
		Pattern:     "function",
		FixedString: true,
		Recursive:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if matchCount(out) == 0 {
		t.Fatal("expected matches when searching recursively")
	}
}

func TestGrepHiddenExcluded(t *testing.T) {
	ws := referenceWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	// Search for something that only exists in hidden dirs.
	// .gitignore should contain "node_modules" or similar.
	out, err := NewOperation(root).Run(context.Background(), Input{
		Pattern:     "node_modules",
		FixedString: true,
		Recursive:   true,
		All:         false,
	})
	if err != nil {
		t.Fatal(err)
	}
	// .gitignore is at root (not hidden), should still match
	// Hidden dirs like .git/ should NOT be traversed
	for _, m := range out.Matches {
		// Should not contain .git paths
		if m.Path == ".git" || (len(m.Path) > 4 && m.Path[:4] == ".git") {
			t.Fatalf("hidden .git directory should not be traversed: %s", m.Path)
		}
	}
}

func TestGrepHiddenIncluded(t *testing.T) {
	ws := referenceWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	// .gitignore is a hidden file (starts with '.') and contains "project.json".
	// With All=false it should not be traversed; with All=true it should match.
	outFalse, err := NewOperation(root).Run(context.Background(), Input{
		Pattern:     "project.json",
		FixedString: true,
		Recursive:   true,
		All:         false,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range outFalse.Matches {
		if m.Path == ".gitignore" {
			t.Fatal(".gitignore should not be traversed when All=false")
		}
	}

	outTrue, err := NewOperation(root).Run(context.Background(), Input{
		Pattern:     "project.json",
		FixedString: true,
		Recursive:   true,
		All:         true,
	})
	if err != nil {
		t.Fatal(err)
	}
	foundGitIgnore := false
	for _, m := range outTrue.Matches {
		if m.Path == ".gitignore" {
			foundGitIgnore = true
		}
	}
	if !foundGitIgnore {
		t.Fatal("expected .gitignore to match when All=true")
	}
}

func TestGrepIncludeGlob(t *testing.T) {
	ws := referenceWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	out, err := NewOperation(root).Run(context.Background(), Input{
		Pattern:     "function",
		FixedString: true,
		Recursive:   true,
		Include:     []string{"analyze.js"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if matchCount(out) == 0 {
		t.Fatal("expected matches in analyze.js")
	}
	for _, m := range out.Matches {
		if m.Path != "analyze.js" {
			t.Fatalf("unexpected path with include filter: %s", m.Path)
		}
	}
}

func TestGrepExcludeGlob(t *testing.T) {
	ws := referenceWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	out, err := NewOperation(root).Run(context.Background(), Input{
		Pattern:     "function",
		FixedString: true,
		Recursive:   true,
		Exclude:     []string{"analyze.js"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range out.Matches {
		if m.Path == "analyze.js" {
			t.Fatalf("analyze.js should be excluded: %s", m.Path)
		}
	}
}

func TestGrepMaxMatches(t *testing.T) {
	ws := referenceWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	out, err := NewOperation(root).Run(context.Background(), Input{
		Pattern:     "function",
		FixedString: true,
		Recursive:   true,
		MaxMatches:  3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if matchCount(out) != 3 {
		t.Fatalf("expected 3 matches (max_matches=3), got %d", matchCount(out))
	}
	if !out.Truncated || out.TruncationReason != "max_matches" {
		t.Fatalf("expected truncated with max_matches, got truncated=%v reason=%q", out.Truncated, out.TruncationReason)
	}
}

func TestGrepLineNumber(t *testing.T) {
	ws := referenceWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	out, err := NewOperation(root).Run(context.Background(), Input{
		Pattern:     "function probe(",
		FixedString: true,
		Path:        "analyze.js",
	})
	if err != nil {
		t.Fatal(err)
	}
	if matchCount(out) != 1 {
		t.Fatalf("expected 1 match, got %d", matchCount(out))
	}
	if out.Matches[0].Line != 40 {
		t.Fatalf("expected line 40, got %d", out.Matches[0].Line)
	}
}

func TestGrepMultipleFiles(t *testing.T) {
	ws := referenceWorkspace(t)
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	out, err := NewOperation(root).Run(context.Background(), Input{
		Pattern:     "function",
		FixedString: true,
		Recursive:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, m := range out.Matches {
		paths[m.Path] = true
	}
	if len(paths) < 2 {
		t.Fatalf("expected matches in multiple files, got %d files: %v", len(paths), paths)
	}
}
