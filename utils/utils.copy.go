// Package utils holds small generic helpers that the standard library does
// not provide.
package utils

// CopyFromPointer returns a pointer to a copy of *value, or nil for nil. The
// copy is shallow: pointers, slices and maps inside *value stay shared. Use
// slices.Clone and maps.Clone for flat collections.
func CopyFromPointer[T any](value *T) *T {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
