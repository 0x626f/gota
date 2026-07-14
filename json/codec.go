// Package json wraps Sonic JSON and marshals values with two-space
// indentation for human-readable output.
package json

import "github.com/bytedance/sonic"

func Marshall(v interface{}) ([]byte, error) {
	return sonic.MarshalIndent(v, "", "  ")
}

func Unmarshal(data []byte, v any) error {
	return sonic.Unmarshal(data, v)
}
