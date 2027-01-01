package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The same with the lines `go test` itself closes a report with, a crash that
// prints no frame of the run, and the two cases beside them that are a PANIC.
func TestAnInnerReportClosedByGoTest(t *testing.T) {
	for name, want := range map[string]verdict{
		// An unmarked report and its `FAIL z` line: see the README.
		"closed/single-test2json": caught,
		"closed/single-plain":     caught,
		"closed/single-v":         caught,
		"closed/none-test2json":   caught,
		"closed/single-json":      caughtByPanic,
		// A marked report, no header, and no frame of the run: see the README.
		"goroutine/none-plain": caught,
		"goroutine/none-v":     caught,
		// The run's only unmarked frame is the first line of its output.
		"silentfail/none-plain": caughtByPanic,
		// A header lets a crash outweigh an assertion of its own package.
		"samepackage/single-test2json": caughtByPanic,
	} {
		out, err := os.ReadFile(filepath.Join("testdata", "innerreport", filepath.FromSlash(name)+".txt"))
		if err != nil {
			t.Fatal(err)
		}
		if v, _ := classify(out, strings.HasSuffix(name, "-json")); v != want {
			t.Errorf("%s: %q, want %q", name, v, want)
		}
	}
}

// A test can print the report of an inner test run and then panic. Reading
// through the markers of test2json must not turn that report into an assertion
// of the outer run, and reading without them must not turn an assertion that
// quotes a panic into one.
//
// "marked" prints the inner report as -v=test2json writes it, "unmarked" without
// the markers. Each file is real output, GOTRACEBACK first in its name.
func TestAPrintedInnerReportBeforeAPanic(t *testing.T) {
	// What no reading can tell from the run's own report: see the README.
	limits := map[string]bool{
		"marked/single-json": true, "marked/none-json": true,
		"unmarked/single-plain": true, "unmarked/single-v": true,
		"unmarked/none-plain": true, "unmarked/none-v": true,
		"marked/none-test2json": true, "marked/none-local": true,
	}
	for _, program := range []string{"marked", "unmarked", "quoted"} {
		for _, traceback := range []string{"single", "none"} {
			for _, mode := range []string{"plain", "v", "json", "test2json", "local"} {
				name := program + "/" + traceback + "-" + mode
				want := caughtByPanic
				if program == "quoted" || limits[name] {
					want = caught
				}
				out, err := os.ReadFile(filepath.Join("testdata", "innerreport", filepath.FromSlash(name)+".txt"))
				if err != nil {
					t.Fatal(err)
				}
				if v, _ := classify(out, strings.HasPrefix(mode, "json")); v != want {
					t.Errorf("%s: %q, want %q", name, v, want)
				}
			}
		}
	}
}
