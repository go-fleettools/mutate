package main

import (
	"strings"
	"testing"

	"github.com/go-fleettools/mutate/internal/exitset"
)

func TestR63BMutateCutHidesThePanic(t *testing.T) {
	var full strings.Builder
	full.WriteString("=== RUN   TestA\n")
	filler := strings.Repeat("log line of the suite under test, printed in a loop\n", 30000)
	full.WriteString(filler)
	full.WriteString("panic: boom [recovered]\n\npanic: boom\n\ngoroutine 7 [running]:\nexample.f()\n\t/x/a.go:3 +0x1d\n")
	full.WriteString(filler)
	full.WriteString("FAIL\texample\t0.100s\n")
	if v, _ := classify([]byte(full.String()), false); v != caughtByPanic {
		t.Fatalf("fixture: %q", v)
	}
	c := &exitset.Capped{Head: 1 << 20, Tail: 1 << 20}
	c.Write([]byte(full.String()))
	out := append(c.Bytes(), []byte("mutate: x — caught\n")...)
	if v, _ := classify(out, false); v != caughtByPanic {
		t.Errorf("classify = %q", v)
	}
}
