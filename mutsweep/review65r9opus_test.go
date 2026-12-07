package main

import (
	"strings"
	"testing"
)

var (
	r9P      = strings.ReplaceAll(r5Base, "func O(", "func P(")
	r9OOther = strings.ReplaceAll(r5Base, "if with == nil {", "if with == nil || *with > 5 {")
)

func TestR9F6UnsweptGainInOThenTheMovedBaseGuardAnswers(t *testing.T) {
	work := r8Start(t)
	ciPut(t, work, "o.go", r9OOther)
	ciClean(t, "p.go", r9P)
	ciCommit(t, work, "p.go", r9P)
	if got := r7Log(t, work); !slices7(got, "o.go:O  if with == nil || *with < 0") {
		t.Errorf("the tightened guard of O is answered by the base's guard moved: %q", got)
	}
}
