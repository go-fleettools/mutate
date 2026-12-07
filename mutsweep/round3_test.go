package main

import (
	"strings"
	"testing"
)

// A mutant's run keeps more than the baseline's 64 KiB: a suite that fails an
// assertion among 300 KiB of log is "caught", not "caught by PANIC" because its
// output was cut at the baseline's size (sweep.go oneMutation, mutateKeep).
func TestAMutantRunKeepsMoreThanTheBaselineDoes(t *testing.T) {
	cfg, _ := fixture(t, "big-assertion")
	_, out, errb := sweepAll(t, cfg)
	all := out + errb
	if !strings.Contains(all, "caught") {
		t.Fatalf("no caught verdict:\n%s", all)
	}
	if strings.Contains(all, "PANIC") && !strings.Contains(all, "0 caught by PANIC") {
		t.Errorf("an assertion among 300 KiB of log was read as PANIC:\n%s", all)
	}
}
