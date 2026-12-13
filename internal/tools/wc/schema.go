package wc

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// InputSchema builds the JSON Schema for wc input.
func InputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Input](nil)
	if err != nil {
		panic(err)
	}
	s.Properties["max_scan_bytes"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["max_scan_bytes"].Maximum = jsonschema.Ptr(float64(HardMaxScanBytes))
	return s
}

// OutputSchema builds the JSON Schema for wc output.
func OutputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Output](nil)
	if err != nil {
		panic(err)
	}
	return s
}

// Tool is the registered wc tool definition.
func Tool() *mcp.Tool {
	return &mcp.Tool{
		Name:        "wc",
		Description: "Count lines, words, bytes, and optionally runes in a regular file in the workspace. Counts are marked incomplete when the scan limit is reached.",
		InputSchema: InputSchema(), OutputSchema: OutputSchema(),
	}
}
