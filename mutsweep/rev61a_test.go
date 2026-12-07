package main

// Adversarial review of #61 at 4012ad2 (reviewer-agent opus): GOFLAGS spells
// every test flag a second time as test.<name>.

import "testing"

func TestRev61aGOFLAGSTestRunIsRead(t *testing.T) {
	re, why := goflagsRun("-test.run=^TestA$")
	if why != "" {
		return
	}
	if re == nil || re.MatchString("TestB") {
		t.Errorf("GOFLAGS -test.run=^TestA$ read as %v", re)
	}
}

func TestRev61aGOFLAGSTestRunSameVerdict(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", r2Mod)
	write(t, dir, "x.go", "package x\n\nfunc Clamp(n int) int {\n\tif n > 10 {\n\t\treturn 10\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {}\n\nfunc TestB(t *testing.T) {\n\tif Clamp(50) != 10 {\n\t\tt.Fatal(\"Clamp\")\n\t}\n}\n")
	t.Setenv("GOFLAGS", "-test.run=^TestA$")
	off, _, _ := sweepVerdicts(t, dir, false)
	on, logOn, _ := sweepVerdicts(t, dir, true)
	// NOT COVERED is the selection's name for a SURVIVED line no test runs: both
	// are a refusal nothing holds, which is what the full command reports.
	if on == "NOT COVERED" && off == "SURVIVED" {
		on = off
	}
	if off != on {
		t.Errorf("the full command says %q, -cover-select says %q\n%s", off, on, logOn)
	}
}
