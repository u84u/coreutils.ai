package traversal

import (
	"context"
	"io"
	"strings"
	"testing"

	errs "github.com/u84u/coreutils.ai/internal/errors"
)

func TestLineReaderBasic(t *testing.T) {
	data := "hello\nworld\nfoo\n"
	lr := NewLineReader(strings.NewReader(data), 0)
	ctx := context.Background()

	lines := []string{}
	for {
		line, err := lr.NextLine(ctx)
		if err != nil {
			break
		}
		lines = append(lines, string(line))
	}
	if _, err := lr.NextLine(ctx); err != io.EOF {
		t.Fatalf("expected EOF, got %v", err)
	}

	want := []string{"hello", "world", "foo"}
	if len(lines) != len(want) {
		t.Fatalf("got %v, want %v", lines, want)
	}
	for i := range lines {
		if lines[i] != want[i] {
			t.Fatalf("got %v, want %v", lines, want)
		}
	}
}

func TestLineReaderCRLF(t *testing.T) {
	data := "hello\r\nworld\r\nfoo\r\n"
	lr := NewLineReader(strings.NewReader(data), 0)
	ctx := context.Background()

	lines := []string{}
	for {
		line, err := lr.NextLine(ctx)
		if err != nil {
			break
		}
		lines = append(lines, string(line))
	}

	want := []string{"hello", "world", "foo"}
	if len(lines) != len(want) {
		t.Fatalf("got %v, want %v", lines, want)
	}
	for i := range lines {
		if lines[i] != want[i] {
			t.Fatalf("got %v, want %v", lines, want)
		}
	}
}

func TestLineReaderUnterminated(t *testing.T) {
	data := "hello\nworld"
	lr := NewLineReader(strings.NewReader(data), 0)
	ctx := context.Background()

	lines := []string{}
	for {
		line, err := lr.NextLine(ctx)
		if err != nil {
			break
		}
		lines = append(lines, string(line))
	}

	want := []string{"hello", "world"}
	if len(lines) != len(want) {
		t.Fatalf("got %v, want %v", lines, want)
	}
}

func TestLineReaderEmpty(t *testing.T) {
	lr := NewLineReader(strings.NewReader(""), 0)
	ctx := context.Background()

	_, err := lr.NextLine(ctx)
	if err != io.EOF {
		t.Fatalf("expected EOF for empty input, got %v", err)
	}
}

func TestLineReaderMaxLine(t *testing.T) {
	data := "short\nthisisaverylinethatexceedsthemaxlimit\nshort\n"
	lr := NewLineReader(strings.NewReader(data), 10)
	ctx := context.Background()

	// First line "short" (5 bytes) - OK
	line, err := lr.NextLine(ctx)
	if err != nil {
		t.Fatalf("unexpected error on first line: %v", err)
	}
	if string(line) != "short" {
		t.Fatalf("got %q, want %q", line, "short")
	}

	// Second line exceeds max - SCAN_LIMIT
	_, err = lr.NextLine(ctx)
	if err == nil {
		t.Fatal("expected SCAN_LIMIT error for oversize line")
	}
	if !errs.IsCode(err, errs.CodeScanLimit) {
		t.Fatalf("expected SCAN_LIMIT, got %v", err)
	}
}

func TestLineReaderMaxLineExact(t *testing.T) {
	// Line exactly at maxLine (10 bytes) + terminator should be OK.
	data := "0123456789\n"
	lr := NewLineReader(strings.NewReader(data), 10)
	ctx := context.Background()

	line, err := lr.NextLine(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(line) != "0123456789" {
		t.Fatalf("got %q, want %q", line, "0123456789")
	}
}

func TestLineReaderContextCancellation(t *testing.T) {
	lr := NewLineReader(strings.NewReader("hello\nworld\n"), 0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := lr.NextLine(ctx)
	if err == nil {
		t.Fatal("expected context cancellation error")
	}
}

func TestLineReaderConsecutiveNewlines(t *testing.T) {
	data := "\n\nhello\n\n"
	lr := NewLineReader(strings.NewReader(data), 0)
	ctx := context.Background()

	lines := []string{}
	for {
		line, err := lr.NextLine(ctx)
		if err != nil {
			break
		}
		lines = append(lines, string(line))
	}

	want := []string{"", "", "hello", ""}
	if len(lines) != len(want) {
		t.Fatalf("got %v, want %v", lines, want)
	}
	for i := range lines {
		if lines[i] != want[i] {
			t.Fatalf("got %v, want %v", lines, want)
		}
	}
}

func TestLineReaderDoesNotUseBuffer(t *testing.T) {
	// Verify the reader works with data larger than the internal buffer.
	var sb strings.Builder
	for i := 0; i < 100; i++ {
		sb.WriteString(strings.Repeat("x", 100) + "\n")
	}
	data := sb.String()
	lr := NewLineReader(strings.NewReader(data), 0)
	ctx := context.Background()

	count := 0
	for {
		_, err := lr.NextLine(ctx)
		if err != nil {
			break
		}
		count++
	}
	if count != 100 {
		t.Fatalf("expected 100 lines, got %d", count)
	}
}
