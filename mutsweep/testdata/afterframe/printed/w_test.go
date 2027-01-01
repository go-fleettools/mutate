package w

import (
	"fmt"
	"testing"
)

// The control: a PASSING test prints a panic and a stack dump while it runs,
// and another test fails by an assertion. Nothing crashed.
func TestPrints(t *testing.T) {
	fmt.Println("panic: the text of a golden file")
	fmt.Println("")
	fmt.Println("goroutine 1 [running]:")
	fmt.Println("main.main()")
}

func TestFails(t *testing.T) {
	t.Error("want 1, got 2")
}
