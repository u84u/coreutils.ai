package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/u84u/coreutils.ai/internal/fsroot"
	"github.com/u84u/coreutils.ai/internal/tools/cat"
	"github.com/u84u/coreutils.ai/internal/tools/ls"
)

// Server wraps the MCP SDK server and owns tool registration.
type Server struct {
	mcp *mcp.Server
}

// New constructs the server, opens the filesystem root once, and registers the
// ls and cat tools with that shared root.
func New(root *fsroot.Root, version string) *Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "coreutils.ai", Version: version}, nil)
	register(s, root)
	return &Server{mcp: s}
}

func register(s *mcp.Server, root *fsroot.Root) {
	mcp.AddTool(s, ls.Tool(), ls.Handler(root))
	mcp.AddTool(s, cat.Tool(), cat.Handler(root))
}

// Run serves the server over MCP stdio transport until ctx is cancelled or the
// client disconnects. Standard output is reserved for protocol messages; all
// diagnostics go to stderr (configured by the application logger).
func (s *Server) Run(ctx context.Context) error {
	return s.mcp.Run(ctx, &mcp.StdioTransport{})
}

// Underlying returns the SDK server, exposed for in-memory transport tests.
func (s *Server) Underlying() *mcp.Server {
	return s.mcp
}
