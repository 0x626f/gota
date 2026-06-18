package gota

func AsArray[T any](items ...T) []T {
	return items
}

func Keys[K comparable, V any](m map[K]V) (result []K) {
	result = make([]K, 0, len(m))

	for key, _ := range m {
		result = append(result, key)
	}

	return
}

func Values[K comparable, V any](m map[K]V) (array []V) {
	array = make([]V, 0, len(m))

	for _, value := range m {
		array = append(array, value)
	}

	return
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
