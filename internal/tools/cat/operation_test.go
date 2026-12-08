package cat

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func run(t *testing.T, root *fsroot.Root, in Input) *Output {
	t.Helper()
	out, err := NewOperation(root).Run(context.Background(), in)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out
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

func TestCatSmallFile(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "hello.txt", "alpha\nbeta\ngamma\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "hello.txt"})
	if out.Content != "alpha\nbeta\ngamma\n" {
		t.Fatalf("content mismatch: %q", out.Content)
	}
	if out.LinesReturned != 3 || out.EndLine != 3 || out.NextStartLine != 4 {
		t.Fatalf("line accounting wrong: %+v", out)
	}
	if out.BytesReturned != len(out.Content) {
		t.Fatalf("bytes returned mismatch: %d vs %d", out.BytesReturned, len(out.Content))
	}
}

func TestCatCRLFPreserved(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "crlf.txt", "a\r\nb\r\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "crlf.txt"})
	if out.Content != "a\r\nb\r\n" {
		t.Fatalf("crlf not preserved: %q", out.Content)
	}
}

func TestCatNoFinalNewline(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "nonewline.txt", "abc")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "nonewline.txt"})
	if out.Content != "abc" {
		t.Fatalf("content mismatch: %q", out.Content)
	}
	if out.EndLine != 1 || out.NextStartLine != 2 {
		t.Fatalf("line accounting wrong: %+v", out)
	}
}

func TestCatNumberedLines(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "n.txt", "first\nsecond\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "n.txt", NumberLines: true})
	if out.Content != "1\tfirst\n2\tsecond\n" {
		t.Fatalf("numbered content mismatch: %q", out.Content)
	}
}

func TestCatStartLine(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "s.txt", "line1\nline2\nline3\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "s.txt", StartLine: 2})
	if out.Content != "line2\nline3\n" {
		t.Fatalf("start line content mismatch: %q", out.Content)
	}
	if out.StartLine != 2 || out.EndLine != 3 || out.NextStartLine != 4 {
		t.Fatalf("start line accounting wrong: %+v", out)
	}
}

func TestCatLineLimit(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "l.txt", "line1\nline2\nline3\nline4\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "l.txt", MaxLines: 2})
	if out.Content != "line1\nline2\n" {
		t.Fatalf("line limit content mismatch: %q", out.Content)
	}
	if !out.Truncated || out.TruncationReason != "max_lines" {
		t.Fatalf("expected max_lines truncation: %+v", out)
	}
	if out.EndLine != 2 || out.NextStartLine != 3 {
		t.Fatalf("line limit accounting wrong: %+v", out)
	}
}

func TestCatByteLimit(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "b.txt", "aaaa\nbbbb\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "b.txt", MaxBytes: 5})
	if !out.Truncated || out.TruncationReason != "max_bytes" {
		t.Fatalf("expected max_bytes truncation: %+v", out)
	}
	if out.LinesReturned != 1 {
		t.Fatalf("expected 1 line returned, got %d", out.LinesReturned)
	}
}

func TestCatUnicode(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "u.txt", "héllo wörld\n日本語\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "u.txt"})
	if out.Content != "héllo wörld\n日本語\n" {
		t.Fatalf("unicode mismatch: %q", out.Content)
	}
}

func TestCatBinaryFile(t *testing.T) {
	ws := t.TempDir()
	path := filepath.Join(ws, "bin.dat")
	if err := os.WriteFile(path, []byte("hi\x00there"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, ws)
	_, err := NewOperation(root).Run(context.Background(), Input{Path: "bin.dat"})
	if err == nil {
		t.Fatal("expected BINARY_FILE error")
	}
	if !errorsIsCode(err, errs.CodeBinaryFile) {
		t.Fatalf("expected BINARY_FILE, got %v", err)
	}
}

func TestCatMissingFile(t *testing.T) {
	ws := t.TempDir()
	root := openRoot(t, ws)
	_, err := NewOperation(root).Run(context.Background(), Input{Path: "nope.txt"})
	if err == nil || !errorsIsCode(err, errs.CodeNotFound) {
		t.Fatalf("expected NOT_FOUND, got %v", err)
	}
}

func TestCatDirectory(t *testing.T) {
	ws := t.TempDir()
	if err := os.Mkdir(filepath.Join(ws, "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, ws)
	_, err := NewOperation(root).Run(context.Background(), Input{Path: "subdir"})
	if err == nil || !errorsIsCode(err, errs.CodeNotFile) {
		t.Fatalf("expected NOT_FILE, got %v", err)
	}
}

func TestCatPathTraversal(t *testing.T) {
	ws := t.TempDir()
	root := openRoot(t, ws)
	_, err := NewOperation(root).Run(context.Background(), Input{Path: "../secret.txt"})
	if err == nil || !errorsIsCode(err, errs.CodePathOutsideWorkspace) {
		t.Fatalf("expected PATH_OUTSIDE_WORKSPACE, got %v", err)
	}
}

func TestCatInvalidEncoding(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "t.txt", "hi\n")
	root := openRoot(t, ws)
	_, err := NewOperation(root).Run(context.Background(), Input{Path: "t.txt", Encoding: "latin-1"})
	if err == nil || !errorsIsCode(err, errs.CodeInvalidInput) {
		t.Fatalf("expected INVALID_INPUT for encoding, got %v", err)
	}
}

func TestCatUTF8AcrossChunkBoundary(t *testing.T) {
	ws := t.TempDir()
	// A 3-byte UTF-8 character (é is 2 bytes; use a 3-byte one: € is 3 bytes).
	writeFile(t, ws, "boundary.txt", "a€b€c€d€e\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "boundary.txt"})
	if out.Content != "a€b€c€d€e\n" {
		t.Fatalf("utf-8 boundary mismatch: %q", out.Content)
	}
}

func TestCatStartLineScanAccounting(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "long.txt", strings.Repeat("x\n", 100))
	root := openRoot(t, ws)
	// max_scan_bytes smaller than the bytes needed to reach start_line.
	_, err := NewOperation(root).Run(context.Background(), Input{Path: "long.txt", StartLine: 100, MaxScanBytes: 100})
	if err == nil || !errorsIsCode(err, errs.CodeScanLimit) {
		t.Fatalf("expected SCAN_LIMIT, got %v", err)
	}
}

func errorsIsCode(err error, code errs.Code) bool {
	return errs.IsCode(err, code)
}
