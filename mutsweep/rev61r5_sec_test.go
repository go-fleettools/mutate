package main

// Security review of #61, round 5, head 8f7f155.

import (
	"strings"
	"testing"
)

// The go command also takes test flags from GOFLAGS (cmd/go/internal/test/
// testflag.go: SetFromGOFLAGS, then every flag set that way and not given on the
// command line is handed to the test binary). parseGoTest refuses a command that
// carries -run, because the selection would replace it; a -run that arrives by
// the ENVIRONMENT is not seen. The full command then runs TestTouch only, while
// the collection and every selected run give their own -run on the command line,
// which wins: they run TestKill, a test the baseline and the full command never
// ran. The full command lets the deletion SURVIVE and the selection says caught.
func TestRev61r5ARunFlagFromGOFLAGSIsNotReplaced(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", "package x\n\nfunc Clamp(n int) int {\n\tif n > 10 {\n\t\treturn 10\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestTouch(t *testing.T) { _ = Clamp(50) }\n\nfunc TestKill(t *testing.T) {\n\tif Clamp(50) != 10 {\n\t\tt.Fatal(\"Clamp\")\n\t}\n}\n")
	t.Setenv("GOFLAGS", "-run=^TestTouch$")
	cmd := []string{"go", "test", "./..."}
	off, logOff := sweepWith(t, dir, false, cmd)
	if off != "SURVIVED" {
		t.Fatalf("control: the full command must let it survive, it says %q\n%s", off, logOff)
	}
	on, logOn := sweepWith(t, dir, true, cmd)
	if on != off {
		t.Errorf("the full command says %q, -cover-select says %q\n%s", off, on, logOn)
	}
}

// The same by -skip: here the direction is the safe one, written down as the
// control of the test above (the environment's -skip still applies to a selected
// run, so the skipped killer stays skipped).
func TestRev61r5ASkipFlagFromGOFLAGSStaysApplied(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", "package x\n\nfunc Clamp(n int) int {\n\tif n > 10 {\n\t\treturn 10\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestTouch(t *testing.T) { _ = Clamp(50) }\n\nfunc TestKill(t *testing.T) {\n\tif Clamp(50) != 10 {\n\t\tt.Fatal(\"Clamp\")\n\t}\n}\n")
	t.Setenv("GOFLAGS", "-skip=^TestKill$")
	cmd := []string{"go", "test", "./..."}
	// A word of GOFLAGS outside the tables (-skip here) makes the selection
	// unavailable and the full command runs, which keeps the -skip: rev61r7Sweep
	// does not call that fallback a failure.
	off, logOff := sweepWith(t, dir, false, cmd)
	on, logOn := rev61r7Sweep(t, dir, true, cmd)
	if off != "SURVIVED" || (on != "SURVIVED" && on != "NOT COVERED") {
		t.Errorf("full %q, -cover-select %q\n%s\n%s", off, on, logOff, logOn)
	}
	if strings.Contains(logOn, "] caught ") {
		t.Errorf("a caught under -skip:\n%s", logOn)
	}
}
