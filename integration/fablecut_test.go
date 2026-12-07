package integration

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fablecutWorkspace(t *testing.T) string {
	t.Helper()
	ws := os.Getenv("FABLECUT_PATH")
	if ws == "" {
		t.Skip("FABLECUT_PATH is not set; skipping FableCut integration test")
	}
	if _, err := os.Stat(ws); err != nil {
		t.Skipf("FABLECUT_PATH %q not accessible: %v", ws, err)
	}
	return ws
}

func gitPorcelain(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "status", "--porcelain").Output()
	if err != nil {
		t.Fatalf("git status --porcelain: %v", err)
	}
	return string(out)
}

func TestFableCutIntegration(t *testing.T) {
	ws := fablecutWorkspace(t)
	ctx := context.Background()

	before := gitPorcelain(t, ws)

	cs, done := newInMemorySession(t, ws)
	defer done()

	// 1. List the repository root; verify workspace-relative paths only.
	res := call(t, ctx, cs, "ls", map[string]any{"path": "."})
	if res.IsError {
		t.Fatalf("ls root errored: %v", res.Content)
	}
	rootEntries := entries(t, res)
	for _, e := range rootEntries {
		p := e["path"].(string)
		if filepath.IsAbs(p) {
			t.Fatalf("root entry exposes absolute path: %s", p)
		}
		if strings.HasPrefix(p, "../") {
			t.Fatalf("root entry escapes workspace: %s", p)
		}
	}

	// Discover candidate files without hardcoding FableCut structure.
	doc := findEntry(rootEntries, func(e map[string]any) bool {
		n := strings.ToLower(e["name"].(string))
		return strings.Contains(n, "readme") || strings.HasSuffix(n, ".md")
	})
	cfg := findEntry(rootEntries, func(e map[string]any) bool {
		name := e["name"].(string)
		return name == "package.json" || strings.HasSuffix(name, ".json")
	})
	src := findEntry(rootEntries, func(e map[string]any) bool {
		name := e["name"].(string)
		return strings.HasSuffix(name, ".js")
	})

	// Find a nested source file by descending into a likely source directory.
	nested := ""
	for _, e := range rootEntries {
		if e["type"] != "directory" {
			continue
		}
		name := e["name"].(string)
		switch strings.ToLower(name) {
		case "library", "exports", "src", "internal", "app":
		default:
			continue
		}
		res2 := call(t, ctx, cs, "ls", map[string]any{"path": name})
		if res2.IsError {
			continue
		}
		for _, se := range entries(t, res2) {
			sname := se["name"].(string)
			if se["type"] == "file" && (strings.HasSuffix(sname, ".js") || strings.HasSuffix(sname, ".go") || strings.HasSuffix(sname, ".ts")) {
				nested = name + "/" + sname
				break
			}
		}
		if nested != "" {
			break
		}
	}

	// 2-4. Read representative files: doc, config, source, nested source.
	catFile := func(path string) {
		if path == "" {
			return
		}
		res := call(t, ctx, cs, "cat", map[string]any{"path": path})
		if res.IsError {
			t.Fatalf("cat %s errored: %v", path, res.Content)
		}
		if content(t, res) == "" {
			t.Fatalf("cat %s returned empty content", path)
		}
	}
	catFile(entryPath(doc))
	catFile(entryPath(cfg))
	catFile(entryPath(src))
	catFile(nested)

	// Numbered lines + line limit on a source file.
	if path := entryPath(src); path != "" {
		res := call(t, ctx, cs, "cat", map[string]any{"path": path, "number_lines": true, "max_lines": 5})
		if res.IsError {
			t.Fatalf("cat numbered errored: %v", res.Content)
		}
	}

	// Missing file.
	res = call(t, ctx, cs, "cat", map[string]any{"path": "__does_not_exist__.txt"})
	if !res.IsError {
		t.Fatal("expected missing file error")
	}

	// Directory passed as file.
	res = call(t, ctx, cs, "cat", map[string]any{"path": "."})
	if !res.IsError {
		t.Fatal("expected not-a-file error for directory")
	}

	// Attempted workspace escape.
	res = call(t, ctx, cs, "ls", map[string]any{"path": ".."})
	if !res.IsError {
		t.Fatal("expected traversal rejection")
	}

	// Read-only invariant: working tree status must be unchanged.
	after := gitPorcelain(t, ws)
	if before != after {
		t.Fatalf("FableCut working tree changed!\nbefore=%q\nafter=%q", before, after)
	}
}

func findEntry(entries []map[string]any, pred func(map[string]any) bool) map[string]any {
	for _, e := range entries {
		if pred(e) {
			return e
		}
	}
	return nil
}

func entryPath(e map[string]any) string {
	if e == nil {
		return ""
	}
	return e["path"].(string)
}
