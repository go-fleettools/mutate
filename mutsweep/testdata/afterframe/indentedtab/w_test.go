package w

import (
	"fmt"
	"testing"
	"time"
)

// As `indented`, with a tab and a write to a nil map.
func TestA(t *testing.T) {
	t.Parallel()
	time.Sleep(20 * time.Millisecond)
}

func TestB(t *testing.T) {
	t.Parallel()
	go func() {
		time.Sleep(200 * time.Millisecond)
		fmt.Print("\tstep 1 ")
		var m map[string]int
		m["x"] = 1
	}()
	time.Sleep(2 * time.Second)
}
