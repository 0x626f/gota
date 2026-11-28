package graph

import "slices"

// removeFromSlice removes the first occurrence of v from s using swap-with-last
// (O(n) search, O(1) removal, does not preserve order).
func removeFromSlice[T comparable](s []T, v T) []T {
	index := slices.Index(s, v)
	if index < 0 {
		return s
	}
	last := len(s) - 1
	s[index] = s[last]
	clear(s[last:])
	return s[:last]
}

// growTo ensures s has at least index+1 elements, appending zero values as
// needed. Returns the (possibly new) slice.
func growTo[T any](s []T, index int) []T {
	if index >= len(s) {
		return append(s, make([]T, index-len(s)+1)...)
	}
	return s
}

// insertSorted inserts v into a sorted []int slice, maintaining order.
// No-op if v is already present.
func insertSorted(s *[]int, v int) {
	if index, found := slices.BinarySearch(*s, v); !found {
		*s = slices.Insert(*s, index, v)
	}
}

// removeSorted removes v from a sorted []int slice if present.
func removeSorted(slice []int, v int) []int {
	if index, found := slices.BinarySearch(slice, v); found {
		return slices.Delete(slice, index, index+1)
	}
	return slice
}

// searchSorted reports whether v is present in a sorted []int slice.
func searchSorted(slice []int, v int) bool {
	_, found := slices.BinarySearch(slice, v)
	return found
}
