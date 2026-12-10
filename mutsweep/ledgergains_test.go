package main

import (
	"strings"
	"testing"
)

// The base's losses are counted once for the whole head (gains), and a guard of
// the base the branch already rewrote is not counted lost a second time.

var (
	gainsLoose = strings.ReplaceAll(r5Base, "if with == nil {", "if with == nil || *with < 1 {")
	gainsBare  = "package g\n\nfunc O(with *int) error {\n\treturn nil\n}\n"
)

// gainsStart rewrites the condition of the base's guard of O in a first commit
// of the branch, swept: the ledger holds it under O.
func gainsStart(t *testing.T) string {
	t.Helper()
	work := r5Repo(t)
	ciPut(t, work, "o.go", r7Tightened)
	ciSweep(t, work, "o.go", r7Tightened)
	ciCommit(t, work, "o.go", r7Tightened)
	ciWant(t, judged(t, work))
	return work
}

// Control: that guard taken out is a removal, so the ledger does hold it.
func TestGainsControlTheRewrittenBaseGuardIsHeld(t *testing.T) {
	work := gainsStart(t)
	ciCommit(t, work, "o.go", gainsBare)
	if got := removedOf(judged(t, work)); !slices7(got, "o.go:O  if with == nil || *with < 0") {
		t.Errorf("the guard O lost is not refused: %q", got)
	}
}

// The condition rewritten a second time, swept: an edit of the branch's guard in
// its own function, answered as it is on main. The base's guard was gone before.
func TestGainsABaseGuardRewrittenTwiceIsAnswered(t *testing.T) {
	work := gainsStart(t)
	ciPut(t, work, "o.go", gainsLoose)
	ciClean(t, "o.go", gainsLoose)
	ciCommit(t, work, "o.go", gainsLoose)
	ciWant(t, judged(t, work))
}

// The same second commit also takes the swept guard out of One: the one copy O
// holds answers for O's, and nothing is left for One's.
func TestGainsABaseGuardRewrittenTwiceAnswersNoOtherFunction(t *testing.T) {
	work := gainsStart(t)
	ciPut(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciGuarded)
	ciWant(t, judged(t, work))
	ciPut(t, work, "o.go", gainsLoose)
	ciClean(t, "o.go", gainsLoose)
	ciCommit(t, work, "n.go", ciNone)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// Two's guard shares neither its condition nor its body with One's: a body is
// compared with its string literals blanked, so the texts of two errors.New do
// not tell two bodies apart, and errors.Join does.
const (
	gainsNeg     = "package g\n\nimport \"errors\"\n\nfunc Two(x int) error {\n\tif x < 0 {\n\t\treturn errors.Join(errors.New(\"neg\"))\n\t}\n\treturn nil\n}\n"
	gainsNegNone = "package g\n\nfunc Two(x int) error {\n\treturn nil\n}\n"
	gainsMoved   = "package g\n\nimport \"errors\"\n\nfunc P(with *int, x int) error {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\tif x < 0 {\n\t\treturn errors.Join(errors.New(\"neg\"))\n\t}\n\treturn nil\n}\n"
)

// Two guards of two kinds leave One and Two for a new function that holds one
// of each, swept clean: each is answered by the copy of its own kind, and by no other.
func TestGainsTwoKindsMovedTogetherAreEachAnsweredByTheirOwn(t *testing.T) {
	work := r5Repo(t)
	ciPut(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciPut(t, work, "m.go", gainsNeg)
	ciSweep(t, work, "m.go", gainsNeg)
	ciCommit(t, work, "n.go", ciGuarded)
	ciWant(t, judged(t, work))
	ciPut(t, work, "p.go", gainsMoved)
	ciClean(t, "p.go", gainsMoved)
	ciPut(t, work, "m.go", gainsNegNone)
	ciCommit(t, work, "n.go", ciNone)
	ciWant(t, judged(t, work))
}

// gainsBack is O with the base's guard put back above the one the branch wrote.
var gainsBack = strings.ReplaceAll(r7Tightened, "\tif with == nil || *with < 0 {",
	"\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\tif with == nil || *with < 0 {")

// gainsThird is O with one guard of a third condition and the body of the base's.
var gainsThird = strings.ReplaceAll(r5Base, "if with == nil {", "if with != nil && *with > 99 {")

// The branch writes a tightened twin beside the base's guard of O, swept, then
// replaces both with one guard of a third condition, swept clean. The tree that
// held the twin held the base's guard too, so the base's guard is lost by this
// push and the one new copy pays for it: nothing is left to answer for the twin.
func TestGainsABaseGuardTheTreeStillHeldIsNotSpared(t *testing.T) {
	work := r5Repo(t)
	ciPut(t, work, "o.go", gainsBack)
	ciSweep(t, work, "o.go", gainsBack)
	ciCommit(t, work, "o.go", gainsBack)
	ciWant(t, judged(t, work))
	ciPut(t, work, "o.go", gainsThird)
	ciClean(t, "o.go", gainsThird)
	ciCommit(t, work, "o.go", gainsThird)
	if got := removedOf(judged(t, work)); !slices7(got, "o.go:O  if with == nil || *with < 0") {
		t.Errorf("the guard O lost is not refused: %q", got)
	}
}

// The second rewrite of the base's guard, in its own function, held by no sweep:
// it spares nothing and answers nothing, and the swept guard it replaced is gone.
func TestGainsABaseGuardRewrittenTwiceUnsweptIsRefused(t *testing.T) {
	work := gainsStart(t)
	ciCommit(t, work, "o.go", gainsLoose)
	if got := removedOf(judged(t, work)); !slices7(got, "o.go:O  if with == nil || *with < 0") {
		t.Errorf("the guard O lost is not refused: %q", got)
	}
}

// O's base guard was rewritten beside the guard One held; the push then puts the
// base's guard back in O and takes One's out. The copy put back is the base's and
// the rewritten one stood beside One's guard: neither answers for it, though O
// did gain one copy over the base.
func TestGainsABaseGuardPutBackBesideAGainAnswersNothing(t *testing.T) {
	work := gainsStart(t)
	ciPut(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciGuarded)
	ciWant(t, judged(t, work))
	ciPut(t, work, "o.go", gainsBack)
	ciClean(t, "o.go", gainsBack)
	ciCommit(t, work, "n.go", ciNone)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}
