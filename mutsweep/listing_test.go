package main

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// `go test -list` merges the test binary's stderr into the listing that winshard
// reads, and winshard refuses a line that is no name (#108): TestMain wrote a
// summary line on every run and no test ran on Windows. Every line of the listing
// is a test, example, fuzz or benchmark name, or the `ok` line.
func TestTheTestListingHoldsOnlyNames(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.list=.*")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("listing failed: %v\n%s", err, out)
	}
	name := regexp.MustCompile(`^(Test|Example|Fuzz|Benchmark)\w*$|^ok\s`)
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if !name.MatchString(line) {
			t.Errorf("unexpected line in the test listing: %q", line)
		}
		n++
	}
	if n < 100 {
		t.Errorf("the listing holds %d lines, want the package's tests", n)
	}
}
