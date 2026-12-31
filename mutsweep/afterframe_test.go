package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// recorded is what go test printed for one program of testdata/afterframe
// (go test -count=1 -trimpath, -count=2 for `again`; plain.txt, -v, -json).
func recorded(t *testing.T, program, file string) []byte {
	t.Helper()
	out, err := os.ReadFile(filepath.Join("testdata", "afterframe", program, file))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// both is the verdict of an output as `go test` itself produced it and as a
// wrapper around it would hand it over.
func both(t *testing.T, program, file string, want verdict) {
	t.Helper()
	out := recorded(t, program, file)
	if v, _ := classify(out, strings.HasPrefix(file, "json")); v != want {
		t.Errorf("%s/%s: %q, want %q", program, file, v, want)
	}
	if v := wrapped(noise(out)); v != want {
		t.Errorf("%s/%s, wrapped: %q, want %q", program, file, v, want)
	}
}

// ⛔ A trace that comes after a test's own PASS or SKIP frame is filed under
// that test, and is not that test's: a test that had passed or skipped did not
// end the binary by running.
func TestACrashAfterATestsFrameIsThePackages(t *testing.T) {
	for _, program := range []string{
		"parallel", // TestB's goroutine panics after TestA passed
		"testmain", // TestMain panics after every test passed
		"subtest",  // the last frame is a subtest's PASS, under a failed parent
		"again",    // -count=2: TestA panics while running again
		"skipped",  // TestMain panics after a SKIP
	} {
		for _, file := range []string{"plain.txt", "v.txt", "json.txt"} {
			both(t, program, file, caughtByPanic)
		}
	}
}

// The control: what a test prints BEFORE it passes is not a panic of the suite.
func TestWhatAPassingTestPrintsIsStillNotAPanic(t *testing.T) {
	for _, file := range []string{"v.txt", "json.txt", "v2.txt", "json2.txt"} {
		both(t, "printed", file, caught)
	}
}

// A test run again is not yet known to have passed, but a test that FAILED
// stays one: its assertion still holds the guard when a later run of another
// test panics.
func TestAFailureOnFileOutlivesARestart(t *testing.T) {
	asserted := ev("run", "w", "TestA", "") + ev("output", "w", "TestA", "    a_test.go:3: boom\n") +
		ev("output", "w", "TestA", "--- FAIL: TestA (0.00s)\n") + ev("fail", "w", "TestA", "")
	dump := ev("run", "w", "TestB", "") + ev("output", "w", "TestB", "panic: x\n") +
		ev("output", "w", "TestB", "goroutine 7 [running]:\n") + ev("fail", "w", "", "")
	again := asserted + ev("run", "w", "TestA", "") + dump
	if v, _ := classify([]byte(again), true); v != caught {
		t.Errorf("events: %q, want %q", v, caught)
	}
	text := "=== RUN   TestA\n    a_test.go:3: boom\n--- FAIL: TestA (0.00s)\n=== RUN   TestA\n" +
		"=== RUN   TestB\npanic: x\n\ngoroutine 7 [running]:\n"
	if v, _ := classify([]byte(text), false); v != caught {
		t.Errorf("text: %q, want %q", v, caught)
	}
}
