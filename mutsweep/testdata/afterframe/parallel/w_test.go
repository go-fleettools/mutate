package w

import (
	"testing"
	"time"
)

// TestA passes while TestB is still running: the trace TestB's goroutine writes
// lands after TestA's PASS frame, and is filed under TestA.
func TestA(t *testing.T) {
	t.Parallel()
	time.Sleep(20 * time.Millisecond)
}

func TestB(t *testing.T) {
	t.Parallel()
	go func() {
		time.Sleep(200 * time.Millisecond)
		panic("boom")
	}()
	time.Sleep(2 * time.Second)
}
