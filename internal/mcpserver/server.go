package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/u84u/coreutils.ai/internal/roots"
	"github.com/u84u/coreutils.ai/internal/tools/cat"
	"github.com/u84u/coreutils.ai/internal/tools/diff"
	"github.com/u84u/coreutils.ai/internal/tools/file"
	"github.com/u84u/coreutils.ai/internal/tools/find"
	"github.com/u84u/coreutils.ai/internal/tools/grep"
	"github.com/u84u/coreutils.ai/internal/tools/head"
	"github.com/u84u/coreutils.ai/internal/tools/ls"
	"github.com/u84u/coreutils.ai/internal/tools/stat"
	"github.com/u84u/coreutils.ai/internal/tools/tail"
	"github.com/u84u/coreutils.ai/internal/tools/tree"
	"github.com/u84u/coreutils.ai/internal/tools/wc"
)

// Server wraps the MCP SDK server and owns tool registration.
type Server struct {
	mcp      *mcp.Server
	registry *roots.Registry
}

// New constructs the server, opens the filesystem roots once, registers the
// path tools (ls, cat, head, tail, wc, tree, diff, grep, stat, find, file)
// with a root resolver, and registers
// the workspace_* management tools.
func New(registry *roots.Registry, version string) *Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "coreutils.ai", Version: version}, nil)
	svr := &Server{mcp: s, registry: registry}
	svr.register(s)
	return svr
}

func (s *Server) register(m *mcp.Server) {
	// Path tools use a root resolver that looks up root_id from tool input.
	mcp.AddTool(m, ls.Tool(), ls.Handler(s.registry.Resolve))
	mcp.AddTool(m, cat.Tool(), cat.Handler(s.registry.Resolve))
	mcp.AddTool(m, head.Tool(), head.Handler(s.registry.Resolve))
	mcp.AddTool(m, tail.Tool(), tail.Handler(s.registry.Resolve))
	mcp.AddTool(m, wc.Tool(), wc.Handler(s.registry.Resolve))
	mcp.AddTool(m, tree.Tool(), tree.Handler(s.registry.Resolve))
	mcp.AddTool(m, diff.Tool(), diff.Handler(s.registry.Resolve))
	mcp.AddTool(m, grep.Tool(), grep.Handler(s.registry.Resolve))
	mcp.AddTool(m, stat.Tool(), stat.Handler(s.registry.Resolve))
	mcp.AddTool(m, find.Tool(), find.Handler(s.registry.Resolve))
	mcp.AddTool(m, file.Tool(), file.Handler(s.registry.Resolve))

	// Workspace management tools operate on the registry directly.
	mcp.AddTool(m, workspaceListTool(), s.handleWorkspaceList)
	mcp.AddTool(m, workspaceAddTool(), s.handleWorkspaceAdd)
	mcp.AddTool(m, workspaceRemoveTool(), s.handleWorkspaceRemove)
}

// Run serves the server over MCP stdio transport until ctx is cancelled or the
// client disconnects. Standard output is reserved for protocol messages; all
// diagnostics go to stderr (configured by the application logger).
func (s *Server) Run(ctx context.Context) error {
	return s.mcp.Run(ctx, &mcp.StdioTransport{})
}

// Close closes all roots in the registry. It is safe to call multiple times.
func (s *Server) Close() error {
	return s.registry.Close()
}

// Underlying returns the SDK server, exposed for in-memory transport tests.
func (s *Server) Underlying() *mcp.Server {
	return s.mcp
}
