package mcpserver

import (
	"context"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/roots"
)

// workspaceListInput is the (empty) input for workspace_list.
type workspaceListInput struct{}

// workspaceListOutput lists active roots.
type workspaceListOutput struct {
	Roots []roots.RootInfo `json:"roots"`
}

func workspaceListTool() *mcp.Tool {
	s, err := jsonschema.For[workspaceListInput](nil)
	if err != nil {
		panic(err)
	}
	out, err := jsonschema.For[workspaceListOutput](nil)
	if err != nil {
		panic(err)
	}
	return &mcp.Tool{
		Name:         "workspace_list",
		Description:  "List active workspace roots with IDs, origin, and protection status. Full absolute paths are hidden.",
		InputSchema:  s,
		OutputSchema: out,
	}
}

func (s *Server) handleWorkspaceList(ctx context.Context, req *mcp.CallToolRequest, in workspaceListInput) (*mcp.CallToolResult, workspaceListOutput, error) {
	return nil, workspaceListOutput{Roots: s.registry.List()}, nil
}

// workspaceAddInput is the input for workspace_add.
type workspaceAddInput struct {
	Path   string `json:"path"`
	Reason string `json:"reason,omitempty"`
}

// workspaceAddOutput returns the assigned root ID.
type workspaceAddOutput struct {
	RootID string `json:"root_id"`
}

func workspaceAddTool() *mcp.Tool {
	s, err := jsonschema.For[workspaceAddInput](nil)
	if err != nil {
		panic(err)
	}
	s.Properties["path"].Description = "Absolute path of the directory to add as a workspace root."
	s.Properties["reason"].Description = "Concise reason for adding this root."
	out, err := jsonschema.For[workspaceAddOutput](nil)
	if err != nil {
		panic(err)
	}
	return &mcp.Tool{
		Name:         "workspace_add",
		Description:  "Add a runtime workspace root. Startup roots from COREUTILS_WORKSPACE are protected. Runtime roots are not persisted across sessions.",
		InputSchema:  s,
		OutputSchema: out,
	}
}

func (s *Server) handleWorkspaceAdd(ctx context.Context, req *mcp.CallToolRequest, in workspaceAddInput) (*mcp.CallToolResult, workspaceAddOutput, error) {
	if in.Path == "" {
		return nil, workspaceAddOutput{}, errors.New(errors.CodeInvalidInput, "path is required")
	}
	if in.Reason == "" {
		return nil, workspaceAddOutput{}, errors.New(errors.CodeInvalidInput, "reason is required")
	}
	// The path must be absolute and must not be a broad root such as a drive
	// root or the home directory. The registry performs these checks.
	rootID, err := s.registry.AddRuntime(in.Path)
	if err != nil {
		return nil, workspaceAddOutput{}, err
	}
	return nil, workspaceAddOutput{RootID: rootID}, nil
}

// workspaceRemoveInput is the input for workspace_remove.
type workspaceRemoveInput struct {
	RootID string `json:"root_id"`
}

// workspaceRemoveOutput is the (empty) output for workspace_remove.
type workspaceRemoveOutput struct{}

func workspaceRemoveTool() *mcp.Tool {
	s, err := jsonschema.For[workspaceRemoveInput](nil)
	if err != nil {
		panic(err)
	}
	s.Properties["root_id"].Description = "ID of the runtime workspace root to remove."
	out, err := jsonschema.For[workspaceRemoveOutput](nil)
	if err != nil {
		panic(err)
	}
	return &mcp.Tool{
		Name:         "workspace_remove",
		Description:  "Remove a runtime-added workspace root by ID. Startup roots are protected and cannot be removed.",
		InputSchema:  s,
		OutputSchema: out,
	}
}

func (s *Server) handleWorkspaceRemove(ctx context.Context, req *mcp.CallToolRequest, in workspaceRemoveInput) (*mcp.CallToolResult, workspaceRemoveOutput, error) {
	if in.RootID == "" {
		return nil, workspaceRemoveOutput{}, errors.New(errors.CodeInvalidInput, "root_id is required")
	}
	if err := s.registry.Remove(in.RootID); err != nil {
		return nil, workspaceRemoveOutput{}, err
	}
	return nil, workspaceRemoveOutput{}, nil
}
