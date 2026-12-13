package roots

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/u84u/coreutils.ai/internal/errors"
)

func TestAddRuntimeRejectsRelativePath(t *testing.T) {
	r := NewRegistry()
	defer r.Close()
	_, err := r.AddRuntime("relative/path")
	if err == nil || !errors.IsCode(err, errors.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for relative path, got %v", err)
	}
}

func TestAddRuntimeRejectsBroadRoot(t *testing.T) {
	r := NewRegistry()
	defer r.Close()
	ws := t.TempDir()
	broad := string(filepath.Separator)
	if vol := filepath.VolumeName(ws); vol != "" {
		broad = vol + string(filepath.Separator)
	}
	_, err := r.AddRuntime(broad)
	if err == nil || !errors.IsCode(err, errors.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for broad root %q, got %v", broad, err)
	}
}

func TestAddRuntimeRejectsDuplicate(t *testing.T) {
	r := NewRegistry()
	defer r.Close()
	ws := t.TempDir()
	if _, err := r.AddRuntime(ws); err != nil {
		t.Fatalf("first add: %v", err)
	}
	_, err := r.AddRuntime(ws)
	if err == nil || !errors.IsCode(err, errors.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for duplicate root, got %v", err)
	}
}

func TestAddRuntimeAcceptsSubdirectory(t *testing.T) {
	r := NewRegistry()
	defer r.Close()
	sub := filepath.Join(t.TempDir(), "project")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	id, err := r.AddRuntime(sub)
	if err != nil {
		t.Fatalf("AddRuntime: %v", err)
	}
	if _, release, err := r.Resolve(id); err != nil {
		t.Fatalf("root %q not registered: %v", id, err)
	} else {
		release()
	}
	infos := r.List()
	if len(infos) != 1 || infos[0].Origin != "runtime" || infos[0].Protected {
		t.Fatalf("unexpected root info: %+v", infos)
	}
}

func TestRemoveProtectsStartupRoot(t *testing.T) {
	r := NewRegistry()
	defer r.Close()
	id, err := r.Add(t.TempDir(), true)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := r.Remove(id); err == nil || !errors.IsCode(err, errors.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for protected root, got %v", err)
	}
}

func TestRemoveClosesRootWhenIdle(t *testing.T) {
	r := NewRegistry()
	defer r.Close()
	id, err := r.AddRuntime(t.TempDir())
	if err != nil {
		t.Fatalf("AddRuntime: %v", err)
	}
	root, release, err := r.Resolve(id)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	release()

	if err := r.Remove(id); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	// No request uses the root, so Remove closes the handle.
	if _, err := root.Stat("."); err == nil {
		t.Fatal("removed root is still open")
	}
	if _, _, err := r.Resolve(id); err == nil || !errors.IsCode(err, errors.CodeNotFound) {
		t.Fatalf("expected NOT_FOUND after remove, got %v", err)
	}
	if len(r.List()) != 0 {
		t.Fatalf("removed root still listed: %+v", r.List())
	}
}

func TestRemoveWaitsForInFlightUse(t *testing.T) {
	r := NewRegistry()
	defer r.Close()
	id, err := r.AddRuntime(t.TempDir())
	if err != nil {
		t.Fatalf("AddRuntime: %v", err)
	}
	root, release, err := r.Resolve(id)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	if err := r.Remove(id); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	// The handle stays open while the request uses the root.
	if _, err := root.Stat("."); err != nil {
		t.Fatalf("root closed during an active use: %v", err)
	}

	release()
	release() // A second release must not count again.
	if _, err := root.Stat("."); err == nil {
		t.Fatal("root still open after the last use was released")
	}
}
