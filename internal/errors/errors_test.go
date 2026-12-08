package errors

import (
	"errors"
	"testing"
)

// allCodes returns every defined code except CodeUnknown.
func allCodes() []Code {
	return []Code{
		CodeInvalidInput,
		CodeNotFound,
		CodeNotFile,
		CodePermissionDenied,
		CodePathOutsideWorkspace,
		CodeSymlinkNotAllowed,
		CodeSymlinkLoop,
		CodeBinaryFile,
		CodeMalformedEncoding,
		CodeScanLimit,
		CodeResourceLimit,
		CodeUnsupportedFileType,
		CodeIO,
	}
}

func TestCodeStringMappingStable(t *testing.T) {
	expected := map[Code]string{
		CodeInvalidInput:         "INVALID_INPUT",
		CodeNotFound:             "NOT_FOUND",
		CodeNotFile:              "NOT_FILE",
		CodePermissionDenied:     "PERMISSION_DENIED",
		CodePathOutsideWorkspace: "PATH_OUTSIDE_WORKSPACE",
		CodeSymlinkNotAllowed:    "SYMLINK_NOT_ALLOWED",
		CodeSymlinkLoop:          "SYMLINK_LOOP",
		CodeBinaryFile:           "BINARY_FILE",
		CodeMalformedEncoding:    "MALFORMED_ENCODING",
		CodeScanLimit:            "SCAN_LIMIT",
		CodeResourceLimit:        "RESOURCE_LIMIT",
		CodeUnsupportedFileType:  "UNSUPPORTED_FILE_TYPE",
		CodeIO:                   "IO_ERROR",
	}
	for code, want := range expected {
		if got := code.String(); got != want {
			t.Errorf("Code(%d).String() = %q, want %q", code, got, want)
		}
	}
}

func TestCodeStringUnknown(t *testing.T) {
	if got := Code(9999).String(); got != "UNKNOWN" {
		t.Errorf("unknown code String() = %q, want %q", got, "UNKNOWN")
	}
	if got := CodeUnknown.String(); got != "UNKNOWN" {
		t.Errorf("CodeUnknown String() = %q, want %q", got, "UNKNOWN")
	}
}

func TestExternalCodeMappingRoundTrip(t *testing.T) {
	for _, code := range allCodes() {
		external := code.String()
		if external == "UNKNOWN" {
			continue
		}
		got, ok := externalToCode[external]
		if !ok {
			t.Errorf("external code %q missing from reverse map", external)
			continue
		}
		if got != code {
			t.Errorf("reverse map for %q = %d, want %d", external, got, code)
		}
	}
}

func TestErrorError(t *testing.T) {
	e := New(CodeNotFile, "path is not a regular file")
	if e.Error() != "NOT_FILE: path is not a regular file" {
		t.Errorf("Error() = %q", e.Error())
	}

	wrapped := Wrap(CodeIO, "read failed", errors.New("underlying"))
	if wrapped.Error() != "IO_ERROR: read failed: underlying" {
		t.Errorf("wrapped Error() = %q", wrapped.Error())
	}
}

func TestIsCodeTyped(t *testing.T) {
	base := Wrap(CodeNotFound, "missing", errors.New("boom"))
	if !IsCode(base, CodeNotFound) {
		t.Fatal("expected IsCode(CodeNotFound) true")
	}
	if IsCode(base, CodeIO) {
		t.Fatal("expected IsCode(CodeIO) false")
	}
	if IsCode(nil, CodeNotFound) {
		t.Fatal("expected IsCode(nil) false")
	}
}

func TestIsCodeWrappedChain(t *testing.T) {
	inner := New(CodePathOutsideWorkspace, "traversal")
	outer := Wrap(CodeIO, "wrapped", inner)
	if !IsCode(outer, CodePathOutsideWorkspace) {
		t.Fatal("expected IsCode to find CodePathOutsideWorkspace in chain")
	}
	if !IsCode(outer, CodeIO) {
		t.Fatal("expected IsCode to find CodeIO in chain")
	}
	if IsCode(outer, CodeNotFile) {
		t.Fatal("expected IsCode(CodeNotFile) false")
	}
}

func TestErrorsIsAndAs(t *testing.T) {
	inner := New(CodeNotFile, "not a file")
	outer := Wrap(CodeIO, "read failed", inner)

	var target *Error
	if !errors.As(outer, &target) {
		t.Fatal("expected errors.As to find *Error")
	}
	if target.Code != CodeIO {
		t.Errorf("errors.As found code %v, want %v", target.Code, CodeIO)
	}

	if !errors.Is(outer, inner) {
		t.Fatal("expected errors.Is(outer, inner) true")
	}
	if errors.Is(outer, New(CodeNotFile, "x")) {
		t.Fatal("expected errors.Is(outer, different *Error) false")
	}
}

func TestExternalCode(t *testing.T) {
	if got := ExternalCode(New(CodeNotFile, "x")); got != "NOT_FILE" {
		t.Errorf("ExternalCode = %q, want %q", got, "NOT_FILE")
	}
	if got := ExternalCode(errors.New("plain")); got != "" {
		t.Errorf("ExternalCode(plain) = %q, want %q", got, "")
	}
	if got := ExternalCode(nil); got != "" {
		t.Errorf("ExternalCode(nil) = %q, want %q", got, "")
	}
}

func TestIsExternalCode(t *testing.T) {
	if !IsExternalCode(New(CodeScanLimit, "x"), "SCAN_LIMIT") {
		t.Fatal("expected IsExternalCode(SCAN_LIMIT) true")
	}
	if IsExternalCode(New(CodeScanLimit, "x"), "SCANLIMIT") {
		t.Fatal("expected IsExternalCode(SCANLIMIT) false")
	}
	if IsExternalCode(errors.New("plain"), "SCAN_LIMIT") {
		t.Fatal("expected IsExternalCode(plain) false")
	}
}
