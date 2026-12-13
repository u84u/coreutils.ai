package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	errs "github.com/u84u/coreutils.ai/internal/errors"
)

const envVar = "COREUTILS_WORKSPACE"

func mkdir(t *testing.T, parts ...string) string {
	t.Helper()
	dir := filepath.Join(parts...)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadRequiresEnvVar(t *testing.T) {
	t.Setenv(envVar, "")
	_, err := Load()
	if err == nil || !errs.IsCode(err, errs.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for empty env, got %v", err)
	}
}

func TestLoadRejectsOnlySeparators(t *testing.T) {
	t.Setenv(envVar, strings.Repeat(string(os.PathListSeparator), 3))
	_, err := Load()
	if err == nil || !errs.IsCode(err, errs.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for separators only, got %v", err)
	}
}

func TestLoadSingleRoot(t *testing.T) {
	ws := t.TempDir()
	t.Setenv(envVar, ws)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Workspaces) != 1 {
		t.Fatalf("workspaces=%v", cfg.Workspaces)
	}
	if cfg.Workspaces[0] != filepath.Clean(ws) {
		t.Fatalf("root=%q, want %q", cfg.Workspaces[0], filepath.Clean(ws))
	}
}

func TestLoadResolvesRelativePath(t *testing.T) {
	base := t.TempDir()
	sub := mkdir(t, base, "project")
	t.Chdir(base)
	t.Setenv(envVar, "project")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want, err := filepath.Abs(sub)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Workspaces) != 1 || cfg.Workspaces[0] != want {
		t.Fatalf("workspaces=%v, want [%s]", cfg.Workspaces, want)
	}
}

func TestLoadDeduplicatesRoots(t *testing.T) {
	ws := t.TempDir()
	sep := string(os.PathListSeparator)
	t.Setenv(envVar, ws+sep+ws+sep+filepath.Join(ws, "."))
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Workspaces) != 1 {
		t.Fatalf("expected one deduplicated root, got %v", cfg.Workspaces)
	}
}

func TestLoadTrimsWhitespace(t *testing.T) {
	ws := t.TempDir()
	sep := string(os.PathListSeparator)
	t.Setenv(envVar, "  "+ws+"  "+sep+"  ")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Workspaces) != 1 || cfg.Workspaces[0] != filepath.Clean(ws) {
		t.Fatalf("workspaces=%v", cfg.Workspaces)
	}
}

func TestLoadMultipleRootsInOrder(t *testing.T) {
	base := t.TempDir()
	a := mkdir(t, base, "a")
	b := mkdir(t, base, "b")
	sep := string(os.PathListSeparator)
	t.Setenv(envVar, a+sep+b)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Workspaces) != 2 || cfg.Workspaces[0] != filepath.Clean(a) || cfg.Workspaces[1] != filepath.Clean(b) {
		t.Fatalf("workspaces=%v, want [%s %s]", cfg.Workspaces, a, b)
	}
}

func TestLoadRejectsMissingDirectory(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	t.Setenv(envVar, missing)
	_, err := Load()
	if err == nil || !errs.IsCode(err, errs.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for missing directory, got %v", err)
	}
	if !strings.Contains(err.Error(), missing) {
		t.Fatalf("error does not name the bad path: %v", err)
	}
}

func TestLoadRejectsFile(t *testing.T) {
	ws := t.TempDir()
	file := filepath.Join(ws, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(envVar, file)
	_, err := Load()
	if err == nil || !errs.IsCode(err, errs.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for regular file, got %v", err)
	}
}

func TestLoadRejectsOneBadRootAmongGood(t *testing.T) {
	good := t.TempDir()
	bad := filepath.Join(t.TempDir(), "missing")
	sep := string(os.PathListSeparator)
	t.Setenv(envVar, good+sep+bad)
	_, err := Load()
	if err == nil || !errs.IsCode(err, errs.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT when any root is invalid, got %v", err)
	}
}
