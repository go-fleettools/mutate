package main

import (
	"strings"
	"testing"
	"time"
)

// A -v run of a test that LOGS a child `go test` run (any tool that drives go
// test: mutsweep itself, gotest, prwait...). The child's `--- FAIL:` line is
// indented by t.Log, but readText matches `--- FAIL:` after TrimLeft, so it
// names a test "TestChild" that failed. The parent's mutant then panics in a
// goroutine it started (no tRunner.func1 frame). No test of THIS package
// asserted anything: the red is the panic alone.
const loggedChildFailThenGoroutinePanic = `=== RUN   TestRunner
    runner_test.go:20: child output:
        --- FAIL: TestChild (0.00s)
            child_test.go:3: bad
panic: send on closed channel

goroutine 9 [running]:
x.worker()
	/x/w.go:17 +0x1c
created by x.TestRunner in goroutine 8
	/x/runner_test.go:52 +0x24
FAIL	x	0.2s
FAIL
`

func TestReviewLoggedChildFailThenGoroutinePanicIsNotACatch(t *testing.T) {
	if v, _ := classify([]byte(loggedChildFailThenGoroutinePanic), false); v != caughtByPanic {
		t.Errorf("a panic after a LOGGED child FAIL block read as %q, want %q", v, caughtByPanic)
	}
}

// Cost: testOwnsPanic runs on every column-0 `panic:` line, before the cheap
// failed() check, and scans to the end of the output when no goroutine header
// follows: quadratic in the number of such lines.
func TestReviewReadTextIsNotQuadraticInPanicLines(t *testing.T) {
	const n = 40000
	out := []byte(strings.Repeat("panic: x\n", n))
	start := time.Now()
	readText(out)
	readTextTime := time.Since(start)
	start = time.Now()
	classify(out, false)
	classifyTime := time.Since(start)
	t.Logf("n=%d readText %v, classify %v", n, readTextTime, classifyTime)
	if readTextTime > 500*time.Millisecond {
		t.Errorf("readText of %d column-0 panic lines took %v", n, readTextTime)
	}
}
