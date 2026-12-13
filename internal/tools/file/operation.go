package file

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"syscall"
	"unicode/utf8"

	errs "github.com/u84u/coreutils.ai/internal/errors"
	"github.com/u84u/coreutils.ai/internal/fsroot"
)

// Classification values are a small, stable vocabulary. "unknown" means the
// sample is neither clearly text nor clearly binary, for example invalid
// UTF-8 with no NUL byte.
const (
	ClassText    = "text"
	ClassBinary  = "binary"
	ClassUnknown = "unknown"
	ClassSpecial = "special"

	DefaultSampleBytes = 8192
	HardSampleBytes    = 65536

	// SpecialType values describe why an entry is classified as special.
	SpecialDirectory = "directory"
	SpecialDevice    = "device"
	SpecialSocket    = "socket"
	SpecialFIFO      = "fifo"
	SpecialOther     = "other"
)

// Input is the file tool input. Path is required.
type Input struct {
	RootID       string `json:"root_id,omitempty"`
	Path         string `json:"path"`
	SampleBytes  int    `json:"sample_bytes,omitempty"`
	DetectFormat bool   `json:"detect_format,omitempty"`
}

// Output is the structured classification result. Format and MIME type are
// set only when a magic number identifies them without guessing.
type Output struct {
	Path           string `json:"path"`
	Classification string `json:"classification"`
	Reason         string `json:"reason"`
	SampledBytes   int    `json:"sampled_bytes"`

	// SampleComplete is true when the whole file fits in the sample, so the
	// classification covers the entire content.
	SampleComplete bool   `json:"sample_complete"`
	FileSize       *int64 `json:"file_size,omitempty"`
	SpecialType    string `json:"special_type,omitempty"`
	Format         string `json:"format,omitempty"`
	MIMEType       string `json:"mime_type,omitempty"`
}

type Operation struct {
	root *fsroot.Root
}

func NewOperation(root *fsroot.Root) *Operation {
	return &Operation{root: root}
}

func (op *Operation) Run(ctx context.Context, in Input) (*Output, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if in.Path == "" {
		return nil, errs.New(errs.CodeInvalidInput, "path is required")
	}
	vpath, err := fsroot.ValidatePath(in.Path)
	if err != nil {
		return nil, err
	}
	if in.SampleBytes < 0 {
		return nil, errs.New(errs.CodeInvalidInput, "sample_bytes must not be negative")
	}
	sampleBytes := in.SampleBytes
	if sampleBytes == 0 {
		sampleBytes = DefaultSampleBytes
	}
	if sampleBytes > HardSampleBytes {
		return nil, errs.New(errs.CodeInvalidInput, "sample_bytes exceeds hard maximum of 65536")
	}

	// Stat follows in-root symlinks, matching cat. Non-regular entries are
	// reported as special instead of opened, so a FIFO cannot block the call.
	info, err := op.root.Stat(vpath)
	if err != nil {
		return nil, mapFSError(err)
	}
	out := &Output{Path: vpath}
	if !info.Mode().IsRegular() {
		out.Classification = ClassSpecial
		out.Reason = "not_regular_file"
		out.SpecialType = specialType(info.Mode())
		return out, nil
	}
	size := info.Size()
	out.FileSize = &size

	f, err := op.root.Open(vpath)
	if err != nil {
		return nil, mapFSError(err)
	}
	defer f.Close()

	sample, complete, err := readSample(ctx, f, sampleBytes)
	if err != nil {
		return nil, err
	}
	out.SampledBytes = len(sample)
	out.SampleComplete = complete

	out.Classification, out.Reason = classify(sample, complete)
	if in.DetectFormat {
		if format, mime := detectFormat(sample); format != "" {
			out.Format = format
			out.MIMEType = mime
		}
	}
	return out, nil
}

// readSample reads up to limit bytes. complete reports that the file ended
// inside the sample, so no bytes were left unread.
func readSample(ctx context.Context, r io.Reader, limit int) ([]byte, bool, error) {
	buf := make([]byte, 0, limit)
	chunk := make([]byte, 4096)
	for len(buf) < limit {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		want := limit - len(buf)
		if want > len(chunk) {
			want = len(chunk)
		}
		n, err := r.Read(chunk[:want])
		buf = append(buf, chunk[:n]...)
		if err == io.EOF {
			return buf, true, nil
		}
		if err != nil {
			return nil, false, mapFSError(err)
		}
	}
	// The buffer is full. One more read tells us whether the file ended here.
	n, err := r.Read(chunk[:1])
	if n > 0 {
		return buf, false, nil
	}
	if err == io.EOF {
		return buf, true, nil
	}
	if err != nil {
		return nil, false, mapFSError(err)
	}
	return buf, false, nil
}

// classify reports text, binary or unknown. A NUL byte marks binary. Valid
// UTF-8 marks text. A sample cut inside a multi-byte rune is trimmed before
// the UTF-8 check, so the sample limit alone does not make a file unknown.
func classify(sample []byte, complete bool) (string, string) {
	if len(sample) == 0 {
		return ClassText, "empty"
	}
	if bytes.IndexByte(sample, 0) >= 0 {
		return ClassBinary, "nul_byte"
	}
	if utf8.Valid(sample) {
		return ClassText, "valid_utf8"
	}
	if !complete && trailingPartialRune(sample) {
		if utf8.Valid(trimPartialRune(sample)) {
			return ClassText, "valid_utf8"
		}
	}
	return ClassUnknown, "invalid_utf8"
}

// trailingPartialRune reports whether the last bytes form the start of a rune
// that the sample cut short.
func trailingPartialRune(b []byte) bool {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			return !utf8.FullRune(b[i:])
		}
	}
	return false
}

// trimPartialRune removes the incomplete rune at the end of the sample.
func trimPartialRune(b []byte) []byte {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			return b[:i]
		}
	}
	return b
}

// detectFormat matches a small set of magic numbers. Unknown content returns
// empty values rather than a guessed format.
func detectFormat(b []byte) (string, string) {
	type magic struct {
		prefix string
		format string
		mime   string
	}
	for _, m := range []magic{
		{"\x89PNG\r\n\x1a\n", "png", "image/png"},
		{"\xff\xd8\xff", "jpeg", "image/jpeg"},
		{"GIF87a", "gif", "image/gif"},
		{"GIF89a", "gif", "image/gif"},
		{"%PDF-", "pdf", "application/pdf"},
		{"PK\x03\x04", "zip", "application/zip"},
		{"\x1f\x8b", "gzip", "application/gzip"},
		{"\x7fELF", "elf", "application/x-elf"},
		{"\xcf\xfa\xed\xfe", "macho", "application/x-mach-binary"},
		{"\xfe\xed\xfa\xce", "macho", "application/x-mach-binary"},
		{"ID3", "mp3", "audio/mpeg"},
	} {
		if bytes.HasPrefix(b, []byte(m.prefix)) {
			return m.format, m.mime
		}
	}
	if len(b) >= 8 && string(b[4:8]) == "ftyp" {
		return "mp4", "video/mp4"
	}
	return "", ""
}

func specialType(m os.FileMode) string {
	switch {
	case m.IsDir():
		return SpecialDirectory
	case m&os.ModeSocket != 0:
		return SpecialSocket
	case m&os.ModeNamedPipe != 0:
		return SpecialFIFO
	case m&os.ModeDevice != 0:
		return SpecialDevice
	default:
		return SpecialOther
	}
}

func mapFSError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, os.ErrNotExist):
		return errs.Wrap(errs.CodeNotFound, "path not found", err)
	case errors.Is(err, os.ErrPermission):
		return errs.Wrap(errs.CodePermissionDenied, "permission denied", err)
	case errors.Is(err, syscall.ELOOP):
		return errs.Wrap(errs.CodeSymlinkLoop, "symlink loop detected", err)
	default:
		return errs.Wrap(errs.CodeIO, "filesystem operation failed", err)
	}
}
