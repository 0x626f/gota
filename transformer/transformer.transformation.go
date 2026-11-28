package transformer

import "fmt"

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
