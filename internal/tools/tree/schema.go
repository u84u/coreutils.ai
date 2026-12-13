package tree

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// InputSchema builds the JSON Schema for tree input.
func InputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Input](nil)
	if err != nil {
		panic(err)
	}
	s.Properties["max_depth"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["max_depth"].Maximum = jsonschema.Ptr(float64(HardMaxDepth))
	s.Properties["max_entries"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["max_entries"].Maximum = jsonschema.Ptr(float64(HardMaxEntries))
	s.Properties["max_output_bytes"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["max_output_bytes"].Maximum = jsonschema.Ptr(float64(HardMaxOutputBytes))
	return s
}

// OutputSchema builds the JSON Schema for tree output.
func OutputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Output](nil)
	if err != nil {
		panic(err)
	}
	return s
}

// Tool is the registered tree tool definition.
func Tool() *mcp.Tool {
	return &mcp.Tool{
		Name:        "tree",
		Description: "List a directory hierarchy in the workspace as structured entries with path, name, type, and depth. Recursion, entry count, and output size are bounded.",
		InputSchema: InputSchema(), OutputSchema: OutputSchema(),
	}
}
