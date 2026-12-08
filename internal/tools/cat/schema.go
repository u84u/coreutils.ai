package cat

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	DefaultMaxLines     = 500
	HardMaxLines        = 5000
	DefaultMaxBytes     = 65536
	HardMaxBytes        = 1048576
	DefaultMaxScanBytes = 8388608
	HardMaxScanBytes    = 67108864
	DefaultStartLine    = 1
	DefaultEncoding     = "utf-8"
)

// Input is the cat tool input.
type Input struct {
	RootID       string `json:"root_id,omitempty"`
	Path         string `json:"path"`
	NumberLines  bool   `json:"number_lines,omitempty"`
	StartLine    int    `json:"start_line,omitempty"`
	MaxLines     int    `json:"max_lines,omitempty"`
	MaxBytes     int    `json:"max_bytes,omitempty"`
	MaxScanBytes int    `json:"max_scan_bytes,omitempty"`
	Encoding     string `json:"encoding,omitempty"`
}

// Output is the structured cat result.
type Output struct {
	Path             string `json:"path"`
	Content          string `json:"content"`
	StartLine        int    `json:"start_line"`
	EndLine          int    `json:"end_line"`
	LinesReturned    int    `json:"lines_returned"`
	BytesReturned    int    `json:"bytes_returned"`
	FileSize         int64  `json:"file_size"`
	Truncated        bool   `json:"truncated"`
	TruncationReason string `json:"truncation_reason,omitempty"`
	NextStartLine    int    `json:"next_start_line"`
}

// InputSchema builds the JSON Schema for cat input.
func InputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Input](nil)
	if err != nil {
		panic(err)
	}
	s.Properties["start_line"].Minimum = jsonschema.Ptr(1.0)
	s.Properties["max_lines"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["max_lines"].Maximum = jsonschema.Ptr(float64(HardMaxLines))
	s.Properties["max_bytes"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["max_bytes"].Maximum = jsonschema.Ptr(float64(HardMaxBytes))
	s.Properties["max_scan_bytes"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["max_scan_bytes"].Maximum = jsonschema.Ptr(float64(HardMaxScanBytes))
	s.Properties["encoding"].Enum = []any{"utf-8"}
	return s
}

// OutputSchema builds the JSON Schema for cat output.
func OutputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Output](nil)
	if err != nil {
		panic(err)
	}
	return s
}

// Tool is the registered cat tool definition.
func Tool() *mcp.Tool {
	return &mcp.Tool{
		Name:         "cat",
		Description:  "Read a file within the workspace and return its content with scan accounting.",
		InputSchema:  InputSchema(),
		OutputSchema: OutputSchema(),
	}
}
