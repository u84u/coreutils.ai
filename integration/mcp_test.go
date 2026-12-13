package integration

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/u84u/coreutils.ai/internal/mcpserver"
	"github.com/u84u/coreutils.ai/internal/roots"
)

func newInMemorySession(t *testing.T, ws string) (*mcp.ClientSession, func()) {
	t.Helper()
	registry := roots.NewRegistry()
	if _, err := registry.Add(ws, true); err != nil {
		t.Fatalf("Add root: %v", err)
	}
	s := mcpserver.New(registry, "0.1.0")
	cts, sts := mcp.NewInMemoryTransports()
	if _, err := s.Underlying().Connect(context.Background(), cts, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "it-client", Version: "0.1.0"}, nil)
	cs, err := client.Connect(context.Background(), sts, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	return cs, func() { _ = cs.Close(); _ = s.Close() }
}

func call(t *testing.T, ctx context.Context, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool %s: %v", name, err)
	}
	return res
}

func TestIntegrationLsCat(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "README.md"), []byte("# hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, "internal", "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "internal", "tools", "x.go"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cs, done := newInMemorySession(t, ws)
	defer done()

	// List root.
	res := call(t, ctx, cs, "ls", map[string]any{"path": "."})
	if res.IsError {
		t.Fatalf("ls root errored: %v", res.Content)
	}
	rootEntries := entries(t, res)
	if !containsName(rootEntries, "README.md") || !containsName(rootEntries, "main.go") || !containsName(rootEntries, "internal") {
		t.Fatalf("unexpected root entries: %v", names(rootEntries))
	}

	// List nested.
	res = call(t, ctx, cs, "ls", map[string]any{"path": "internal/tools"})
	if res.IsError {
		t.Fatalf("ls nested errored: %v", res.Content)
	}
	if !containsName(entries(t, res), "x.go") {
		t.Fatalf("nested missing x.go: %v", names(entries(t, res)))
	}

	// Recursive bounded.
	res = call(t, ctx, cs, "ls", map[string]any{"path": ".", "recursive": true, "max_entries": 1000})
	if res.IsError {
		t.Fatalf("ls recursive errored: %v", res.Content)
	}
	paths := entryPaths(entries(t, res))
	if !contains(paths, "internal/tools/x.go") {
		t.Fatalf("recursive missing internal/tools/x.go: %v", paths)
	}

	// Traversal rejected.
	res = call(t, ctx, cs, "ls", map[string]any{"path": ".."})
	if !res.IsError {
		t.Fatal("expected traversal rejection")
	}

	// Cat README.
	res = call(t, ctx, cs, "cat", map[string]any{"path": "README.md"})
	if res.IsError {
		t.Fatalf("cat errored: %v", res.Content)
	}
	if content(t, res) != "# hi\n" {
		t.Fatalf("cat content mismatch: %q", content(t, res))
	}

	// Cat numbered.
	res = call(t, ctx, cs, "cat", map[string]any{"path": "main.go", "number_lines": true})
	if res.IsError {
		t.Fatalf("cat numbered errored: %v", res.Content)
	}
	if content(t, res) != "1\tpackage main\n" {
		t.Fatalf("cat numbered mismatch: %q", content(t, res))
	}

	// Cat missing file.
	res = call(t, ctx, cs, "cat", map[string]any{"path": "does-not-exist.txt"})
	if !res.IsError {
		t.Fatal("expected missing file error")
	}

	// Cat directory.
	res = call(t, ctx, cs, "cat", map[string]any{"path": "internal"})
	if !res.IsError {
		t.Fatal("expected not-a-file error")
	}
}

func TestIntegrationGrep(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	write := func(rel, content string) {
		if err := os.MkdirAll(filepath.Join(ws, filepath.Dir(rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ws, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go", "package main\n// needle\n")
	write("internal/deep.go", "package internal\n// needle\n")
	write(".hidden/secret.go", "// needle\n")

	cs, done := newInMemorySession(t, ws)
	defer done()

	// Recursive search finds nested matches, skips hidden entries.
	res := call(t, ctx, cs, "grep", map[string]any{"pattern": "needle", "fixed_string": true, "recursive": true})
	if res.IsError {
		t.Fatalf("grep errored: %v", res.Content)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var doc struct {
		Matches []struct {
			Path string `json:"path"`
			Line int    `json:"line"`
		} `json:"matches"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	paths := map[string]bool{}
	for _, m := range doc.Matches {
		paths[m.Path] = true
	}
	if !paths["main.go"] || !paths["internal/deep.go"] {
		t.Fatalf("recursive grep missed files: %v", paths)
	}
	if paths[".hidden/secret.go"] {
		t.Fatal("hidden file must not be searched with all=false")
	}

	// Invalid regex is a tool error.
	res = call(t, ctx, cs, "grep", map[string]any{"pattern": "[invalid"})
	if !res.IsError {
		t.Fatal("expected invalid regex error")
	}
}

func TestIntegrationStat(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "data.txt"), []byte("1234567890"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	cs, done := newInMemorySession(t, ws)
	defer done()

	type statDoc struct {
		Path     string `json:"path"`
		Type     string `json:"type"`
		Size     *int64 `json:"size"`
		Mode     string `json:"mode"`
		Modified string `json:"modified"`
	}
	stat := func(args map[string]any) (statDoc, bool) {
		t.Helper()
		res := call(t, ctx, cs, "stat", args)
		if res.IsError {
			return statDoc{}, false
		}
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		var doc statDoc
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		return doc, true
	}

	doc, ok := stat(map[string]any{"path": "data.txt"})
	if !ok {
		t.Fatal("stat file errored")
	}
	if doc.Path != "data.txt" || doc.Type != "file" {
		t.Fatalf("unexpected stat result: %+v", doc)
	}
	if doc.Size == nil || *doc.Size != 10 {
		t.Fatalf("size=%v, want 10", doc.Size)
	}
	if doc.Mode == "" || doc.Modified == "" {
		t.Fatalf("missing mode/modified: %+v", doc)
	}

	doc, ok = stat(map[string]any{"path": "dir"})
	if !ok || doc.Type != "directory" {
		t.Fatalf("unexpected directory stat: %+v", doc)
	}

	if _, ok := stat(map[string]any{"path": "nope.txt"}); ok {
		t.Fatal("expected error for missing path")
	}
	if _, ok := stat(map[string]any{"path": "../up.txt"}); ok {
		t.Fatal("expected error for traversal path")
	}
}

func TestIntegrationFind(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, "internal", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "internal", "deep", "util.go"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "notes.md"), []byte("n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cs, done := newInMemorySession(t, ws)
	defer done()

	res := call(t, ctx, cs, "find", map[string]any{"extension": ".go"})
	if res.IsError {
		t.Fatalf("find errored: %v", res.Content)
	}
	ps := entryPaths(entries(t, res))
	if len(ps) != 2 || !contains(ps, "main.go") || !contains(ps, "internal/deep/util.go") {
		t.Fatalf("find extension result: %v", ps)
	}
	for _, p := range ps {
		if filepath.IsAbs(p) {
			t.Fatalf("find exposes absolute path: %s", p)
		}
	}

	res = call(t, ctx, cs, "find", map[string]any{"type": "directory"})
	if res.IsError {
		t.Fatalf("find type errored: %v", res.Content)
	}
	ps = entryPaths(entries(t, res))
	if !contains(ps, "internal") || !contains(ps, "internal/deep") || contains(ps, "main.go") {
		t.Fatalf("find type result: %v", ps)
	}

	res = call(t, ctx, cs, "find", map[string]any{"name": "*.nomatch"})
	if res.IsError {
		t.Fatalf("find no-match errored: %v", res.Content)
	}
	if len(entries(t, res)) != 0 {
		t.Fatalf("expected empty no-match result: %v", entryPaths(entries(t, res)))
	}

	if res := call(t, ctx, cs, "find", map[string]any{"type": "banana"}); !res.IsError {
		t.Fatal("expected error for invalid type")
	}
	if res := call(t, ctx, cs, "find", map[string]any{"path": "../up"}); !res.IsError {
		t.Fatal("expected error for traversal path")
	}
}

func entries(t *testing.T, res *mcp.CallToolResult) []map[string]any {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var doc struct {
		Entries []map[string]any `json:"entries"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return doc.Entries
}

func names(entries []map[string]any) []string {
	var out []string
	for _, e := range entries {
		out = append(out, e["name"].(string))
	}
	return out
}

func containsName(entries []map[string]any, want string) bool {
	for _, e := range entries {
		if e["name"] == want {
			return true
		}
	}
	return false
}

func entryPaths(entries []map[string]any) []string {
	var out []string
	for _, e := range entries {
		out = append(out, e["path"].(string))
	}
	return out
}

func contains(paths []string, want string) bool {
	for _, p := range paths {
		if p == want {
			return true
		}
	}
	return false
}

func content(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var doc struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return doc.Content
}

func TestIntegrationFile(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "notes.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "raw.bin"), []byte("ab\x00cd"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	cs, done := newInMemorySession(t, ws)
	defer done()

	cases := []struct {
		path string
		want string
	}{
		{"notes.txt", "text"},
		{"raw.bin", "binary"},
		{"sub", "special"},
	}
	for _, c := range cases {
		res := call(t, ctx, cs, "file", map[string]any{"path": c.path})
		if res.IsError {
			t.Fatalf("file %s errored: %v", c.path, res.Content)
		}
		var doc struct {
			Path           string `json:"path"`
			Classification string `json:"classification"`
		}
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if doc.Classification != c.want {
			t.Fatalf("file %s: got %q, want %q", c.path, doc.Classification, c.want)
		}
		if filepath.IsAbs(doc.Path) {
			t.Fatalf("file exposes absolute path: %s", doc.Path)
		}
	}

	res := call(t, ctx, cs, "file", map[string]any{"path": "missing.txt"})
	if !res.IsError {
		t.Fatal("expected error for missing file")
	}
}

func TestIntegrationHead(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "notes.txt"), []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cs, done := newInMemorySession(t, ws)
	defer done()

	res := call(t, ctx, cs, "head", map[string]any{"path": "notes.txt", "lines": 2})
	if res.IsError {
		t.Fatalf("head errored: %v", res.Content)
	}
	var doc struct {
		Content       string `json:"content"`
		LinesReturned int    `json:"lines_returned"`
		Truncated     bool   `json:"truncated"`
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc.Content != "a\nb\n" || doc.LinesReturned != 2 || !doc.Truncated {
		t.Fatalf("got %+v", doc)
	}

	binary := filepath.Join(ws, "raw.bin")
	if err := os.WriteFile(binary, []byte("x\x00y"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = call(t, ctx, cs, "head", map[string]any{"path": "raw.bin"})
	if !res.IsError {
		t.Fatal("expected binary file error")
	}
}

func TestIntegrationTail(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "notes.txt"), []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cs, done := newInMemorySession(t, ws)
	defer done()

	res := call(t, ctx, cs, "tail", map[string]any{"path": "notes.txt", "lines": 2})
	if res.IsError {
		t.Fatalf("tail errored: %v", res.Content)
	}
	var doc struct {
		Content       string `json:"content"`
		LinesReturned int    `json:"lines_returned"`
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc.Content != "b\nc\n" || doc.LinesReturned != 2 {
		t.Fatalf("got %+v", doc)
	}
}

func TestIntegrationWc(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "notes.txt"), []byte("one two\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cs, done := newInMemorySession(t, ws)
	defer done()

	res := call(t, ctx, cs, "wc", map[string]any{"path": "notes.txt"})
	if res.IsError {
		t.Fatalf("wc errored: %v", res.Content)
	}
	var doc struct {
		Lines        int64 `json:"lines"`
		Words        int64 `json:"words"`
		Bytes        int64 `json:"bytes"`
		ScanComplete bool  `json:"scan_complete"`
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc.Lines != 2 || doc.Words != 3 || doc.Bytes != 14 || !doc.ScanComplete {
		t.Fatalf("got %+v", doc)
	}
}

func TestIntegrationTree(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "sub", "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "sub", "deep", "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cs, done := newInMemorySession(t, ws)
	defer done()

	res := call(t, ctx, cs, "tree", map[string]any{"max_depth": 1})
	if res.IsError {
		t.Fatalf("tree errored: %v", res.Content)
	}
	var doc struct {
		Entries []struct {
			Path  string `json:"path"`
			Type  string `json:"type"`
			Depth int    `json:"depth"`
		} `json:"entries"`
		Truncated        bool   `json:"truncated"`
		TruncationReason string `json:"truncation_reason"`
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(doc.Entries) != 1 || doc.Entries[0].Path != "sub" || doc.Entries[0].Depth != 1 {
		t.Fatalf("entries: %+v", doc.Entries)
	}
	if !doc.Truncated || doc.TruncationReason != "max_depth" {
		t.Fatalf("truncation: %+v", doc)
	}
}

func TestIntegrationDiff(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "b.txt"), []byte("one\nTWO\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cs, done := newInMemorySession(t, ws)
	defer done()

	res := call(t, ctx, cs, "diff", map[string]any{"path_a": "a.txt", "path_b": "b.txt"})
	if res.IsError {
		t.Fatalf("diff errored: %v", res.Content)
	}
	var doc struct {
		Identical    bool `json:"identical"`
		LinesAdded   int  `json:"lines_added"`
		LinesRemoved int  `json:"lines_removed"`
		Hunks        []struct {
			Lines []string `json:"lines"`
		} `json:"hunks"`
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc.Identical || doc.LinesAdded != 1 || doc.LinesRemoved != 1 || len(doc.Hunks) != 1 {
		t.Fatalf("got %+v", doc)
	}

	res = call(t, ctx, cs, "diff", map[string]any{"path_a": "a.txt", "path_b": "a.txt"})
	if res.IsError {
		t.Fatalf("diff errored: %v", res.Content)
	}
	raw, err = json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !doc.Identical {
		t.Fatalf("same file not identical: %+v", doc)
	}
}
