package w

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// TestB leaves an indented line open, and its crash is written on the end of it:
// the trace lands after TestA's PASS frame with the panic line indented.
func TestA(t *testing.T) {
	t.Parallel()
	time.Sleep(20 * time.Millisecond)
}

func TestB(t *testing.T) {
	t.Parallel()
	go func() {
		time.Sleep(200 * time.Millisecond)
		fmt.Print("  step 1 ")
		var err error
		_ = errors.Unwrap(err)
		_ = err.Error()
	}()
	time.Sleep(2 * time.Second)
}
