package stat

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// InputSchema builds the JSON Schema for stat input, explicit so schema and
// runtime validation agree. Unknown fields are rejected because struct
// inference disallows additionalProperties.
func InputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Input](nil)
	if err != nil {
		panic(err)
	}
	return s
}

// OutputSchema builds the JSON Schema for stat output.
func OutputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Output](nil)
	if err != nil {
		panic(err)
	}
	return s
}

// Tool is the registered stat tool definition.
func Tool() *mcp.Tool {
	return &mcp.Tool{
		Name:         "stat",
		Description:  "Report metadata for one workspace path without reading its content.",
		InputSchema:  InputSchema(),
		OutputSchema: OutputSchema(),
	}
}
