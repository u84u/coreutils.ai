package diff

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

func TestIdenticalFiles(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "one\ntwo\n")
	writeFile(t, ws, "b.txt", "one\ntwo\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{PathA: "a.txt", PathB: "b.txt"})
	if !out.Identical || out.LinesAdded != 0 || out.LinesRemoved != 0 || len(out.Hunks) != 0 {
		t.Fatalf("got %+v", out)
	}
	if out.Mode != ModeText {
		t.Fatalf("mode %q", out.Mode)
	}
}

func TestInsertion(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "one\nthree\n")
	writeFile(t, ws, "b.txt", "one\ntwo\nthree\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{PathA: "a.txt", PathB: "b.txt"})
	if out.LinesAdded != 1 || out.LinesRemoved != 0 || out.Identical {
		t.Fatalf("got %+v", out)
	}
	if len(out.Hunks) != 1 {
		t.Fatalf("hunks %+v", out.Hunks)
	}
	got := strings.Join(out.Hunks[0].Lines, "|")
	if !strings.Contains(got, "+two") || !strings.Contains(got, " one") {
		t.Fatalf("hunk lines %q", got)
	}
}

func TestDeletion(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "one\ntwo\nthree\n")
	writeFile(t, ws, "b.txt", "one\nthree\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{PathA: "a.txt", PathB: "b.txt"})
	if out.LinesRemoved != 1 || out.LinesAdded != 0 {
		t.Fatalf("got %+v", out)
	}
	if !strings.Contains(strings.Join(out.Hunks[0].Lines, "|"), "-two") {
		t.Fatalf("hunk lines %+v", out.Hunks)
	}
}

func TestReplacement(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "a\nb\nc\n")
	writeFile(t, ws, "b.txt", "a\nB\nc\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{PathA: "a.txt", PathB: "b.txt"})
	if out.LinesAdded != 1 || out.LinesRemoved != 1 {
		t.Fatalf("got %+v", out)
	}
}

func TestLineNumbers(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "1\n2\n3\n4\n5\n")
	writeFile(t, ws, "b.txt", "1\n2\nX\n4\n5\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{PathA: "a.txt", PathB: "b.txt", Context: 1})
	h := out.Hunks[0]
	if h.OldStart != 2 || h.OldLines != 3 || h.NewStart != 2 || h.NewLines != 3 {
		t.Fatalf("hunk %+v", h)
	}
}

func TestContextLinesIncluded(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "1\n2\n3\n")
	writeFile(t, ws, "b.txt", "1\nX\n3\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{PathA: "a.txt", PathB: "b.txt", Context: 1})
	if len(out.Hunks) != 1 {
		t.Fatalf("got %+v", out.Hunks)
	}
	got := strings.Join(out.Hunks[0].Lines, "|")
	if got != " 1|-2|+X| 3" {
		t.Fatalf("got %q", got)
	}
}

func TestNearbyChangesMerge(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "a\nb\nc\nd\ne\nf\n")
	writeFile(t, ws, "b.txt", "a\nB\nc\nD\ne\nf\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{PathA: "a.txt", PathB: "b.txt", Context: 3})
	if len(out.Hunks) != 1 {
		t.Fatalf("expected one merged hunk, got %+v", out.Hunks)
	}
}

func TestFarChangesSeparate(t *testing.T) {
	ws := t.TempDir()
	var a, b strings.Builder
	for i := 0; i < 20; i++ {
		line := "line\n"
		if i == 1 {
			line = "one\n"
		}
		if i == 18 {
			line = "two\n"
		}
		a.WriteString("line\n")
		b.WriteString(line)
	}
	writeFile(t, ws, "a.txt", a.String())
	writeFile(t, ws, "b.txt", b.String())
	root := openRoot(t, ws)
	out := run(t, root, Input{PathA: "a.txt", PathB: "b.txt"})
	if len(out.Hunks) != 2 {
		t.Fatalf("expected two hunks, got %d", len(out.Hunks))
	}
}

// A trailing newline alone does not change the line content.
func TestTrailingNewlineIgnored(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "a\nb\n")
	writeFile(t, ws, "b.txt", "a\nb")
	root := openRoot(t, ws)
	out := run(t, root, Input{PathA: "a.txt", PathB: "b.txt"})
	if !out.Identical {
		t.Fatalf("got %+v", out)
	}
}

// CRLF is kept in the line text, so a CRLF file differs from an LF file.
func TestCRLFDiffers(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "a\r\nb\r\n")
	writeFile(t, ws, "b.txt", "a\nb\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{PathA: "a.txt", PathB: "b.txt"})
	if out.Identical || out.LinesRemoved != 2 || out.LinesAdded != 2 {
		t.Fatalf("got %+v", out)
	}
}

func TestBinaryAutoSummary(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.bin", "ab\x00cd")
	writeFile(t, ws, "b.bin", "ab\x00ce")
	root := openRoot(t, ws)
	out := run(t, root, Input{PathA: "a.bin", PathB: "b.bin"})
	if out.Mode != ModeBinary || out.Identical || len(out.Hunks) != 0 {
		t.Fatalf("got %+v", out)
	}
	if out.FileSizeA != 5 || out.FileSizeB != 5 {
		t.Fatalf("sizes %d %d", out.FileSizeA, out.FileSizeB)
	}
}

func TestBinaryForcedOnText(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "same")
	writeFile(t, ws, "b.txt", "other")
	root := openRoot(t, ws)
	out := run(t, root, Input{PathA: "a.txt", PathB: "b.txt", Mode: ModeBinary})
	if out.Mode != ModeBinary || out.Identical || len(out.Hunks) != 0 {
		t.Fatalf("got %+v", out)
	}
}

func TestTextModeOnBinary(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.bin", "a\nb\n")
	writeFile(t, ws, "b.bin", "a\nc\n")
	root := openRoot(t, ws)
	out := run(t, root, Input{PathA: "a.bin", PathB: "b.bin", Mode: ModeText})
	if out.Mode != ModeText || out.Identical {
		t.Fatalf("got %+v", out)
	}
}

func TestComplexityLimit(t *testing.T) {
	ws := t.TempDir()
	var a, b strings.Builder
	for i := 0; i < 1100; i++ {
		a.WriteString("a\n")
		b.WriteString("b\n")
	}
	writeFile(t, ws, "a.txt", a.String())
	writeFile(t, ws, "b.txt", b.String())
	root := openRoot(t, ws)
	out := run(t, root, Input{PathA: "a.txt", PathB: "b.txt"})
	if out.Identical || !out.Truncated || out.TruncationReason != "complexity_limit" {
		t.Fatalf("got %+v", out)
	}
	if len(out.Hunks) != 0 {
		t.Fatalf("hunks present: %d", len(out.Hunks))
	}
}

func TestOutputBudgetTruncates(t *testing.T) {
	ws := t.TempDir()
	var a, b strings.Builder
	for i := 0; i < 60; i++ {
		a.WriteString("line\n")
		if i%5 == 0 {
			b.WriteString("changed\n")
		} else {
			b.WriteString("line\n")
		}
	}
	writeFile(t, ws, "a.txt", a.String())
	writeFile(t, ws, "b.txt", b.String())
	root := openRoot(t, ws)
	full := run(t, root, Input{PathA: "a.txt", PathB: "b.txt", Context: 1})
	if len(full.Hunks) < 2 {
		t.Fatalf("expected several hunks, got %d", len(full.Hunks))
	}
	small := run(t, root, Input{PathA: "a.txt", PathB: "b.txt", Context: 1, MaxOutputBytes: 400})
	if !small.Truncated || small.TruncationReason != "max_output_bytes" {
		t.Fatalf("got %+v", small)
	}
	if len(small.Hunks) >= len(full.Hunks) {
		t.Fatalf("no hunks dropped: %d of %d", len(small.Hunks), len(full.Hunks))
	}
}

func TestLargeInputRejected(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "big.txt", strings.Repeat("x", maxInputBytes+1))
	writeFile(t, ws, "a.txt", "x\n")
	root := openRoot(t, ws)
	wantErr(t, root, Input{PathA: "big.txt", PathB: "a.txt"}, errs.CodeResourceLimit)
}

func TestMissingFile(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "x\n")
	root := openRoot(t, ws)
	wantErr(t, root, Input{PathA: "a.txt", PathB: "nope.txt"}, errs.CodeNotFound)
}

func TestDirectoryRejected(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "x\n")
	if err := os.MkdirAll(filepath.Join(ws, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, ws)
	wantErr(t, root, Input{PathA: "a.txt", PathB: "sub"}, errs.CodeNotFile)
}

func TestMissingPathsAndInvalidMode(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "x\n")
	root := openRoot(t, ws)
	wantErr(t, root, Input{PathA: "a.txt"}, errs.CodeInvalidInput)
	wantErr(t, root, Input{PathA: "a.txt", PathB: "a.txt", Mode: "words"}, errs.CodeInvalidInput)
}

func TestEscapeRejected(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "x\n")
	root := openRoot(t, ws)
	wantErr(t, root, Input{PathA: "a.txt", PathB: "../x"}, errs.CodePathOutsideWorkspace)
}

func TestLimitsValidated(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "x\n")
	root := openRoot(t, ws)
	wantErr(t, root, Input{PathA: "a.txt", PathB: "a.txt", Context: HardMaxContext + 1}, errs.CodeInvalidInput)
	wantErr(t, root, Input{PathA: "a.txt", PathB: "a.txt", MaxOutputBytes: HardMaxOutput + 1}, errs.CodeInvalidInput)
}

func TestCancelledContext(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, "a.txt", "x\n")
	root := openRoot(t, ws)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewOperation(root).Run(ctx, Input{PathA: "a.txt", PathB: "a.txt"}); err == nil {
		t.Fatal("expected cancellation error")
	}
}
