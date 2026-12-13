package diff

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// InputSchema builds the JSON Schema for diff input.
func InputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Input](nil)
	if err != nil {
		panic(err)
	}
	s.Properties["mode"].Enum = []any{ModeAuto, ModeText, ModeBinary}
	s.Properties["context"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["context"].Maximum = jsonschema.Ptr(float64(HardMaxContext))
	s.Properties["max_output_bytes"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["max_output_bytes"].Maximum = jsonschema.Ptr(float64(HardMaxOutput))
	return s
}

// OutputSchema builds the JSON Schema for diff output.
func OutputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Output](nil)
	if err != nil {
		panic(err)
	}
	return s
}

// Tool is the registered diff tool definition.
func Tool() *mcp.Tool {
	return &mcp.Tool{
		Name:        "diff",
		Description: "Compare two regular files in the workspace and return line changes in hunks. Binary files get a concise summary. Large inputs return an explicit limit instead of a slow diff.",
		InputSchema: InputSchema(), OutputSchema: OutputSchema(),
	}
}
