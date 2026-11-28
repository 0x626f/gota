package utils

import "testing"

func TestCopyFromPointerCopiesAndKeepsNil(t *testing.T) {
	if CopyFromPointer[int](nil) != nil {
		t.Fatal("nil not preserved")
	}
	value := 7
	copied := CopyFromPointer(&value)
	if copied == &value || *copied != 7 {
		t.Fatal("pointer not copied")
	}
	*copied = 8
	if value != 7 {
		t.Fatal("copy aliases the source")
	}
}
