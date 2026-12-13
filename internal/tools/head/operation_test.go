package head

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

func writeFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func openRoot(t *testing.T, ws string) *fsroot.Root {
	t.Helper()
	root, err := fsroot.Open(ws)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

func run(t *testing.T, root *fsroot.Root, in Input) *Output {
	t.Helper()
	out, err := NewOperation(root).Run(context.Background(), in)
	if err != nil {
		t.Fatalf("Run(%+v): %v", in, err)
	}
	return out
}

func wantErr(t *testing.T, root *fsroot.Root, in Input, code errs.Code) {
	t.Helper()
	_, err := NewOperation(root).Run(context.Background(), in)
	if err == nil {
		t.Fatalf("Run(%+v): expected error", in)
	}
	if !errs.IsCode(err, code) {
		t.Fatalf("Run(%+v): got %v, want %v", in, err, code)
	}
}

func TestEmptyFile(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "empty.txt", "")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "empty.txt"})
	if out.Content != "" || out.LinesReturned != 0 || out.Truncated {
		t.Fatalf("got %+v", out)
	}
}

func TestFewerLinesThanDefault(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "one\ntwo\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt"})
	if out.Content != "one\ntwo\n" || out.LinesReturned != 2 || out.Truncated {
		t.Fatalf("got %+v", out)
	}
	if out.BytesReturned != len("one\ntwo\n") || out.FileSize != int64(len("one\ntwo\n")) {
		t.Fatalf("got %+v", out)
	}
}

func TestDefaultIsTenLines(t *testing.T) {
	ws := t.TempDir()
	var sb strings.Builder
	for i := 0; i < 25; i++ {
		sb.WriteString("line\n")
	}
	writeFile(t, ws, "many.txt", sb.String())
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "many.txt"})
	if out.LinesReturned != DefaultLines || !out.Truncated {
		t.Fatalf("got %+v", out)
	}
	if out.TruncationReason != "max_lines" {
		t.Fatalf("reason %q", out.TruncationReason)
	}
	if strings.Count(out.Content, "\n") != DefaultLines {
		t.Fatalf("content lines wrong")
	}
}

func TestExplicitLines(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "1\n2\n3\n4\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", Lines: 2})
	if out.Content != "1\n2\n" || !out.Truncated || out.TruncationReason != "max_lines" {
		t.Fatalf("got %+v", out)
	}
}

// Exactly the requested line count is not truncated.
func TestExactLineCountNotTruncated(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "1\n2\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", Lines: 2})
	if out.Truncated {
		t.Fatalf("got %+v", out)
	}
}

func TestUnterminatedFinalLine(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "no newline")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt"})
	if out.Content != "no newline" || out.LinesReturned != 1 || out.Truncated {
		t.Fatalf("got %+v", out)
	}
}

func TestCRLFPreserved(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "one\r\ntwo\r\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", Lines: 1})
	if out.Content != "one\r\n" {
		t.Fatalf("got %q", out.Content)
	}
}

func TestByteBudgetTruncates(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "aaaa\nbbbb\ncccc\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", MaxBytes: 9})
	if out.Content != "aaaa\n" || out.TruncationReason != "max_bytes" || !out.Truncated {
		t.Fatalf("got %+v", out)
	}
}

// A line longer than the byte budget returns no partial line.
func TestLongLineOverBudget(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "long.txt", strings.Repeat("x", 100)+"\nnext\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "long.txt", MaxBytes: 16})
	if out.Content != "" || out.LinesReturned != 0 {
		t.Fatalf("got %+v", out)
	}
	if !out.Truncated || out.TruncationReason != "max_bytes" {
		t.Fatalf("got %+v", out)
	}
}

func TestBinaryFileRejected(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "bin.dat", "abc\x00def")
	root := openRoot(t, ws)
	wantErr(t, root, Input{Path: "bin.dat"}, errs.CodeBinaryFile)
}

func TestDirectoryRejected(t *testing.T) {
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, ws)
	wantErr(t, root, Input{Path: "sub"}, errs.CodeNotFile)
}

func TestMissingFile(t *testing.T) {
	root := openRoot(t, t.TempDir())
	wantErr(t, root, Input{Path: "nope.txt"}, errs.CodeNotFound)
}

func TestEmptyPathRejected(t *testing.T) {
	root := openRoot(t, t.TempDir())
	wantErr(t, root, Input{}, errs.CodeInvalidInput)
}

func TestPathEscapeRejected(t *testing.T) {
	root := openRoot(t, t.TempDir())
	wantErr(t, root, Input{Path: "../x"}, errs.CodePathOutsideWorkspace)
}

func TestLimitsValidated(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "x\n")
	root := openRoot(t, ws)
	wantErr(t, root, Input{Path: "a.txt", Lines: HardMaxLines + 1}, errs.CodeInvalidInput)
	wantErr(t, root, Input{Path: "a.txt", MaxBytes: HardMaxBytes + 1}, errs.CodeInvalidInput)
}

func TestCancelledContext(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "x\n")
	root := openRoot(t, ws)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewOperation(root).Run(ctx, Input{Path: "a.txt"}); err == nil {
		t.Fatal("expected cancellation error")
	}
}
