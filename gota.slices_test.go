package gota

import (
	"slices"
	"testing"
)

func TestAsArray(t *testing.T) {
	got := AsArray("a", "b", "c")
	want := []string{"a", "b", "c"}

	if !slices.Equal(got, want) {
		t.Fatalf("AsArray() = %v, want %v", got, want)
	}
}

func TestAsArray_Empty(t *testing.T) {
	got := AsArray[int]()

	if len(got) != 0 {
		t.Fatalf("AsArray() length = %d, want 0", len(got))
	}
}

func TestKeys(t *testing.T) {
	got := Keys(map[string]int{
		"one": 1,
		"two": 2,
		"six": 6,
	})
	slices.Sort(got)

	want := []string{"one", "six", "two"}
	if !slices.Equal(got, want) {
		t.Fatalf("Keys() = %v, want %v", got, want)
	}
}

func TestKeys_Empty(t *testing.T) {
	got := Keys(map[string]int{})

	if len(got) != 0 {
		t.Fatalf("Keys() length = %d, want 0", len(got))
	}
}

func TestValues(t *testing.T) {
	got := Values(map[string]int{
		"one": 1,
		"two": 2,
		"six": 6,
	})
	slices.Sort(got)

	want := []int{1, 2, 6}
	if !slices.Equal(got, want) {
		t.Fatalf("Values() = %v, want %v", got, want)
	}
}

func TestValues_Empty(t *testing.T) {
	got := Values(map[string]int{})

	if len(got) != 0 {
		t.Fatalf("Values() length = %d, want 0", len(got))
	}
}

func TestTransform(t *testing.T) {
	got := Transform([]int{1, 2, 3}, func(value int) string {
		return string(rune('a' + value - 1))
	})

	want := []string{"a", "b", "c"}
	if !slices.Equal(got, want) {
		t.Fatalf("Transform() = %v, want %v", got, want)
	}
}

func TestTransform_Empty(t *testing.T) {
	got := Transform([]int{}, func(value int) int {
		t.Fatalf("transformer called for empty source with %d", value)
		return value
	})

	if len(got) != 0 {
		t.Fatalf("Transform() length = %d, want 0", len(got))
	}
}

func TestFilter(t *testing.T) {
	got := Filter([]int{1, 2, 3, 4, 5, 6}, func(value int) bool {
		return value%2 == 0
	})

	want := []int{2, 4, 6}
	if !slices.Equal(got, want) {
		t.Fatalf("Filter() = %v, want %v", got, want)
	}
}

func TestFilter_NoMatches(t *testing.T) {
	got := Filter([]int{1, 3, 5}, func(value int) bool {
		return value%2 == 0
	})

	if len(got) != 0 {
		t.Fatalf("Filter() = %v, want empty slice", got)
	}
}
