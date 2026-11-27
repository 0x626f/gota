package clone

import "testing"

func TestPointerCopiesAndKeepsNil(t *testing.T) {
	if Pointer[int](nil) != nil {
		t.Fatal("nil not preserved")
	}
	value := 7
	copied := Pointer(&value)
	if copied == &value || *copied != 7 {
		t.Fatal("pointer not copied")
	}
	*copied = 8
	if value != 7 {
		t.Fatal("copy aliases the source")
	}
}
