package app

import (
	"context"
	"log/slog"
	"os"
	"os/signal"

	"github.com/u84u/coreutils.ai/internal/config"
	"github.com/u84u/coreutils.ai/internal/mcpserver"
	"github.com/u84u/coreutils.ai/internal/roots"
	"github.com/u84u/coreutils.ai/internal/version"
)

// Run starts the MCP server over stdio with workspace roots opened once and
// injected into a shared root registry. It returns when the transport is
// closed or ctx is cancelled. All diagnostics are written to stderr via the
// default slog logger.
func Run(ctx context.Context, cfg *config.Config) error {
	if slog.Default() == nil {
		slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	}

	registry := roots.NewRegistry()
	for _, ws := range cfg.Workspaces {
		if _, err := registry.Add(ws, true); err != nil {
			return err
		}
	}

	server := mcpserver.New(registry, version.Version)

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()

	return server.Run(ctx)
}
