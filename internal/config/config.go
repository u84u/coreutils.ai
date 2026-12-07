package config

import (
	"errors"
	"os"
)

// Config holds the process configuration. The workspace root is required and
// is read from the COREUTILS_WORKSPACE environment variable.
type Config struct {
	Workspace string
}

func Load() (*Config, error) {
	workspace := os.Getenv("COREUTILS_WORKSPACE")
	if workspace == "" {
		return nil, errors.New("COREUTILS_WORKSPACE environment variable is required")
	}
	return &Config{Workspace: workspace}, nil
}
