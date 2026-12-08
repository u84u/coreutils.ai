package errors

import (
	"errors"
	"fmt"
)

// Code is a typed, machine-readable error code. The numeric iota value is an
// internal detail and is never emitted on the MCP wire.
type Code uint16

const (
	CodeUnknown Code = iota
	CodeInvalidInput
	CodeNotFound
	CodeNotFile
	CodePermissionDenied
	CodePathOutsideWorkspace
	CodeSymlinkNotAllowed
	CodeSymlinkLoop
	CodeBinaryFile
	CodeMalformedEncoding
	CodeScanLimit
	CodeResourceLimit
	CodeUnsupportedFileType
	CodeIO
)

// mcpCode maps internal codes to stable external MCP string identifiers.
var mcpCode = map[Code]string{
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

// externalToCode is the reverse mapping from external MCP strings to codes.
var externalToCode = map[string]Code{}

func init() {
	for c, s := range mcpCode {
		externalToCode[s] = c
	}
}

// String returns the stable external MCP error code for c. Unknown codes
// resolve to "UNKNOWN" rather than leaking the numeric iota value.
func (c Code) String() string {
	if s, ok := mcpCode[c]; ok {
		return s
	}
	return "UNKNOWN"
}

// MCPCode returns the stable external MCP error code for c.
func (c Code) MCPCode() string {
	return c.String()
}

// Error is a machine-readable, coded error used by tools and the server.
type Error struct {
	Code    Code
	Message string
	Err     error
}

// New creates a coded error without an underlying cause.
func New(code Code, message string) *Error {
	return &Error{Code: code, Message: message}
}

// Wrap creates a coded error with an underlying cause.
func Wrap(code Code, message string, err error) *Error {
	return &Error{Code: code, Message: message, Err: err}
}

func (e *Error) Error() string {
	code := e.Code.String()
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", code, e.Message, e.Err)
	}
	return fmt.Sprintf("%s: %s", code, e.Message)
}

// Unwrap returns the underlying cause, if any.
func (e *Error) Unwrap() error { return e.Err }

// IsCode reports whether err (or any wrapped cause) carries the given typed
// code. It supports errors.Is and errors.As inspection.
func IsCode(err error, code Code) bool {
	if err == nil {
		return false
	}
	var e *Error
	if !errors.As(err, &e) {
		return false
	}
	for cur := e; cur != nil; cur = unwrapError(cur.Err) {
		if cur.Code == code {
			return true
		}
	}
	return false
}

func unwrapError(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return nil
}

// ExternalCode returns the stable external MCP string for err, or "" if err is
// not a coded error.
func ExternalCode(err error) string {
	if err == nil {
		return ""
	}
	var e *Error
	if !errors.As(err, &e) {
		return ""
	}
	return e.Code.String()
}

// IsExternalCode reports whether err (or any wrapped cause) carries the given
// external MCP string code.
func IsExternalCode(err error, externalCode string) bool {
	if err == nil {
		return false
	}
	code, ok := externalToCode[externalCode]
	if !ok {
		return false
	}
	return IsCode(err, code)
}
