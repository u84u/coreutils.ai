package cat

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

func Handler(root *fsroot.Root) func(context.Context, *mcp.CallToolRequest, Input) (*mcp.CallToolResult, Output, error) {
	op := NewOperation(root)
	return func(ctx context.Context, req *mcp.CallToolRequest, in Input) (*mcp.CallToolResult, Output, error) {
		out, err := op.Run(ctx, in)
		if err != nil {
			return nil, Output{}, err
		}
		return nil, *out, nil
	}
}
