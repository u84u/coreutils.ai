package app

import (
	"context"
	"log/slog"
	"os"
	"os/signal"

	"github.com/u84u/coreutils.ai/internal/config"
	"github.com/u84u/coreutils.ai/internal/fsroot"
	"github.com/u84u/coreutils.ai/internal/mcpserver"
	"github.com/u84u/coreutils.ai/internal/version"
)

// Run starts the MCP server over stdio with the workspace root opened once and
// injected into both tools. It returns when the transport is closed or ctx is
// cancelled. All diagnostics are written to stderr via the default slog logger.
func Run(ctx context.Context, cfg *config.Config) error {
	if slog.Default() == nil {
		slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	}

	root, err := fsroot.Open(cfg.Workspace)
	if err != nil {
		return err
	}
	defer root.Close()

	server := mcpserver.New(root, version.Version)

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	return server.Run(ctx)
}
