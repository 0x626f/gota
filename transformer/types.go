package transformer

// Format identifies a supported wire encoding.
type Format string

const (
	FormatEnv  Format = "env"
	FormatJSON Format = "json"
	FormatTOML Format = "toml"
	FormatYAML Format = "yaml"
)

// Transformation mutates or replaces decoded data.
type Transformation func(any) (any, error)

// Payload is a decoded top-level object.
type Payload map[string]any

// Condition validates a transformation value.
type Condition func(any) error

// Transformer decodes input data, applies transformations in order, and encodes
// the result into the requested output format.
type Transformer struct {
	transforms []Transformation
}
