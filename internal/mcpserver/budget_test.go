package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/u84u/coreutils.ai/internal/roots"
)

func newBudgetServer(t *testing.T, ws string) (*Server, func()) {
	t.Helper()
	registry := roots.NewRegistry()
	if _, err := registry.Add(ws, true); err != nil {
		t.Fatalf("Add root: %v", err)
	}
	s := New(registry, "0.1.0")
	return s, func() { _ = s.Close() }
}

func budgetConnect(t *testing.T, ctx context.Context, s *Server) (*mcp.ClientSession, func()) {
	cts, sts := mcp.NewInMemoryTransports()
	if _, err := s.Underlying().Connect(ctx, cts, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "budget-client", Version: "0.1.0"}, nil)
	cs, err := client.Connect(ctx, sts, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	return cs, func() { _ = cs.Close(); _ = s.Close() }
}

func budgetCallLs(t *testing.T, ctx context.Context, cs *mcp.ClientSession, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "ls", Arguments: args})
	if err != nil {
		t.Fatalf("CallTool ls: %v", err)
	}
	return res
}

func budgetStructured(t *testing.T, res *mcp.CallToolResult) map[string]any {
	t.Helper()
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal structured content: %v", err)
	}
	return out
}

func budgetText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	var texts []string
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			texts = append(texts, tc.Text)
		}
	}
	return strings.Join(texts, "")
}

func budgetWriteFiles(t *testing.T, ws string, count int) []string {
	t.Helper()
	var names []string
	for i := 0; i < count; i++ {
		name := strconv.Itoa(i) + ".txt"
		if err := os.WriteFile(filepath.Join(ws, name), []byte(strings.Repeat("x", 50)), 0o644); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	return names
}

func TestMCPBudgetWithinLimit(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	names := budgetWriteFiles(t, ws, 10)
	s, _ := newBudgetServer(t, ws)
	cs, done := budgetConnect(t, ctx, s)
	defer done()

	res := budgetCallLs(t, ctx, cs, map[string]any{"path": ".", "max_output_bytes": 1048576})
	if res.IsError {
		t.Fatalf("ls errored: %v", res.Content)
	}
	st := budgetStructured(t, res)
	if st["truncated"] != false {
		t.Fatalf("expected not truncated within limit, got %v", st)
	}
	if reason, _ := st["truncation_reason"].(string); reason != "" {
		t.Fatalf("expected no truncation reason, got %q", reason)
	}
	entries, _ := st["entries"].([]any)
	if len(entries) != len(names) {
		t.Fatalf("expected %d entries, got %d", len(names), len(entries))
	}
	// Text content is present and consistent with structured content.
	text := budgetText(t, res)
	if text == "" {
		t.Fatal("expected text content")
	}
	var textDoc map[string]any
	if err := json.Unmarshal([]byte(text), &textDoc); err != nil {
		t.Fatalf("text content is not valid JSON: %v", err)
	}
	if textDoc["path"] != st["path"] {
		t.Fatalf("text path %v != structured path %v", textDoc["path"], st["path"])
	}
}

func TestMCPBudgetExceeded(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	budgetWriteFiles(t, ws, 20)
	s, _ := newBudgetServer(t, ws)
	cs, done := budgetConnect(t, ctx, s)
	defer done()

	res := budgetCallLs(t, ctx, cs, map[string]any{"path": ".", "max_output_bytes": 200, "max_entries": 1000})
	if res.IsError {
		t.Fatalf("ls errored: %v", res.Content)
	}
	st := budgetStructured(t, res)
	if st["truncated"] != true {
		t.Fatalf("expected truncated when exceeding limit, got %v", st)
	}
	if reason, _ := st["truncation_reason"].(string); reason != "output_bytes" {
		t.Fatalf("expected output_bytes truncation, got %q", reason)
	}
	// Mandatory metadata must be present even when truncated.
	if _, ok := st["path"]; !ok {
		t.Fatal("missing path metadata")
	}
	if _, ok := st["total_entries_returned"]; !ok {
		t.Fatal("missing total_entries_returned metadata")
	}
	if _, ok := st["entries_inspected"]; !ok {
		t.Fatal("missing entries_inspected metadata")
	}
	entries, _ := st["entries"].([]any)
	if len(entries) == 0 {
		t.Fatal("expected at least one entry")
	}
	// Both representations consistent.
	text := budgetText(t, res)
	var textDoc map[string]any
	if err := json.Unmarshal([]byte(text), &textDoc); err != nil {
		t.Fatalf("text content is not valid JSON: %v", err)
	}
	if textDoc["truncated"] != st["truncated"] {
		t.Fatalf("text truncated %v != structured truncated %v", textDoc["truncated"], st["truncated"])
	}
}

func TestMCPBudgetBoundary(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	budgetWriteFiles(t, ws, 5)
	s, _ := newBudgetServer(t, ws)
	cs, done := budgetConnect(t, ctx, s)
	defer done()

	// Full output size.
	full := budgetCallLs(t, ctx, cs, map[string]any{"path": ".", "max_output_bytes": 1048576, "max_entries": 1000})
	if full.IsError {
		t.Fatalf("full ls errored: %v", full.Content)
	}
	st := budgetStructured(t, full)
	if st["truncated"] != false {
		t.Fatal("full output should not be truncated")
	}
	size := len(mustMarshal(t, st))

	// Exactly the serialized size: not truncated.
	exact := budgetCallLs(t, ctx, cs, map[string]any{"path": ".", "max_output_bytes": size, "max_entries": 1000})
	if exact.IsError {
		t.Fatalf("exact budget ls errored: %v", exact.Content)
	}
	if exactSt := budgetStructured(t, exact); exactSt["truncated"] != false {
		t.Fatalf("expected not truncated at exact boundary, got %v", exactSt)
	}

	// One byte under: truncated.
	under := budgetCallLs(t, ctx, cs, map[string]any{"path": ".", "max_output_bytes": size - 1, "max_entries": 1000})
	if under.IsError {
		t.Fatalf("under budget ls errored: %v", under.Content)
	}
	if underSt := budgetStructured(t, under); underSt["truncated"] != true {
		t.Fatalf("expected truncated one byte under boundary, got %v", underSt)
	}
}

func TestMCPBudgetCombinedLimits(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	budgetWriteFiles(t, ws, 100)
	s, _ := newBudgetServer(t, ws)
	cs, done := budgetConnect(t, ctx, s)
	defer done()

	res := budgetCallLs(t, ctx, cs, map[string]any{"path": ".", "max_entries": 3, "max_output_bytes": 1048576})
	if res.IsError {
		t.Fatalf("ls errored: %v", res.Content)
	}
	st := budgetStructured(t, res)
	if st["truncated"] != true {
		t.Fatalf("expected truncated by max_entries, got %v", st)
	}
	if reason, _ := st["truncation_reason"].(string); reason != "max_entries" {
		t.Fatalf("expected max_entries truncation, got %q", reason)
	}
	entries, _ := st["entries"].([]any)
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(entries))
	}
}

func TestMCPBudgetLargeTree(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	// Build a moderately large tree.
	for i := 0; i < 20; i++ {
		dir := filepath.Join(ws, "d"+strconv.Itoa(i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for j := 0; j < 5; j++ {
			if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(j)+".txt"), []byte("data"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	s, _ := newBudgetServer(t, ws)
	cs, done := budgetConnect(t, ctx, s)
	defer done()

	res := budgetCallLs(t, ctx, cs, map[string]any{"path": ".", "recursive": true, "max_entries": 2000, "max_output_bytes": 1048576})
	if res.IsError {
		t.Fatalf("ls errored: %v", res.Content)
	}
	st := budgetStructured(t, res)
	entries, _ := st["entries"].([]any)
	// 20 dirs * 5 files = 100 files + 20 dirs = 120 entries (root has 20 dirs).
	if len(entries) < 100 {
		t.Fatalf("expected at least 100 entries, got %d", len(entries))
	}
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}
