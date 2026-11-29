package free

import "testing"

func TestSumOfNothingIsZero(t *testing.T) {
	if Sum(nil) != 0 {
		t.Fatal("not zero")
	}
}

func TestSum(t *testing.T) {
	if Sum(map[string]int{"a": 1, "b": 2}) != 3 {
		t.Fatal("wrong sum")
	}
}
