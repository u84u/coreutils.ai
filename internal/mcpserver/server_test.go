package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/u84u/coreutils.ai/internal/roots"
)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "a.txt"), []byte("aaa"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "sub", "b.txt"), []byte("bb"), 0o644); err != nil {
		t.Fatal(err)
	}
	registry := roots.NewRegistry()
	if _, err := registry.Add(ws, true); err != nil {
		t.Fatalf("Add root: %v", err)
	}
	return New(registry, "0.1.0"), ws
}

func connect(t *testing.T, ctx context.Context, s *Server) (*mcp.ClientSession, func()) {
	t.Helper()
	cts, sts := mcp.NewInMemoryTransports()
	if _, err := s.mcp.Connect(ctx, cts, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.1.0"}, nil)
	cs, err := client.Connect(ctx, sts, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	return cs, func() { _ = cs.Close(); _ = s.Close() }
}

func toolNames(t *testing.T, cs *mcp.ClientSession) []string {
	t.Helper()
	res, err := cs.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func TestMCPServerIdentity(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestServer(t)
	cs, done := connect(t, ctx, s)
	defer done()

	initRes := cs.InitializeResult()
	if initRes == nil || initRes.ServerInfo == nil {
		t.Fatal("no server initialize result")
	}
	if initRes.ServerInfo.Name != "coreutils.ai" {
		t.Fatalf("server name=%q", initRes.ServerInfo.Name)
	}
	if initRes.ServerInfo.Version != "0.1.0" {
		t.Fatalf("server version=%q", initRes.ServerInfo.Version)
	}
}

func TestMCPToolDiscovery(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestServer(t)
	cs, done := connect(t, ctx, s)
	defer done()

	names := toolNames(t, cs)
	if !contains(names, "ls") || !contains(names, "cat") || !contains(names, "head") || !contains(names, "tail") || !contains(names, "wc") || !contains(names, "tree") || !contains(names, "diff") || !contains(names, "grep") || !contains(names, "stat") || !contains(names, "find") || !contains(names, "file") {
		t.Fatalf("expected ls, cat, head, tail, wc, tree, diff, grep, stat, find, and file tools, got %v", names)
	}
	if !contains(names, "workspace_list") || !contains(names, "workspace_add") || !contains(names, "workspace_remove") {
		t.Fatalf("expected workspace tools, got %v", names)
	}
	if len(names) != 14 {
		t.Fatalf("expected exactly 14 tools, got %v", names)
	}
}

func TestMCPSchemas(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestServer(t)
	cs, done := connect(t, ctx, s)
	defer done()

	res, err := cs.ListTools(context.Background(), &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range res.Tools {
		if tool.InputSchema == nil {
			t.Fatalf("tool %q has nil input schema", tool.Name)
		}
		raw, _ := json.Marshal(tool.InputSchema)
		if !strings.Contains(string(raw), `"additionalProperties"`) {
			t.Fatalf("tool %q schema does not express additionalProperties: %s", tool.Name, raw)
		}
	}
}

func TestMCPCallLs(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestServer(t)
	cs, done := connect(t, ctx, s)
	defer done()

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "ls",
		Arguments: map[string]any{"path": "."},
	})
	if err != nil {
		t.Fatalf("CallTool ls: %v", err)
	}
	if res.IsError {
		t.Fatalf("ls call errored: %v", res.Content)
	}
	got := unwrapStructured[map[string]any](t, res)
	if got["path"] != "." {
		t.Fatalf("path echo=%v", got["path"])
	}
	entries, _ := got["entries"].([]any)
	if len(entries) == 0 {
		t.Fatal("expected entries")
	}
	// workspace-relative paths, no absolute paths
	for _, e := range entries {
		m := e.(map[string]any)
		p := m["path"].(string)
		if filepath.IsAbs(p) {
			t.Fatalf("entry exposes absolute path: %s", p)
		}
	}
}

func TestMCPRejectsUnknownField(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestServer(t)
	cs, done := connect(t, ctx, s)
	defer done()

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "ls",
		Arguments: map[string]any{"path": ".", "bogus_field": 1},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected unknown field to be rejected as an error")
	}
}

func TestMCPRejectsTraversal(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestServer(t)
	cs, done := connect(t, ctx, s)
	defer done()

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "ls",
		Arguments: map[string]any{"path": "../.."},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected traversal to be rejected as an error")
	}
}

func TestMCPCallCat(t *testing.T) {
	ctx := context.Background()
	s, ws := newTestServer(t)
	if err := os.WriteFile(filepath.Join(ws, "readme.txt"), []byte("hello world\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cs, done := connect(t, ctx, s)
	defer done()

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      "cat",
		Arguments: map[string]any{"path": "readme.txt"},
	})
	if err != nil {
		t.Fatalf("CallTool cat: %v", err)
	}
	if res.IsError {
		t.Fatalf("cat call errored: %v", res.Content)
	}
	got := unwrapStructured[map[string]any](t, res)
	if got["content"] != "hello world\n" {
		t.Fatalf("content mismatch: %v", got["content"])
	}
}

func TestMCPCatMissingPath(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestServer(t)
	cs, done := connect(t, ctx, s)
	defer done()

	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "cat",
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if !res.IsError {
		t.Fatal("expected missing path to be rejected")
	}
}

func TestMCPConcurrent(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestServer(t)
	cs, done := connect(t, ctx, s)
	defer done()

	doneCh := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() {
			_, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
				Name:      "ls",
				Arguments: map[string]any{"path": "."},
			})
			doneCh <- err
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-doneCh; err != nil {
			t.Fatalf("concurrent call failed: %v", err)
		}
	}
}

func contains(names []string, want string) bool {
	for _, n := range names {
		if n == want {
			return true
		}
	}
	return false
}

func unwrapStructured[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal structured content: %v", err)
	}
	return out
}
