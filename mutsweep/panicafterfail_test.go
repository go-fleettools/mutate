package main

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestNextHeaderIsTheFirstGoroutineHeaderAtOrAfter(t *testing.T) {
	all := []string{"a", "goroutine 1 [running]:", "b", "goroutine 2 [x]:", "c"}
	var tbl []int
	for from, want := range []int{1, 1, 3, 3, 5, 5} {
		if got := nextHeader(all, &tbl, from); got != want {
			t.Errorf("nextHeader(from=%d) = %d, want %d", from, got, want)
		}
	}
	// A line that only starts like a header is not one.
	if got := nextHeader([]string{"goroutine 1 running"}, new([]int), 0); got != 1 {
		t.Errorf("a header without `]:` was taken: %d", got)
	}
}

// Alternating failed tests and header-less panics, then one header at the end:
// the header search must not be repeated per panic line.
func TestReadTextAlternatingFailAndPanicIsLinear(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 20000; i++ {
		b.WriteString("--- FAIL: T" + strconv.Itoa(i) + " (0.00s)\npanic: x\n")
	}
	b.WriteString("goroutine 1 [running]:\nx()\n\t/x.go:1\n")
	start := time.Now()
	readText([]byte(b.String()))
	if d := time.Since(start); d > time.Second {
		t.Errorf("readText took %v", d)
	}
}

// ⛔ A column-0 `panic:` after a finished `--- FAIL:` block is not that test's
// when its trace shows no testing.tRunner.func1 frame. Without -v there is no
// `=== RUN` for the next test, so the panic of code that no test announced (a
// goroutine a later test started) was filed under the last test named: its
// assertion line was discarded and the verdict was `caught by PANIC`, where
// `go test -json` on the same mutant said caught. Reported by the go-vcs session
// (gitproto refs_files.go:94, TestRefsNativeOpensDir).
const failThenGoroutinePanic = `--- FAIL: TestRefsNativeOpensDir (0.00s)
    refs_files_test.go:37: opened a directory as a ref
panic: send on closed channel

goroutine 9 [running]:
x.worker()
	/x/w.go:17 +0x1c
created by x.TestLater in goroutine 8
	/x/w_test.go:52 +0x24
FAIL	x	0.2s
FAIL
`

func TestAnAssertionBeforeAnUnannouncedPanicIsACatch(t *testing.T) {
	if v, _ := classify([]byte(failThenGoroutinePanic), false); v != caught {
		t.Errorf("a failed test followed by a goroutine panic read as %q, want %q", v, caught)
	}
}

// Control: the failing test panics ITSELF. testing flushes its `--- FAIL:` block,
// then re-panics through tRunner.func1: the same position, so only the trace
// tells, and the lines it logged are not assertions.
func TestATestThatPanicsItselfStaysAPanic(t *testing.T) {
	out := []byte(`--- FAIL: TestB (0.00s)
    b_test.go:6: log B
panic: boom B [recovered, repanicked]

goroutine 19 [running]:
testing.tRunner.func1.2({0x1, 0x2})
	/go/src/testing/testing.go:2125 +0x1a0
testing.tRunner.func1()
	/go/src/testing/testing.go:2128 +0x2c8
panic({0x1, 0x2})
	/go/src/runtime/panic.go:859 +0x120
x.TestB(0x1)
	/x/b_test.go:6 +0x54
FAIL	x	0.2s
FAIL
`)
	if v, _ := classify(out, false); v != caughtByPanic {
		t.Errorf("a test that panicked itself read as %q, want %q", v, caughtByPanic)
	}
}

// The table is built once: a second ask answers from it, not from a rebuild.
func TestNextHeaderBuildsItsTableOnce(t *testing.T) {
	all := []string{"x", "goroutine 1 [running]:", "y"}
	var table []int
	if got := nextHeader(all, &table, 0); got != 1 {
		t.Fatalf("first ask = %d, want 1", got)
	}
	if table == nil {
		t.Fatal("no table kept")
	}
	all[1] = "z" // a rebuild would now find no header
	if got := nextHeader(all, &table, 0); got != 1 {
		t.Errorf("second ask = %d, want 1 from the kept table", got)
	}
}

// A fuzz body and an example print their FAIL block and re-panic through their
// own runners (testing/fuzz.go doPanic, testing/example.go processRunResult).
func TestFuzzAndExamplePanicsStayAPanic(t *testing.T) {
	fuzz := "--- FAIL: FuzzX (0.00s)\n    f_test.go:8: log\n" +
		"panic: boom [recovered, repanicked]\n\ngoroutine 19 [running]:\n" +
		"testing.fRunner.func1.2({0x1, 0x2})\n\ttesting/fuzz.go:697 +0x14c\n" +
		"testing.fRunner.func1()\n\ttesting/fuzz.go:700 +0x228\n" +
		"panic({0x1, 0x2})\n\truntime/panic.go:859 +0x120\nFAIL\tx\t0.2s\nFAIL\n"
	example := "--- FAIL: ExampleX (0.00s)\n" +
		"panic: boom [recovered, repanicked]\n\ngoroutine 19 [running]:\n" +
		"testing.(*InternalExample).processRunResult(0x1, {0x2, 0x3})\n\ttesting/example.go:92 +0x1\n" +
		"testing.runExample.func2()\n\ttesting/run_example.go:70 +0x2\n" +
		"panic({0x1, 0x2})\n\truntime/panic.go:859 +0x120\nFAIL\tx\t0.2s\nFAIL\n"
	for name, out := range map[string]string{"fuzz": fuzz, "example": example} {
		if v, _ := classify([]byte(out), false); v != caughtByPanic {
			t.Errorf("%s: read as %q, want %q", name, v, caughtByPanic)
		}
	}
	for _, l := range []string{"testing.fRunner.func1()", "testing.runExample.func2()", "testing.(*InternalExample).processRunResult(0x1)", "testing.tRunner.func1()"} {
		if !isOwnRunnerFrame(l) {
			t.Errorf("%q not an own-runner frame", l)
		}
	}
	if isOwnRunnerFrame("testing.fRunner(0x1)") || isOwnRunnerFrame("x.TestB(0x1)") {
		t.Error("a non-runner frame counted")
	}
}

// Control: a panic with no failure before it is still a panic.
func TestAPanicWithNoPriorFailStaysAPanic(t *testing.T) {
	out := []byte(`panic: send on closed channel

goroutine 9 [running]:
x.worker()
	/x/w.go:17 +0x1c
FAIL	x	0.2s
FAIL
`)
	if v, _ := classify(out, false); v != caughtByPanic {
		t.Errorf("a panic with no prior fail read as %q, want %q", v, caughtByPanic)
	}
}

// Control: an earlier test failed by assertion, a later one PANICS ITSELF: the
// earlier one is a catch only by the rule that predates this change, and the
// panicking test's own lines are not.
func TestAnEarlierFailAndALaterTestPanicIsStillACatch(t *testing.T) {
	out := []byte(`--- FAIL: TestA (0.00s)
    a_test.go:5: bad A
--- FAIL: TestB (0.00s)
    a_test.go:6: log B
panic: boom B [recovered, repanicked]

goroutine 19 [running]:
testing.tRunner.func1.2({0x1, 0x2})
	/go/src/testing/testing.go:2125 +0x1a0
FAIL	x	0.2s
FAIL
`)
	if v, _ := classify(out, false); v != caught {
		t.Errorf("an assertion of a test finished before another's own panic read as %q, want %q", v, caught)
	}
}

func TestTestOwnsPanicReadsTheFirstGoroutineBlockOnly(t *testing.T) {
	later := []string{"", "goroutine 9 [running]:", "x.worker()", "\t/x/w.go:17 +0x1c", "", "goroutine 1 [chan receive]:", "testing.tRunner.func1()"}
	if testOwnsPanic(later) {
		t.Errorf("a tRunner frame of a later goroutine claimed the panic")
	}
	if !testOwnsPanic([]string{"", "goroutine 9 [running]:", "testing.tRunner.func1.2({0x1})"}) {
		t.Errorf("a tRunner frame in the first block did not claim the panic")
	}
	if !testOwnsPanic([]string{"", "goroutine 7 [running]:"}) {
		t.Errorf("a header with no frame under it: ambiguity must stay with the test")
	}
	if testOwnsPanic([]string{"goroutine 7 [running]:", "x.f()"}) {
		t.Errorf("a first block with a frame and no tRunner, ended by EOF, claimed the panic")
	}
	if !testOwnsPanic([]string{"FAIL\tx\t0.2s"}) {
		t.Errorf("no goroutine header: ambiguity must stay with the test")
	}
}
