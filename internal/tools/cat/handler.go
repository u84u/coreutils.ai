package cat

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

// RootResolver looks up an fsroot.Root by session ID. An empty ID resolves to
// the single active root when only one is configured, or returns an
// INVALID_INPUT error when multiple roots are active. On success the caller
// must call release when the root is no longer used.
type RootResolver func(rootID string) (*fsroot.Root, func(), error)

func Handler(resolve RootResolver) func(context.Context, *mcp.CallToolRequest, Input) (*mcp.CallToolResult, Output, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, in Input) (*mcp.CallToolResult, Output, error) {
		root, release, err := resolve(in.RootID)
		if err != nil {
			return nil, Output{}, err
		}
		defer release()
		op := NewOperation(root)
		out, err := op.Run(ctx, in)
		if err != nil {
			return nil, Output{}, err
		}
		return nil, *out, nil
	}
}
