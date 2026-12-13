package tail

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// InputSchema builds the JSON Schema for tail input.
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

// OutputSchema builds the JSON Schema for tail output.
func OutputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Output](nil)
	if err != nil {
		panic(err)
	}
	return s
}

// Tool is the registered tail tool definition.
func Tool() *mcp.Tool {
	return &mcp.Tool{
		Name:        "tail",
		Description: "Return the last lines of a regular UTF-8 text file in the workspace, read backwards with bounded memory and bounded by line and byte limits.",
		InputSchema: InputSchema(), OutputSchema: OutputSchema(),
	}
}
