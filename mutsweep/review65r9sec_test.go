package main

import (
	"strings"
	"testing"
)

// Round-9 security review, of #65 at 9f1b0bab: probes of the spare rule of gains.

// r9Other is O with a guard of another condition and, literals blanked, the body
// of the base's guard. No sweep holds it.
var r9Other = strings.ReplaceAll(strings.ReplaceAll(r5Base, "if with == nil {", "if with != nil && *with > 9 {"), `errors.New("nil")`, `errors.New("big")`)

// The branch tightens the base's guard of O, swept (r8Start). Its next commit
// writes in O a guard of another condition that no sweep holds, and puts the
// BASE's guard in a new function of a file swept clean. The tightened refusal is
// gone; what stands swept is the base's own guard, moved.
func TestR9AnUnsweptGuardSparesTheBaseGuardMovedToANewFunction(t *testing.T) {
	work := r8Start(t)
	ciPut(t, work, "t.go", r7Three)
	ciClean(t, "t.go", r7Three)
	ciCommit(t, work, "o.go", r9Other)
	if got := r7Log(t, work); !slices7(got, "o.go:O  if with == nil || *with < 0") {
		t.Errorf("the guard O lost is not refused: %q", got)
	}
}

// Control: the same push without the unswept guard (the round-8 probe, asserted).
func TestR9ControlTheBaseGuardMovedToANewFunction(t *testing.T) {
	work := r8Start(t)
	ciPut(t, work, "t.go", r7Three)
	ciClean(t, "t.go", r7Three)
	ciCommit(t, work, "o.go", r8Bare)
	if got := r7Log(t, work); !slices7(got, "o.go:O  if with == nil || *with < 0") {
		t.Errorf("the guard O lost is not refused: %q", got)
	}
}

// Control: the unswept guard shares neither condition nor body with the removal.
func TestR9ControlAnUnsweptGuardOfAnotherBodySparesNothing(t *testing.T) {
	work := r8Start(t)
	ciPut(t, work, "t.go", r7Three)
	ciClean(t, "t.go", r7Three)
	ciCommit(t, work, "o.go", strings.ReplaceAll(r9Other, `return errors.New("big")`, "_ = errors.New\n\t\tpanic(with)"))
	if got := r7Log(t, work); !slices7(got, "o.go:O  if with == nil || *with < 0") {
		t.Errorf("the guard O lost is not refused: %q", got)
	}
}

// Control: the unswept guard alone, the base's guard nowhere.
func TestR9ControlAnUnsweptGuardAlone(t *testing.T) {
	work := r8Start(t)
	ciCommit(t, work, "o.go", r9Other)
	if got := r7Log(t, work); !slices7(got, "o.go:O  if with == nil || *with < 0") {
		t.Errorf("the guard O lost is not refused: %q", got)
	}
}

// The same with the base's guard under the name O2 in another file, swept clean.
func TestR9AnUnsweptGuardSparesTheBaseGuardRenamed(t *testing.T) {
	work := r8Start(t)
	ciPut(t, work, "p.go", r6Renamed)
	ciClean(t, "p.go", r6Renamed)
	ciCommit(t, work, "o.go", r9Other)
	if got := r7Log(t, work); !slices7(got, "o.go:O  if with == nil || *with < 0") {
		t.Errorf("the guard O lost is not refused: %q", got)
	}
}
