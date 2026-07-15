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

// Apply runs transforms in order.
func Apply(value any, transforms ...Transformation) (any, error) {
	var err error
	for _, transform := range transforms {
		if transform == nil {
			continue
		}
		value, err = transform(value)
		if err != nil {
			return nil, err
		}
	}
	return value, nil
}

// Validate returns the first error from non-nil conditions.
func Validate(value any, conditions ...Condition) error {
	for _, condition := range conditions {
		if condition == nil {
			continue
		}
		if err := condition(value); err != nil {
			return err
		}
	}
	return nil
}

// MustInclude validates that a payload includes all required keys.
func MustInclude(keys ...string) Condition {
	return func(value any) error {
		payload, ok := toPayload(value)
		if !ok {
			return fmt.Errorf("expected map[string]any, got %T", value)
		}

		missing := make([]string, 0, len(keys))
		for _, key := range keys {
			if !payload.Has(key) {
				missing = append(missing, key)
			}
		}
		if len(missing) == 0 {
			return nil
		}
		return fmt.Errorf("payload missing required fields: %s", strings.Join(missing, ", "))
	}
}

// MustNotInclude validates that a payload excludes all forbidden keys.
func MustNotInclude(keys ...string) Condition {
	return func(value any) error {
		payload, ok := toPayload(value)
		if !ok {
			return fmt.Errorf("expected map[string]any, got %T", value)
		}

		included := make([]string, 0, len(keys))
		for _, key := range keys {
			if payload.Has(key) {
				included = append(included, key)
			}
		}
		if len(included) == 0 {
			return nil
		}
		return fmt.Errorf("payload includes forbidden fields: %s", strings.Join(included, ", "))
	}
}

// Map applies mapper to the decoded top-level map.
func Map(mapper func(Payload) error, conditions ...Condition) Transformation {
	return func(value any) (any, error) {
		payload, ok := toPayload(value)
		if !ok {
			return nil, fmt.Errorf("expected map[string]any, got %T", value)
		}
		if err := Validate(payload, conditions...); err != nil {
			return nil, err
		}
		if mapper == nil {
			return payload, nil
		}
		if err := mapper(payload); err != nil {
			return nil, err
		}
		return payload, nil
	}
}

// Set sets a top-level map key to value.
func Set(key string, value any, conditions ...Condition) Transformation {
	return Map(func(payload Payload) error {
		if err := Validate(value, conditions...); err != nil {
			return err
		}
		payload.Set(key, value)
		return nil
	})
}

// Rename renames a top-level map key when it exists.
func Rename(from string, to string, conditions ...Condition) Transformation {
	return Map(func(payload Payload) error {
		value, ok := payload.Get(from)
		if !ok {
			return nil
		}
		if err := Validate(value, conditions...); err != nil {
			return err
		}
		payload.Rename(from, to)
		return nil
	})
}

// Delete deletes top-level map keys.
func Delete(keys []string, conditions ...Condition) Transformation {
	return Map(func(payload Payload) error {
		payload.Delete(keys...)
		return nil
	}, conditions...)
}

func toPayload(value any) (Payload, bool) {
	switch payload := value.(type) {
	case Payload:
		return payload, true
	case map[string]any:
		return Payload(payload), true
	default:
		return nil, false
	}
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
