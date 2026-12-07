package main

// Adversarial review of #61 at 4012ad2 (reviewer-agent opus): GOFLAGS spells
// every test flag a second time as test.<name>.

import (
	"strings"
	"testing"
)

func TestRev61aGOFLAGSTestRunIsRead(t *testing.T) {
	re, why := goflagsRun("-test.run=^TestA$")
	if why != "" {
		return
	}
	if re == nil || re.MatchString("TestB") {
		t.Errorf("GOFLAGS -test.run=^TestA$ read as %v", re)
	}
}

// Corrected form of TestRev61aGOFLAGSTestRunSameVerdict. The defect it guards
// against is -cover-select calling "caught" a mutant the full command lets
// survive. With GOFLAGS -test.run=^TestA$ no selected test executes line 4,
// so -cover-select answers NOT COVERED: confirmed by the full command, and
// counted among the survived (report, sweep.go:466). Both are survivors; the
// label differs on purpose, so the assertion is on the class, not the text.
func TestRev61aGOFLAGSTestRunStillASurvivor(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", r2Mod)
	write(t, dir, "x.go", "package x\n\nfunc Clamp(n int) int {\n\tif n > 10 {\n\t\treturn 10\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {}\n\nfunc TestB(t *testing.T) {\n\tif Clamp(50) != 10 {\n\t\tt.Fatal(\"Clamp\")\n\t}\n}\n")
	t.Setenv("GOFLAGS", "-test.run=^TestA$")
	off, logOff, _ := sweepVerdicts(t, dir, false)
	on, logOn, _ := sweepVerdicts(t, dir, true)
	if off != "SURVIVED" {
		t.Fatalf("the full command says %q, want SURVIVED\n%s", off, logOff)
	}
	if on != "SURVIVED" && on != "NOT COVERED" {
		t.Errorf("-cover-select says %q, want a survivor (SURVIVED or NOT COVERED)\n%s", on, logOn)
	}
	if !strings.Contains(logOn, " 1 survived,") {
		t.Errorf("-cover-select summary does not count the mutant as survived\n%s", logOn)
	}
}
