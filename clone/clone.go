// Package clone copies values at ownership boundaries. Use slices.Clone and
// maps.Clone for flat collections; this package covers what the standard
// library does not.
package clone

// Pointer returns a pointer to a copy of *value, or nil for nil. The copy is
// shallow: pointers, slices and maps inside *value stay shared.
func Pointer[T any](value *T) *T {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
