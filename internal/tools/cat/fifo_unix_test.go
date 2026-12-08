//go:build unix

package cat

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	errs "github.com/u84u/coreutils.ai/internal/errors"
)

// TestCatNamedPipeRejected ensures cat rejects a FIFO without blocking on a
// read. A FIFO opened for reading blocks until a writer appears, so cat must
// validate the file type before opening/scanning.
func TestCatNamedPipeRejected(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("FIFO creation is not exercised on Windows")
	}
	ws := t.TempDir()
	fifo := filepath.Join(ws, "pipe.fifo")
	if err := syscall.Mkfifo(fifo, 0o644); err != nil {
		t.Skipf("cannot create FIFO: %v", err)
	}
	root := openRoot(t, ws)

	done := make(chan error, 1)
	go func() {
		_, err := NewOperation(root).Run(context.Background(), Input{Path: "pipe.fifo"})
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected error for named pipe")
		}
		if !errs.IsCode(err, errs.CodeNotFile) {
			t.Fatalf("expected NOT_FILE for named pipe, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cat blocked on named pipe read")
	}
}

// TestCatDirectoryRejected ensures a directory is rejected as NOT_FILE.
func TestCatDirectoryRejectedUnix(t *testing.T) {
	ws := t.TempDir()
	if err := os.Mkdir(filepath.Join(ws, "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, ws)
	_, err := NewOperation(root).Run(context.Background(), Input{Path: "subdir"})
	if err == nil || !errs.IsCode(err, errs.CodeNotFile) {
		t.Fatalf("expected NOT_FILE for directory, got %v", err)
	}
}

// TestCatSocketRejected ensures a unix domain socket is rejected as NOT_FILE
// without blocking.
func TestCatSocketRejected(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix socket test is not exercised on Windows")
	}
	ws := t.TempDir()
	sock := filepath.Join(ws, "sock.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("cannot create unix socket: %v", err)
	}
	defer l.Close()
	defer os.Remove(sock)

	root := openRoot(t, ws)

	done := make(chan error, 1)
	go func() {
		_, err := NewOperation(root).Run(context.Background(), Input{Path: "sock.sock"})
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected error for socket")
		}
		if !errs.IsCode(err, errs.CodeNotFile) {
			t.Fatalf("expected NOT_FILE for socket, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cat blocked on socket")
	}
}
