package w

import (
	"testing"
)

// The last test skipped, and then TestMain panics: the trace follows a SKIP
// frame instead of a PASS frame.
func TestMain(m *testing.M) {
	m.Run()
	panic("boom after a skip")
}

func TestS(t *testing.T) {
	t.Skip("not here")
}
