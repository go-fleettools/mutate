package w

import (
	"testing"
	"time"
)

// TestP fails with no message and has a subtest that passed. Its goroutine
// panics once every test is over, so the last frame before the trace is the
// PASS of the subtest, nested under its parent's FAIL.
func TestMain(m *testing.M) {
	m.Run()
	time.Sleep(2 * time.Second)
}

func TestP(t *testing.T) {
	t.Run("s", func(t *testing.T) {})
	go func() {
		time.Sleep(200 * time.Millisecond)
		panic("boom")
	}()
	t.Fail()
}
