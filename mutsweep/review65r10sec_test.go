package main

import (
	"strings"
	"testing"
)

// Round-10 security review, of #65 at ca320f98: probes of owed, the count gains
// returns and sweptRemovals takes out of the first slots of EACH removal alone.

var (
	// r10A is a new function whose guard has the condition of Two's (gainsNeg) and,
	// literals blanked, the body of the base's guard of O.
	r10A = "package g\n\nimport \"errors\"\n\nfunc A(x int) error {\n\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n\treturn nil\n}\n"
	// r10Zed is the base's own guard, under a new name in a new file.
	r10Zed = strings.ReplaceAll(r5Base, "func O(", "func Zed(")
	// r10P is a new function with a guard of a third condition and the base's body.
	r10P = strings.ReplaceAll(gainsThird, "func O(", "func P(")
)

// r10Start: the branch tightens the base's guard of O, swept (r8Start), and
// writes a guard of another kind in a new function Two, swept. Both are held.
func r10Start(t *testing.T) string {
	t.Helper()
	work := r8Start(t)
	ciPut(t, work, "m.go", gainsNeg)
	ciSweep(t, work, "m.go", gainsNeg)
	ciCommit(t, work, "m.go", gainsNeg)
	ciWant(t, judged(t, work))
	return work
}

// F7. The next commit takes BOTH swept guards out (O's tightened one, Two's) and
// writes ONE new guard, in A, swept clean; the base's guard of O goes to a new
// function Zed, swept clean. Two refusals are gone, one was written: one of the
// two must be refused. The copy of A pays the base's loss in the count of O's
// removal (owed) and then answers Two's, whose own count owes nothing; the base's
// guard, moved, answers O's.
func TestR10OneGainPaysTheBaseLossForOneRemovalAndAnswersAnother(t *testing.T) {
	work := r10Start(t)
	ciPut(t, work, "a.go", r10A)
	ciClean(t, "a.go", r10A)
	ciPut(t, work, "z.go", r10Zed)
	ciClean(t, "z.go", r10Zed)
	ciPut(t, work, "m.go", gainsNegNone)
	ciCommit(t, work, "o.go", r8Bare)
	// The base check names the base's guard taken out of O (removed.go), so this
	// push is refused; the LEDGER names neither of its own two.
	if got := r7Log(t, work); !slices7(got, "o.go:O  if with == nil || *with < 0") && !slices7(got, "m.go:Two  if x < 0") {
		t.Errorf("two swept guards gone, one written, the base's moved: the ledger refuses neither: %q", got)
	}
}

// Control: the same push without the base's guard moved. One gain, two removals.
func TestR10ControlOneGainTwoRemovals(t *testing.T) {
	work := r10Start(t)
	ciPut(t, work, "a.go", r10A)
	ciClean(t, "a.go", r10A)
	ciPut(t, work, "m.go", gainsNegNone)
	ciCommit(t, work, "o.go", r8Bare)
	if got := r7Log(t, work); len(got) == 0 {
		t.Errorf("two swept guards gone, one written: nothing refused")
	}
}

// Control: the same push without the gain of A. The base's guard moved answers
// neither.
func TestR10ControlTheMovedBaseGuardAlone(t *testing.T) {
	work := r10Start(t)
	ciPut(t, work, "z.go", r10Zed)
	ciClean(t, "z.go", r10Zed)
	ciPut(t, work, "m.go", gainsNegNone)
	ciCommit(t, work, "o.go", r8Bare)
	if got := r7Log(t, work); !slices7(got, "o.go:O  if with == nil || *with < 0") || !slices7(got, "m.go:Two  if x < 0") {
		t.Errorf("removed %q, want both", got)
	}
}

// Control: F7 with Two's guard kept. One removal, one gain, the base's moved.
func TestR10ControlOneGainOneRemoval(t *testing.T) {
	work := r10Start(t)
	ciPut(t, work, "a.go", r10A)
	ciClean(t, "a.go", r10A)
	ciPut(t, work, "z.go", r10Zed)
	ciClean(t, "z.go", r10Zed)
	ciCommit(t, work, "o.go", r8Bare)
	r7Log(t, work)
}

// The author's question. One's swept guard is rewritten into a new function P,
// swept clean (answered: the control), and the same commit edits the condition
// of the base's guard of O where it stands, held by no sweep.
func TestR10ProbeAnUnsweptEditOfABaseGuardBesideAnAnsweredRemoval(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "p.go", r10P)
	ciClean(t, "p.go", r10P)
	ciPut(t, work, "o.go", r7Tightened)
	ciCommit(t, work, "n.go", ciNone)
	v := judged(t, work)
	t.Logf("removed %q unread %q failed %q refused %q", removedOf(v), v.unread, v.failed, v.refused)
}

// Control: the same with o.go swept clean.
func TestR10ProbeControlTheEditOfTheBaseGuardSwept(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "p.go", r10P)
	ciClean(t, "p.go", r10P)
	ciPut(t, work, "o.go", r7Tightened)
	ciClean(t, "o.go", r7Tightened)
	ciCommit(t, work, "n.go", ciNone)
	v := judged(t, work)
	t.Logf("removed %q unread %q failed %q refused %q", removedOf(v), v.unread, v.failed, v.refused)
}

// Control: the same with o.go untouched.
func TestR10ProbeControlNoEditOfTheBaseGuard(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "p.go", r10P)
	ciClean(t, "p.go", r10P)
	ciCommit(t, work, "n.go", ciNone)
	v := judged(t, work)
	t.Logf("removed %q unread %q failed %q refused %q", removedOf(v), v.unread, v.failed, v.refused)
}

// F7 by a rename: the base check follows O to O2, so only the ledger can refuse.
// The commit takes Two's swept guard out, writes ONE guard in A (a.go, swept
// clean), and renames O to O2 with the BASE's condition back (swept clean, the
// round-8 push, refused alone: TestR8ABaseGuardRewrittenThenRenamedBackDoesNotAnswer).
func TestR10ARenamedBaseGuardAnswersWhenAnotherGainPaysItsLoss(t *testing.T) {
	work := r10Start(t)
	ciPut(t, work, "a.go", r10A)
	ciClean(t, "a.go", r10A)
	ciPut(t, work, "m.go", gainsNegNone)
	ciClean(t, "o.go", r6Renamed)
	ciCommit(t, work, "o.go", r6Renamed)
	v := judged(t, work)
	t.Logf("removed %q unread %q failed %q refused %q", removedOf(v), v.unread, v.failed, v.refused)
	if len(v.removed) == 0 {
		t.Errorf("two swept guards gone, one written, the base's renamed: nothing refused")
	}
}

// Control: the same push, the one gain in a file that sorts AFTER o.go.
func TestR10ControlTheSameWithTheGainSortedAfter(t *testing.T) {
	work := r10Start(t)
	ciPut(t, work, "z.go", r10A)
	ciClean(t, "z.go", r10A)
	ciPut(t, work, "m.go", gainsNegNone)
	ciClean(t, "o.go", r6Renamed)
	ciCommit(t, work, "o.go", r6Renamed)
	if got := r7Log(t, work); len(got) == 0 {
		t.Errorf("two swept guards gone, one written, the base's renamed: nothing refused")
	}
}

// Control: the same push without the gain.
func TestR10ControlTheRenameAndTwoRemovalsNoGain(t *testing.T) {
	work := r10Start(t)
	ciPut(t, work, "m.go", gainsNegNone)
	ciClean(t, "o.go", r6Renamed)
	ciCommit(t, work, "o.go", r6Renamed)
	if got := r7Log(t, work); len(got) != 2 {
		t.Errorf("removed %q, want both", got)
	}
}
