//go:build unix

package stat

import (
	"path/filepath"
	"syscall"
	"testing"
)

// TestStatNamedPipe ensures a FIFO is identified from metadata without being
// opened; opening a FIFO for reading would block until a writer appears.
func TestStatNamedPipe(t *testing.T) {
	ws := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(ws, "pipe.fifo"), 0o644); err != nil {
		t.Skipf("cannot create FIFO: %v", err)
	}
	root := openRoot(t, ws)

	out := run(t, root, Input{Path: "pipe.fifo"})
	if out.Type != TypeOther {
		t.Fatalf("type=%q, want other", out.Type)
	}
	if out.Size != nil {
		t.Fatalf("special file must not report a byte size: %d", *out.Size)
	}
}
