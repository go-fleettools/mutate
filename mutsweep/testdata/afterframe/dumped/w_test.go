package w

import (
	"fmt"
	"testing"
	"time"
)

// The control: a test prints an indented dump after TestA's PASS frame, nothing
// crashes, and TestC asserts.
func TestA(t *testing.T) {
	t.Parallel()
	time.Sleep(20 * time.Millisecond)
}

func TestB(t *testing.T) {
	t.Parallel()
	time.Sleep(200 * time.Millisecond)
	fmt.Print("  panic: recovered earlier\n\n  goroutine 1 [running]:\n  w.f()\n")
}

func TestC(t *testing.T) {
	t.Error("wrong")
}
