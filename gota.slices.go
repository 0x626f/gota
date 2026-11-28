package gota

import (
	"maps"
	"slices"
)

func AsArray[T any](items ...T) []T {
	return items
}

// Keys returns the keys of m in unspecified order, as a non-nil slice.
//
// Deprecated: use slices.Collect(maps.Keys(m)), or slices.Sorted(maps.Keys(m))
// for a deterministic order.
//
//go:fix inline
func Keys[K comparable, V any](m map[K]V) []K {
	return slices.AppendSeq(make([]K, 0, len(m)), maps.Keys(m))
}

// Values returns the values of m in unspecified order, as a non-nil slice.
//
// Deprecated: use slices.Collect(maps.Values(m)).
//
//go:fix inline
func Values[K comparable, V any](m map[K]V) []V {
	return slices.AppendSeq(make([]V, 0, len(m)), maps.Values(m))
}

func Transform[From any, To any](source []From, transformer func(From) To) (result []To) {
	result = make([]To, 0, len(source))

	for _, value := range source {
		result = append(result, transformer(value))
	}

	return
}

func Filter[T any](source []T, predicate func(T) bool) (result []T) {
	result = make([]T, 0, len(source))

	for _, value := range source {
		if predicate(value) {
			result = append(result, value)
		}
	}

	return
}
