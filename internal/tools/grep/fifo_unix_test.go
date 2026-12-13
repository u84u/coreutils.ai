//go:build unix

package grep

import (
	"context"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/u84u/coreutils.ai/internal/errors"
)

// TestGrepNamedPipeExplicitPathRejected ensures an explicit FIFO path is
// rejected as NOT_FILE instead of being opened and blocking on a read.
func TestGrepNamedPipeExplicitPathRejected(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("FIFO creation is not exercised on Windows")
	}
	ws := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(ws, "pipe.fifo"), 0o644); err != nil {
		t.Skipf("cannot create FIFO: %v", err)
	}
	root := openRoot(t, ws)

	done := make(chan error, 1)
	go func() {
		_, err := NewOperation(root).Run(context.Background(), Input{Pattern: "x", Path: "pipe.fifo"})
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !errors.IsCode(err, errors.CodeNotFile) {
			t.Fatalf("expected NOT_FILE for named pipe, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("grep blocked on named pipe")
	}
}

// TestGrepNamedPipeSkippedByWalk ensures recursive traversal never opens a
// FIFO it finds in a directory.
func TestGrepNamedPipeSkippedByWalk(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("FIFO creation is not exercised on Windows")
	}
	ws := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(ws, "pipe.fifo"), 0o644); err != nil {
		t.Skipf("cannot create FIFO: %v", err)
	}
	root := openRoot(t, ws)

	done := make(chan error, 1)
	go func() {
		_, err := NewOperation(root).Run(context.Background(), Input{Pattern: "x", Recursive: true})
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("recursive grep failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("grep blocked on named pipe during recursive walk")
	}
}
