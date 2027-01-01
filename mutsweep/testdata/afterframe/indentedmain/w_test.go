package w

import (
	"fmt"
	"testing"
)

// TestMain leaves an indented line open after the tests, then panics on it.
func TestMain(m *testing.M) {
	m.Run()
	fmt.Print("  teardown ")
	panic("boom after the last test")
}

func TestZ(t *testing.T) {}
