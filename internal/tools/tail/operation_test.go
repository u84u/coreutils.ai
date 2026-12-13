package tail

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

func TestSingleLineNoNewline(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "only")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt"})
	if out.Content != "only" || out.LinesReturned != 1 || out.Truncated {
		t.Fatalf("got %+v", out)
	}
}

func TestTrailingNewlineNoPhantomLine(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "one\ntwo\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", Lines: 1})
	if out.Content != "two\n" || out.LinesReturned != 1 {
		t.Fatalf("got %+v", out)
	}
}

func TestLastLinesWithNewline(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "1\n2\n3\n4\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", Lines: 2})
	if out.Content != "3\n4\n" || out.LinesReturned != 2 {
		t.Fatalf("got %+v", out)
	}
	if !out.Truncated || out.TruncationReason != "max_lines" {
		t.Fatalf("got %+v", out)
	}
}

func TestLastLinesWithoutFinalNewline(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "1\n2\n3")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", Lines: 2})
	if out.Content != "2\n3" || out.LinesReturned != 2 {
		t.Fatalf("got %+v", out)
	}
}

func TestWholeFileFitsNotTruncated(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "1\n2\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", Lines: 5})
	if out.Truncated || out.Content != "1\n2\n" || out.LinesReturned != 2 {
		t.Fatalf("got %+v", out)
	}
}

func TestBlankLinesCount(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "\n\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", Lines: 1})
	if out.Content != "\n" || out.LinesReturned != 1 {
		t.Fatalf("got %+v", out)
	}
	out = run(t, root, Input{Path: "a.txt", Lines: 2})
	if out.Content != "\n\n" || out.LinesReturned != 2 || out.Truncated {
		t.Fatalf("got %+v", out)
	}
}

func TestCRLFPreserved(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "one\r\ntwo\r\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", Lines: 1})
	if out.Content != "two\r\n" {
		t.Fatalf("got %q", out.Content)
	}
}

func TestByteBudgetDropsLeadingLines(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "aaaa\nbbbb\ncccc\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "a.txt", Lines: 3, MaxBytes: 9})
	if out.Content != "cccc\n" || out.TruncationReason != "max_bytes" || !out.Truncated {
		t.Fatalf("got %+v", out)
	}
}

// A single line larger than the byte budget returns nothing, not a partial line.
func TestLongLineOverBudget(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "long.txt", strings.Repeat("x", 100)+"\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "long.txt", MaxBytes: 16})
	if out.Content != "" || out.LinesReturned != 0 || !out.Truncated {
		t.Fatalf("got %+v", out)
	}
	if out.TruncationReason != "max_bytes" {
		t.Fatalf("reason %q", out.TruncationReason)
	}
}

// A huge file is read from the end, so the last line is found without reading
// the whole prefix.
func TestHugeFileReadsFromEnd(t *testing.T) {
	ws := t.TempDir()
	var sb strings.Builder
	sb.WriteString(strings.Repeat("x", 32*1024))
	sb.WriteString("\nEND\n")
	writeFile(t, ws, "huge.txt", sb.String())
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "huge.txt", Lines: 1})
	if out.Content != "END\n" || out.LinesReturned != 1 {
		t.Fatalf("got %+v", out)
	}
	if !out.Truncated && out.FileSize != int64(sb.Len()) {
		t.Fatalf("got %+v", out)
	}
}

// A file with one long unterminated line cannot be tailed as a line; the call
// stops at the scan cap instead of reading without bound.
func TestScanLimitOnHugeSingleLine(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "one.txt", strings.Repeat("y", hardMaxScanBytes+1024))
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "one.txt"})
	if out.Content != "" || !out.Truncated || out.TruncationReason != "scan_limit" {
		t.Fatalf("got %+v", out)
	}
}

func TestBinaryContentRejected(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "bin.dat", "abc\x00def\n")
	root := openRoot(t, ws)
	wantErr(t, root, Input{Path: "bin.dat"}, errs.CodeBinaryFile)
}

func TestMalformedUTF8Rejected(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "bad.txt", string([]byte{0xff, 0xfe, 'a', '\n'}))
	root := openRoot(t, ws)
	wantErr(t, root, Input{Path: "bad.txt"}, errs.CodeMalformedEncoding)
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
