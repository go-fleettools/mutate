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
