// Package transformer converts structured data between supported encodings and
// applies caller-provided transformations to the decoded value.
package transformer

import "slices"

// New creates a Transformer with optional transforms.
func New(transforms ...Transformation) *Transformer {
	return &Transformer{transforms: slices.Clone(transforms)}
}

// Add appends transforms to the Transformer.
func (transformer *Transformer) Add(transforms ...Transformation) *Transformer {
	transformer.transforms = append(transformer.transforms, transforms...)
	return transformer
}

// Transform decodes data from the input format, applies transforms, and encodes it
// to the output format.
func (transformer *Transformer) Transform(data []byte, input Format, output Format) ([]byte, error) {
	value, err := Decode(data, input)
	if err != nil {
		return nil, err
	}

	value, err = Apply(value, transformer.transforms...)
	if err != nil {
		return nil, err
	}

	return Encode(value, output)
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
