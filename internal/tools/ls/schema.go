package ls

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// InputSchema builds the JSON Schema for ls input, explicit so schema and
// runtime validation agree. Unknown fields are rejected because struct
// inference disallows additionalProperties.
func InputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Input](nil)
	if err != nil {
		panic(err)
	}
	s.Properties["max_entries"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["max_entries"].Maximum = jsonschema.Ptr(float64(HardMaxEntries))
	s.Properties["max_depth"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["max_depth"].Maximum = jsonschema.Ptr(float64(HardMaxDepth))
	s.Properties["max_output_bytes"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["max_output_bytes"].Maximum = jsonschema.Ptr(float64(HardMaxOutputBytes))
	s.Properties["sort"].Enum = []any{"name", "size", "modified"}
	return s
}

// OutputSchema builds the JSON Schema for ls output.
func OutputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Output](nil)
	if err != nil {
		panic(err)
	}
	return s
}

// Tool is the registered ls tool definition.
func Tool() *mcp.Tool {
	return &mcp.Tool{
		Name:         "ls",
		Description:  "List directory entries within the workspace.",
		InputSchema:  InputSchema(),
		OutputSchema: OutputSchema(),
	}
}
