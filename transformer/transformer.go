// Package transformer converts structured data between supported encodings and
// applies caller-provided transformations to the decoded value.
package transformer

// New creates a Transformer with optional transforms.
func New(transforms ...Transformation) *Transformer {
	return &Transformer{transforms: append([]Transformation(nil), transforms...)}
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
