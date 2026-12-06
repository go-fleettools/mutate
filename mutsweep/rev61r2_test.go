package main

// Round 2 of the correctness review of #61: coverage cannot see everything, and
// the report must never say NOT COVERED about a mutant the full command catches.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A profile longer than the bound is incomplete, not read.
func TestReadProfileRefusesWhatIsTooLong(t *testing.T) {
	old := maxProfile
	defer func() { maxProfile = old }()
	maxProfile = 10
	p := filepath.Join(t.TempDir(), "cover.out")
	if err := os.WriteFile(p, []byte("mode: set\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := readProfile(p); err != nil || len(b) != 10 {
		t.Fatalf("a profile of exactly the bound: %q, %v", b, err)
	}
	if err := os.WriteFile(p, []byte("mode: set\nx"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := readProfile(p); err == nil || !strings.Contains(err.Error(), "longer than 10") {
		t.Errorf("a profile over the bound was read: %d bytes, %v", len(b), err)
	}
	missing := func() (err error) {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("a missing profile panics: %v", r)
			}
		}()
		_, err = readProfile(p + "-missing")
		return err
	}
	if err := missing(); err == nil || !os.IsNotExist(err) {
		t.Errorf("a missing profile must be the Lstat's own error: %v", err)
	}
}

// A test named with non-ASCII letters is a test: dropping it would leave a
// collection that calls itself complete.
func TestRev61r2ANonASCIITestIsListed(t *testing.T) {
	got := listedTests([]byte("TestÉgal\nTestOther\nTest|x\nTest x\n"))
	if len(got) != 2 || got[0] != "TestOther" || got[1] != "TestÉgal" {
		t.Errorf("listedTests = %q", got)
	}
}

func TestRev61r2ANonASCIITestHoldsItsLine(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", r2Mod)
	write(t, dir, "x.go", "package x\n\nfunc F(n int) int {\n\tif n < 0 {\n\t\treturn -1\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestÉgal(t *testing.T) {\n\tif F(-5) != -1 {\n\t\tt.Fatal(\"F\")\n\t}\n}\n\nfunc TestOther(t *testing.T) {}\n")
	sameAsFullCommand(t, dir)
}

const r2Mod = "module x\n\ngo 1.27.1\n"

// sameAsFullCommand sweeps dir both ways and requires the same verdict.
func sameAsFullCommand(t *testing.T, dir string) string {
	t.Helper()
	off, _, _ := sweepVerdicts(t, dir, false)
	on, logOn, _ := sweepVerdicts(t, dir, true)
	if off != on || off != "caught" {
		t.Errorf("the full command says %q, -cover-select says %q\n%s", off, on, logOn)
	}
	return logOn
}

// A //line directive files a function's blocks under another name: the file is
// in the profile through another function, yet holds no block for the line. That
// is unmeasured, so the mutant runs the full command.
func TestRev61r2ALineDirectiveIsUnmeasuredNotUncovered(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", r2Mod)
	write(t, dir, "x.go", "package x\n\nfunc Before() int { return 1 }\n\n//line grammar.y:100\nfunc Clamp(n int) int {\n\tif n > 10 {\n\t\treturn 10\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestClamp(t *testing.T) {\n\tif Clamp(50) != 10 || Before() != 1 {\n\t\tt.Fatal(\"Clamp\")\n\t}\n}\n")
	sameAsFullCommand(t, dir)
}

// A test that returns early under coverage leaves no coverage, and is not a skip.
func TestRev61r2AnEarlyReturnUnderCoverageIsConfirmed(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", r2Mod)
	write(t, dir, "x.go", "package x\n\nfunc Clamp(n int) int {\n\tif n > 10 {\n\t\treturn 10\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestClamp(t *testing.T) {\n\tif testing.CoverMode() != \"\" {\n\t\treturn\n\t}\n\tif Clamp(50) != 10 {\n\t\tt.Fatal(\"Clamp\")\n\t}\n}\n")
	sameAsFullCommand(t, dir)
}

// Another test runs the line without asserting on it, so the selection holds only
// that test: a SURVIVED answer from it is confirmed by the full command.
func TestRev61r3ASurvivorAmongSelectedTestsIsConfirmed(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", r2Mod)
	write(t, dir, "x.go", "package x\n\nfunc Clamp(n int) int {\n\tif n > 10 {\n\t\treturn 10\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestClamp(t *testing.T) {\n\tif testing.CoverMode() != \"\" {\n\t\treturn\n\t}\n\tif Clamp(50) != 10 {\n\t\tt.Fatal(\"Clamp\")\n\t}\n}\n\nfunc TestTouch(t *testing.T) { _ = Clamp(50) }\n")
	logOn := sameAsFullCommand(t, dir)
	if !strings.Contains(logOn, "not caught by them: full command") {
		t.Errorf("the confirmation is not said\n%s", logOn)
	}
}

// Code that runs in TestMain after m.Run is not in the profile.
func TestRev61r2CodeAfterMRunIsConfirmed(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", r2Mod)
	write(t, dir, "x.go", "package x\n\nimport \"errors\"\n\nvar errBusy = errors.New(\"busy\")\n\nvar active int\n\nfunc Acquire() { active++ }\n\nfunc Shutdown() error {\n\tif active > 0 {\n\t\treturn errBusy\n\t}\n\treturn nil\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"testing\"\n)\n\nvar acquired bool\n\nfunc TestMain(m *testing.M) {\n\tcode := m.Run()\n\tif acquired && Shutdown() == nil {\n\t\tfmt.Println(\"Shutdown accepted a leaked resource\")\n\t\tcode = 1\n\t}\n\tos.Exit(code)\n}\n\nfunc TestAcquire(t *testing.T) { Acquire(); acquired = true }\n")
	sameAsFullCommand(t, dir)
}

// A line no test holds still reads NOT COVERED, once the full command agrees.
func TestRev61r2AnUnheldLineIsStillNotCovered(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", r2Mod)
	write(t, dir, "x.go", "package x\n\nfunc Used() int { return 1 }\n\nfunc Clamp(n int) int {\n\tif n > 10 {\n\t\treturn 10\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestUsed(t *testing.T) {\n\tif Used() != 1 {\n\t\tt.Fatal(\"Used\")\n\t}\n}\n")
	on, logOn, _ := sweepVerdicts(t, dir, true)
	if on != "NOT COVERED" {
		t.Errorf("an unheld line says %q\n%s", on, logOn)
	}
}

func TestSpansIgnoresTheCount(t *testing.T) {
	bs := []block{{start: 3, end: 5, count: 0}}
	if !spans(bs, 4) || spans(bs, 6) || spans(bs, 2) || spans(nil, 1) {
		t.Error("spans must hold a line inside a block of any count, and only that")
	}
}
