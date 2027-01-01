package w

import (
	"testing"
)

// Every test passed, and then TestMain panics: the trace follows TestZ's frame.
func TestMain(m *testing.M) {
	m.Run()
	panic("boom after the last test")
}

func TestZ(t *testing.T) {}
