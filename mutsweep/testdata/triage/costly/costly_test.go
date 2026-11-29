package costly

import "testing"

// Reads the length only: with or without the guard it is the same, so the
// guard survives -- and costs one allocation on the mutant.
func TestNamesOfNothingIsEmpty(t *testing.T) {
	if n := len(Names(map[string]int{})); n != 0 {
		t.Fatalf("%d names", n)
	}
}

func TestNamesAreSorted(t *testing.T) {
	got := Names(map[string]int{"b": 1, "a": 2})
	if len(got) != 2 || got[0] != "a" {
		t.Fatalf("%v", got)
	}
}
