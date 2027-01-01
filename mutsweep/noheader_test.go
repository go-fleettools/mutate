package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ⛔ With GOTRACEBACK=none or 0, the runtime prints its crash line and no
// goroutine header. testdata/noheader holds what go test printed then (go test
// -count=1 -trimpath with GOTRACEBACK=none).
func TestACrashPrintedWithoutATraceIsStillOne(t *testing.T) {
	for program, want := range map[string]verdict{
		"nilderef":  caughtByPanic,
		"fatal":     caughtByPanic,
		"goroutine": caughtByPanic,
		"testmain":  caughtByPanic, // after m.Run has printed its FAIL
		"partial":   caughtByPanic,
		"printed":   caught, // the control: a test that prints the word and asserts
	} {
		for _, file := range []string{"plain.txt", "v.txt", "json.txt"} {
			out, err := os.ReadFile(filepath.Join("testdata", "noheader", program, file))
			if err != nil {
				t.Fatal(err)
			}
			if v, _ := classify(out, strings.HasPrefix(file, "json")); v != want {
				t.Errorf("%s/%s: %q, want %q", program, file, v, want)
			}
			if v := wrapped(noise(out)); v != want {
				t.Errorf("%s/%s, wrapped: %q, want %q", program, file, v, want)
			}
		}
	}
}

// What shows that the binary reached its own end: the bare FAIL line testing
// prints, at column 0, after the crash line, in the same package.
func TestWhatEndsAPackageNormally(t *testing.T) {
	const said = "--- FAIL: TestA (0.00s)\n    a_test.go:3: boom\n"
	for name, c := range map[string]struct {
		out  string
		want verdict
	}{
		"FAIL after":               {"panic: words\n" + said + "FAIL\n", caught},
		"FAIL after, CRLF":         {"panic: words\r\n" + said + "FAIL\r\n", caught},
		"FAIL before only":         {"FAIL\npanic: x\n", caughtByPanic},
		"an indented FAIL":         {said + "panic: x\n\tFAIL\n", caughtByPanic},
		"another package's FAIL":   {"panic: x\nFAIL\ta\t0.1s\nFAIL\nFAIL\tb\t0.1s\n", caughtByPanic},
		"a dump with a header":     {"panic: x\n\ngoroutine 1 [running]:\nFAIL\n", caughtByPanic},
		"nothing after the words.": {"panic: x\n", caughtByPanic},
	} {
		if v, _ := classify([]byte(c.out), false); v != c.want {
			t.Errorf("%s: %q, want %q", name, v, c.want)
		}
	}
}
