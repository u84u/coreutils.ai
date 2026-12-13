package file

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

func newWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel string, data []byte) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("empty.txt", nil)
	write("hello.txt", []byte("hello world\n"))
	write("utf8.txt", []byte("héllo, 世界\n"))
	write("bytes.bin", []byte("abc\x00def"))
	write("bad.txt", []byte{0xff, 0xfe, 'a', 'b'})
	write("png.png", append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...))
	write("long.txt", []byte(strings.Repeat("é", 8192)))
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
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

func TestClassifyEmptyFileAsText(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Path: "empty.txt"})
	if out.Classification != ClassText || out.Reason != "empty" {
		t.Fatalf("got %s/%s, want text/empty", out.Classification, out.Reason)
	}
	if out.SampledBytes != 0 || !out.SampleComplete {
		t.Fatalf("got sampled=%d complete=%v", out.SampledBytes, out.SampleComplete)
	}
	if out.FileSize == nil || *out.FileSize != 0 {
		t.Fatalf("file size: %v", out.FileSize)
	}
}

func TestClassifyUTF8Text(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	for _, p := range []string{"hello.txt", "utf8.txt"} {
		out := run(t, root, Input{Path: p})
		if out.Classification != ClassText || out.Reason != "valid_utf8" {
			t.Fatalf("%s: got %s/%s", p, out.Classification, out.Reason)
		}
		if !out.SampleComplete {
			t.Fatalf("%s: expected complete sample", p)
		}
	}
}

func TestClassifyNulByteAsBinary(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Path: "bytes.bin"})
	if out.Classification != ClassBinary || out.Reason != "nul_byte" {
		t.Fatalf("got %s/%s, want binary/nul_byte", out.Classification, out.Reason)
	}
}

func TestClassifyMalformedUTF8AsUnknown(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Path: "bad.txt"})
	if out.Classification != ClassUnknown || out.Reason != "invalid_utf8" {
		t.Fatalf("got %s/%s, want unknown/invalid_utf8", out.Classification, out.Reason)
	}
}

// A sample that cuts a multi-byte rune must not change the classification.
func TestSampleCutInsideRuneStaysText(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Path: "long.txt", SampleBytes: 3})
	if out.SampledBytes != 3 || out.SampleComplete {
		t.Fatalf("got sampled=%d complete=%v", out.SampledBytes, out.SampleComplete)
	}
	if out.Classification != ClassText {
		t.Fatalf("got %s/%s, want text", out.Classification, out.Reason)
	}
}

func TestSampleExactFileSizeIsComplete(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	size := int64(len("hello world\n"))
	out := run(t, root, Input{Path: "hello.txt", SampleBytes: int(size)})
	if !out.SampleComplete || out.SampledBytes != int(size) {
		t.Fatalf("got complete=%v sampled=%d", out.SampleComplete, out.SampledBytes)
	}
}

func TestSampleBytesDefaultAndLimit(t *testing.T) {
	ws := newWorkspace(t)
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "long.txt"})
	if out.SampledBytes != DefaultSampleBytes || out.SampleComplete {
		t.Fatalf("got sampled=%d complete=%v", out.SampledBytes, out.SampleComplete)
	}
	if out.Classification != ClassText {
		t.Fatalf("got %s/%s", out.Classification, out.Reason)
	}
}

func TestSampleBytesRejectsNegativeAndTooLarge(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	wantErr(t, root, Input{Path: "hello.txt", SampleBytes: -1}, errs.CodeInvalidInput)
	wantErr(t, root, Input{Path: "hello.txt", SampleBytes: HardSampleBytes + 1}, errs.CodeInvalidInput)
}

func TestClassifyDirectoryAsSpecial(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Path: "sub"})
	if out.Classification != ClassSpecial || out.SpecialType != SpecialDirectory {
		t.Fatalf("got %s/%s, want special/directory", out.Classification, out.SpecialType)
	}
	if out.FileSize != nil {
		t.Fatalf("directory reported size %d", *out.FileSize)
	}
}

func TestDetectFormatPNG(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Path: "png.png", DetectFormat: true})
	if out.Classification != ClassBinary {
		t.Fatalf("classification: %s", out.Classification)
	}
	if out.Format != "png" || out.MIMEType != "image/png" {
		t.Fatalf("got %q/%q", out.Format, out.MIMEType)
	}
}

func TestDetectFormatOffByDefault(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Path: "png.png"})
	if out.Format != "" || out.MIMEType != "" {
		t.Fatalf("got %q/%q without detect_format", out.Format, out.MIMEType)
	}
}

func TestDetectFormatUnknownText(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Path: "hello.txt", DetectFormat: true})
	if out.Format != "" || out.MIMEType != "" {
		t.Fatalf("text got format %q/%q", out.Format, out.MIMEType)
	}
}

func TestDetectFormatShortSample(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	out := run(t, root, Input{Path: "png.png", DetectFormat: true, SampleBytes: 4})
	if out.Format != "" {
		t.Fatalf("short sample matched format %q", out.Format)
	}
}

func TestMissingPath(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	wantErr(t, root, Input{Path: "nope.txt"}, errs.CodeNotFound)
}

func TestEmptyPathRejected(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	wantErr(t, root, Input{}, errs.CodeInvalidInput)
}

func TestPathOutsideWorkspaceRejected(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	wantErr(t, root, Input{Path: "../escape.txt"}, errs.CodePathOutsideWorkspace)
}

func TestSymlinkToTextFileIsFollowed(t *testing.T) {
	ws := newWorkspace(t)
	if err := os.Symlink("hello.txt", filepath.Join(ws, "link.txt")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "link.txt"})
	if out.Classification != ClassText {
		t.Fatalf("got %s/%s", out.Classification, out.Reason)
	}
}

func TestCancelledContext(t *testing.T) {
	root := openRoot(t, newWorkspace(t))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewOperation(root).Run(ctx, Input{Path: "hello.txt"}); err == nil {
		t.Fatal("expected cancellation error")
	}
}

// A large binary file is classified from the first sample only.
func TestLargeBinaryFileSampled(t *testing.T) {
	ws := t.TempDir()
	data := make([]byte, 1<<20)
	for i := range data {
		data[i] = byte(i % 251)
	}
	data[0] = 0
	if err := os.WriteFile(filepath.Join(ws, "big.bin"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	root := openRoot(t, ws)
	out := run(t, root, Input{Path: "big.bin"})
	if out.Classification != ClassBinary || out.SampleComplete {
		t.Fatalf("got %s complete=%v", out.Classification, out.SampleComplete)
	}
	if out.FileSize == nil || *out.FileSize != int64(len(data)) {
		t.Fatalf("file size: %v", out.FileSize)
	}
}
