package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	errs "github.com/u84u/coreutils.ai/internal/errors"
)

// Config holds the process configuration. Workspace roots are read from the
// COREUTILS_WORKSPACE environment variable as an OS-native path list
// (semicolon on Windows, colon on Unix). A single path is also supported.
type Config struct {
	Workspaces []string
}

// Load parses COREUTILS_WORKSPACE using os.PathListSeparator, trims
// whitespace, skips empty entries, and validates each root is an accessible
// directory. At least one valid root is required.
func Load() (*Config, error) {
	raw := os.Getenv("COREUTILS_WORKSPACE")
	if raw == "" {
		return nil, errs.New(errs.CodeInvalidInput, "COREUTILS_WORKSPACE environment variable is required")
	}

	parts := strings.Split(raw, string(os.PathListSeparator))
	var workspaces []string
	seen := make(map[string]struct{})
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		// Normalize for dedup but keep original for opening.
		abs, err := filepath.Abs(p)
		if err != nil {
			return nil, errs.Wrap(errs.CodeInvalidInput, "invalid workspace path", err)
		}
		if _, dup := seen[abs]; dup {
			continue
		}
		info, statErr := os.Stat(abs)
		if statErr != nil {
			if errors.Is(statErr, os.ErrNotExist) {
				return nil, errs.Wrap(errs.CodeInvalidInput, "workspace path does not exist: "+abs, statErr)
			}
			return nil, errs.Wrap(errs.CodeInvalidInput, "workspace path is not accessible: "+abs, statErr)
		}
		if !info.IsDir() {
			return nil, errs.New(errs.CodeInvalidInput, "workspace path is not a directory: "+abs)
		}
		seen[abs] = struct{}{}
		workspaces = append(workspaces, abs)
	}

	if len(workspaces) == 0 {
		return nil, errs.New(errs.CodeInvalidInput, "COREUTILS_WORKSPACE contains no valid workspace paths")
	}

	return &Config{Workspaces: workspaces}, nil
}
