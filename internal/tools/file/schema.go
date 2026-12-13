package file

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// InputSchema builds the JSON Schema for file input, explicit so schema and
// runtime validation agree.
func InputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Input](nil)
	if err != nil {
		panic(err)
	}
	s.Properties["sample_bytes"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["sample_bytes"].Maximum = jsonschema.Ptr(float64(HardSampleBytes))
	return s
}

// OutputSchema builds the JSON Schema for file output.
func OutputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Output](nil)
	if err != nil {
		panic(err)
	}
	s.Properties["classification"].Enum = []any{ClassText, ClassBinary, ClassUnknown, ClassSpecial}
	return s
}

// Tool is the registered file tool definition.
func Tool() *mcp.Tool {
	return &mcp.Tool{
		Name:        "file",
		Description: "Classify a workspace entry as text, binary, unknown, or special from a bounded sample. Optionally identify common binary formats by magic number.",
		InputSchema: InputSchema(), OutputSchema: OutputSchema(),
	}
}
