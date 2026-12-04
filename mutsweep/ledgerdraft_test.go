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
	committedBody := strings.Replace(newGuarded, "return -1", "return -2", 1)
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": committedBody})
	sweepOf(t, work, newGuarded) // the draft's body is `return -1`
	if v := judged(t, work); len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
	// The control: the guard, held by the swept commit, is later removed.
	commitNew(t, work, newUnguarded)
	if v := judged(t, work); len(v.removed) != 1 {
		t.Errorf("a removed guard escaped: removed %q unread %q", removedOf(v), v.unread)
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

// The bypass: a guard swept as a draft and then committed WITHOUT it, by the branch
// that wrote the file, is refused.
func TestADraftCommittedWithoutItsGuardIsStillRefused(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newUnguarded})
	sweepOf(t, work, newGuarded) // swept while the commit held no guard
	v := judged(t, work)
	if got := removedOf(v); len(got) != 1 || got[0] != "n.go:New  if with == nil" {
		t.Errorf("removed %q unread %q", got, v.unread)
	}
}
