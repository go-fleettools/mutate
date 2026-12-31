package w

import (
	"testing"
	"time"
)

var runs int

// Run with -count=2: TestA passes once, and on its second run it is still
// running when a goroutine it started panics. The PASS on file for TestA is the
// first run's, and says nothing about the second.
func TestA(t *testing.T) {
	runs++
	if runs < 2 {
		return
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		panic("boom")
	}()
	time.Sleep(2 * time.Second)
}
