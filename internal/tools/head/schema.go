package head

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// InputSchema builds the JSON Schema for head input.
func InputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Input](nil)
	if err != nil {
		panic(err)
	}
	s.Properties["lines"].Minimum = jsonschema.Ptr(1.0)
	s.Properties["lines"].Maximum = jsonschema.Ptr(float64(HardMaxLines))
	s.Properties["max_bytes"].Minimum = jsonschema.Ptr(1.0)
	s.Properties["max_bytes"].Maximum = jsonschema.Ptr(float64(HardMaxBytes))
	return s
}

// OutputSchema builds the JSON Schema for head output.
func OutputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Output](nil)
	if err != nil {
		panic(err)
	}
	return s
}

// Tool is the registered head tool definition.
func Tool() *mcp.Tool {
	return &mcp.Tool{
		Name:        "head",
		Description: "Return the first lines of a regular UTF-8 text file in the workspace, bounded by line and byte limits.",
		InputSchema: InputSchema(), OutputSchema: OutputSchema(),
	}
}
