package main

// Security review of #61, head 4012ad2f76c0b94090af5e8850ee923ec480f723.
// Drop into mutsweep/ ; uses the package's own helpers write and sweepWith.

import (
	"os"
	"os/exec"
	"testing"
)

// Round 5 closed a -run that arrives by GOFLAGS. The go command registers every
// test flag under TWO names (cmd/go/internal/test/testflag.go: "run" and
// "test.run"), and GOFLAGS takes either. goflagsRun compares the name with "run"
// only, so `GOFLAGS=-test.run=^TestTouch$` is read as "GOFLAGS selects nothing".
//
// Control first: the go command itself must honour the spelling, and a -run on
// the command line must win over it, or the test below would prove nothing.
func TestRev61sControlGoHonoursTestRunInGOFLAGS(t *testing.T) {
	dir := rev61sModule(t)
	env := append(os.Environ(), "GOFLAGS=-test.run=^TestTouch$")

	full := exec.Command("go", "test", "-count=1", "./...")
	full.Dir, full.Env = dir, env
	if out, err := full.CombinedOutput(); err != nil {
		t.Fatalf("GOFLAGS=-test.run=^TestTouch$ must keep the failing TestRed out, the full command fails: %v\n%s", err, out)
	}
	sel := exec.Command("go", "test", "-count=1", "-run", "^(TestRed)$", "./...")
	sel.Dir, sel.Env = dir, env
	if out, err := sel.CombinedOutput(); err == nil {
		t.Fatalf("a -run on the command line must win over GOFLAGS -test.run and run the failing TestRed, it passed:\n%s", out)
	}
}

func rev61sModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", "package x\n\nfunc Clamp(n int) int {\n\tif n > 10 {\n\t\treturn 10\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestTouch(t *testing.T) { _ = Clamp(50) }\n\nfunc TestRed(t *testing.T) { t.Fatal(\"red\") }\n")
	return dir
}

// The unit: the two spellings must be read alike.
func TestRev61sGoflagsRunReadsTheTestDotSpelling(t *testing.T) {
	for _, env := range []string{"-test.run=^TestTouch$", "--test.run=^TestTouch$", "-mod=mod -test.run=^TestTouch$"} {
		re, why := goflagsRun(env)
		if re == nil && why == "" {
			t.Errorf("goflagsRun(%q) says GOFLAGS selects nothing", env)
		}
	}
	// And the subtest refusal must hold for it as for -run.
	if re, why := goflagsRun("-test.run=^TestA$/x"); re != nil || why == "" {
		t.Errorf("goflagsRun(-test.run=^TestA$/x) = %v, %q: a subtest element must fall back", re, why)
	}
}

// End to end, the round-5 scenario by the other spelling: the full command runs
// TestTouch only and lets the deletion SURVIVE; the selection must not answer
// with a test the full command never runs.
func TestRev61sTestRunFromGOFLAGSIsNotReplaced(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", "package x\n\nfunc Clamp(n int) int {\n\tif n > 10 {\n\t\treturn 10\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestTouch(t *testing.T) { _ = Clamp(50) }\n\nfunc TestKill(t *testing.T) {\n\tif Clamp(50) != 10 {\n\t\tt.Fatal(\"Clamp\")\n\t}\n}\n")
	t.Setenv("GOFLAGS", "-test.run=^TestTouch$")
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
