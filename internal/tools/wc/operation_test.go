package wc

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
	if out.Lines == nil || *out.Lines != 0 || out.Words == nil || *out.Words != 0 || out.Bytes != 0 {
		t.Fatalf("got %+v", out)
	}
	if !out.ScanComplete {
		t.Fatalf("got %+v", out)
	}
}

func TestSimpleCounts(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "one two\nthree\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt"})
	if *out.Lines != 2 || *out.Words != 3 || out.Bytes != int64(len("one two\nthree\n")) {
		t.Fatalf("got %+v", out)
	}
	if out.FileSize != int64(len("one two\nthree\n")) || !out.ScanComplete {
		t.Fatalf("got %+v", out)
	}
}

// A file without a final newline has one fewer line than text lines.
func TestFinalNewlineSemantics(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "a\nb")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt"})
	if *out.Lines != 1 || *out.Words != 2 {
		t.Fatalf("got %+v", out)
	}
}

func TestCRLFCounts(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "a\r\nb\r\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt"})
	if *out.Lines != 2 || *out.Words != 2 || out.Bytes != 6 {
		t.Fatalf("got %+v", out)
	}
}

func TestWhitespaceWordBoundaries(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "  a\tb\n\nc   ")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt"})
	if *out.Words != 3 || *out.Lines != 2 {
		t.Fatalf("got %+v", out)
	}
}

func TestUnicodeWordsAndRunes(t *testing.T) {
	ws := t.TempDir()
	content := "héllo 世界\n"
	writeFile(t, ws, "u.txt", content)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "u.txt", Runes: true, Words: true, Bytes: true})
	if *out.Words != 2 {
		t.Fatalf("got %+v", out)
	}
	if out.Runes == nil || *out.Runes != int64(len([]rune(content))) {
		t.Fatalf("runes: %v", out.Runes)
	}
	if out.Bytes != int64(len(content)) {
		t.Fatalf("bytes: %d", out.Bytes)
	}
}

// Rune counting must not split a multi-byte rune at a chunk boundary.
func TestRuneAcrossChunkBoundary(t *testing.T) {
	ws := t.TempDir()
	// 32 KiB of ASCII then a rune that straddles the 64 KiB read boundary.
	content := strings.Repeat("a", readChunk-1) + "é" + strings.Repeat("b", 10)
	writeFile(t, ws, "boundary.txt", content)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "boundary.txt", Runes: true})
	if *out.Runes != int64(len([]rune(content))) {
		t.Fatalf("runes %d, want %d", *out.Runes, len([]rune(content)))
	}
}

func TestMalformedUTF8RunesCounted(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "bad.txt", string([]byte{0xff, 'a', '\n'}))
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "bad.txt", Runes: true})
	if *out.Runes != 3 {
		t.Fatalf("runes %d, want 3", *out.Runes)
	}
}

func TestBytesOnlyUsesMetadata(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "abc")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", Bytes: true})
	if out.Bytes != 3 || out.Lines != nil || out.Words != nil || out.Runes != nil {
		t.Fatalf("got %+v", out)
	}
	if !out.ScanComplete {
		t.Fatalf("got %+v", out)
	}
}

func TestOnlyOneCount(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "a b\nc\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", Words: true})
	if out.Words == nil || *out.Words != 3 {
		t.Fatalf("got %+v", out)
	}
	if out.Lines != nil || out.Runes != nil {
		t.Fatalf("got %+v", out)
	}
}

func TestScanLimitMarksIncomplete(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", strings.Repeat("x\n", 20))
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", MaxScanBytes: 5})
	if out.ScanComplete || out.TruncationReason != "scan_limit" {
		t.Fatalf("got %+v", out)
	}
	if out.ScannedBytes != 5 || *out.Lines != 2 {
		t.Fatalf("got %+v", out)
	}
	if out.Bytes != int64(len(strings.Repeat("x\n", 20))) {
		t.Fatalf("bytes should come from metadata, got %d", out.Bytes)
	}
}

func TestExactScanBytesIsComplete(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "abcdef")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", MaxScanBytes: 6})
	if !out.ScanComplete || out.TruncationReason != "" {
		t.Fatalf("got %+v", out)
	}
}

func TestTooLargeScanLimitRejected(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "a")
	root := openRoot(t, ws)
	wantErr(t, root, Input{Path: "a.txt", MaxScanBytes: HardMaxScanBytes + 1}, errs.CodeInvalidInput)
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
