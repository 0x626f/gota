package transformer

import (
	"fmt"
	"strings"

	"github.com/0x626f/gota/env"
	codecjson "github.com/0x626f/gota/json"
	"github.com/0x626f/gota/toml"
	"github.com/0x626f/gota/yaml"
)

// Convert decodes data from the input format and encodes it to the output format.
func Convert(data []byte, input Format, output Format) ([]byte, error) {
	return New().Transform(data, input, output)
}

// Decode decodes data into generic Go values.
func Decode(data []byte, format Format) (any, error) {
	var value any
	if err := decoder(format)(data, &value); err != nil {
		return nil, err
	}
	return value, nil
}

// Encode encodes generic Go values into the requested format.
func Encode(value any, format Format) ([]byte, error) {
	return encoder(format)(value)
}

func decoder(format Format) func([]byte, any) error {
	switch normalize(format) {
	case FormatEnv:
		return func(data []byte, value any) error {
			return env.Unmarshal(data, value)
		}
	case FormatJSON:
		return codecjson.Unmarshal
	case FormatTOML:
		return toml.Unmarshal
	case FormatYAML:
		return yaml.Unmarshal
	default:
		return func([]byte, any) error {
			return fmt.Errorf("unsupported input format %q", format)
		}
	}
}

func encoder(format Format) func(any) ([]byte, error) {
	switch normalize(format) {
	case FormatEnv:
		return env.Marshall
	case FormatJSON:
		return codecjson.Marshall
	case FormatTOML:
		return toml.Marshall
	case FormatYAML:
		return yaml.Marshall
	default:
		return func(any) ([]byte, error) {
			return nil, fmt.Errorf("unsupported output format %q", format)
		}
	}
}

func normalize(format Format) Format {
	return Format(strings.ToLower(strings.TrimSpace(string(format))))
}
