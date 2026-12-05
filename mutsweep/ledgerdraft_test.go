package main

import (
	"strings"
	"testing"
)

// A sweep reads the working tree, so a ledger entry may be a draft that no commit
// holds. These are the three real false positives of 2026-12-04, and the bypass the
// rule must still refuse.

// go-filesystems-apfs case 1: the draft's body is not the committed one, HEAD holds
// the same condition.
func TestADraftBodyOfAGuardHeadStillHoldsIsNotARemoval(t *testing.T) {
	// Round 6 (strict refusesBody): a body that is seen to refuse (a panic here) holds
	// the draft; `return -2` is a literal whose type the AST cannot tell, so it is not
	// seen to refuse and the push needs a Refusal-Removed trailer (the stated cost).
	// (sweepOf names line 4 for the guard.)
	const draft = "package g\n\nfunc New(with *int, errNo error) error {\n\tif with == nil {\n\t\treturn errNo\n\t}\n\treturn nil\n}\n"
	committedBody := strings.Replace(draft, "return errNo", "return wrap(errNo)", 1)
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": committedBody})
	sweepOf(t, work, draft) // the draft's body is errors.New, the commit's is a wrapping call
	if v := judged(t, work); len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
	// The control: the guard, held by the swept commit, is later removed.
	commitNew(t, work, newUnguarded)
	if v := judged(t, work); len(v.removed) != 1 {
		t.Errorf("a removed guard escaped: removed %q unread %q", removedOf(v), v.unread)
	}
	lit := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": strings.Replace(newGuarded, "return -1", "return -2", 1)})
	sweepOf(t, lit, newGuarded)
	// Round 7 (zpkb): the base never held this guard and the head does, so it is an
	// addition whatever its body; it was refused before (the stated cost of round 6).
	if v := judged(t, lit); len(v.removed) != 0 {
		t.Errorf("a guard the base never held and the head holds was judged on its body: removed %q unread %q", removedOf(v), v.unread)
	}
}

// go-filesystems-apfs case 2: a draft condition, no commit held it, edited before its
// commit (`with == nil` became `with == nil && ok`).
func TestADraftEditedBeforeItsCommitIsNotARemoval(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newUnguarded})
	sweepOf(t, work, newGuarded)
	commitNew(t, work, strings.Replace(newGuarded, "with == nil", "with == nil && ok", 1))
	if v := judged(t, work); len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
}

// go-vcs/gitproto: a sibling swept NEW untracked files at the base commit; this
// branch never touches them.
func TestADraftOfAFileThePushDoesNotTouchIsNotJudged(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"h.go": "package g\n"})
	root := rootOf(t, work)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	if err := addToLedger(root, "gitconfig", []ledgerEntry{{"internal/gitconfig/lookup.go", "New", "with == nil", "{ return -1 ; } ;", base, base}}); err != nil {
		t.Fatal(err)
	}
	if v := judged(t, work); len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
}

// Round 7 (flipped from "StillRefused"): a guard swept as a draft and committed
// WITHOUT it, by the branch that wrote the file, is in none of base, head or the
// range: the push never held it, so it removes nothing.
func TestADraftCommittedWithoutItsGuardIsNotARemoval(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newUnguarded})
	sweepOf(t, work, newGuarded) // swept while the commit held no guard
	if v := judged(t, work); len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
}

// The bypass the rule still refuses: the guard is COMMITTED, swept, and a later
// commit of the push removes it.
func TestAGuardCommittedThenCommittedWithoutIsStillRefused(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
	sweepOf(t, work, newGuarded)
	commitNew(t, work, newUnguarded)
	v := judged(t, work)
	if got := removedOf(v); len(got) != 1 || got[0] != "n.go:New  if with == nil" {
		t.Errorf("removed %q unread %q", got, v.unread)
	}
}
