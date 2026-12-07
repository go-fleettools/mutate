package main

import (
	"strings"
	"testing"
)

// Round-5 opus review of #57 at 26380fa.

var r5Uno = strings.ReplaceAll(ciGuarded, "func One(", "func Uno(")

// The Limits sentence at ledger.go:97-99, which no test held: a function renamed
// only in a commit since dropped, and named back, is a removal under the dropped
// name. This test PASSES when the sentence is true.
func TestR5ARenameOnlyInADroppedCommitNamedBackIsARemoval(t *testing.T) {
	work, _, _ := cuHeld(t)
	ciCommit(t, work, "n.go", r5Uno)
	ciWant(t, judged(t, work)) // control: the move is followed
	ciPut(t, work, "n.go", ciGuarded)
	r4Amend(t, work, "h.go", r4H)
	ciWant(t, judged(t, work), "n.go:Uno  if with == nil")
}

// A stated LIMIT, and a refusal: the commit that brought the swept guard in is
// amended to rename its function. The push never holds the first name, so follow
// sees no move, and the dropped commit's copy under that name is "removed". The
// reviewer wrote this test wanting nothing removed; it is reversed to hold what
// the gate does, which fails safe (Limits, in ledger.go).
func TestR5ARenameMadeByAmendingTheCommitThatAddedTheGuardIsRefusedAsARemoval(t *testing.T) {
	work, _, _ := cuHeld(t)
	ciWant(t, judged(t, work)) // control
	r4Amend(t, work, "n.go", r5Uno)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// The same rename as a commit of its own is followed: the control for the one
// above, showing the refusal comes from the amend alone.
func TestR5TheSameRenameAsItsOwnCommitRemovesNothing(t *testing.T) {
	work, _, _ := cuHeld(t)
	ciCommit(t, work, "n.go", r5Uno)
	ciWant(t, judged(t, work))
}
