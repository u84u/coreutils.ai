package grep

import (
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	HardMaxMatches  = 10000
	HardMaxOutput   = 1048576
	DefaultMaxLines = 1000000
)

// Input is the grep tool input.
type Input struct {
	RootID          string   `json:"root_id,omitempty"`
	Pattern         string   `json:"pattern"`
	Path            string   `json:"path,omitempty"`
	FixedString     bool     `json:"fixed_string,omitempty"`
	CaseInsensitive bool     `json:"case_insensitive,omitempty"`
	Recursive       bool     `json:"recursive,omitempty"`
	All             bool     `json:"all,omitempty"`
	Include         []string `json:"include,omitempty"`
	Exclude         []string `json:"exclude,omitempty"`
	MaxMatches      int      `json:"max_matches,omitempty"`
	MaxOutputBytes  int      `json:"max_output_bytes,omitempty"`
}

// Match is a single grep match result.
type Match struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// Output is the structured grep result.
type Output struct {
	Path             string  `json:"path"`
	Matches          []Match `json:"matches"`
	TotalMatches     int     `json:"total_matches"`
	FilesSearched    int     `json:"files_searched"`
	Truncated        bool    `json:"truncated"`
	TruncationReason string  `json:"truncation_reason,omitempty"`
}

// InputSchema builds the JSON Schema for grep input.
func InputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Input](nil)
	if err != nil {
		panic(err)
	}
	s.Properties["pattern"].MinLength = jsonschema.Ptr(1)
	s.Properties["max_matches"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["max_matches"].Maximum = jsonschema.Ptr(float64(HardMaxMatches))
	s.Properties["max_output_bytes"].Minimum = jsonschema.Ptr(0.0)
	s.Properties["max_output_bytes"].Maximum = jsonschema.Ptr(float64(HardMaxOutput))
	return s
}

// OutputSchema builds the JSON Schema for grep output.
func OutputSchema() *jsonschema.Schema {
	s, err := jsonschema.For[Output](nil)
	if err != nil {
		panic(err)
	}
	return s
}

// Tool is the registered grep tool definition.
func Tool() *mcp.Tool {
	return &mcp.Tool{
		Name:         "grep",
		Description:  "Search for a pattern in files within the workspace. Returns matching lines with path, line number, and text.",
		InputSchema:  InputSchema(),
		OutputSchema: OutputSchema(),
	}
}
