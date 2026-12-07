package main

import (
	"slices"
	"strings"
	"testing"
)

// Invariant 3 (ledger.go): what a branch held is what its reflog says it was at.

// rfAmended is cuHeld with its swept guard amended out of its commit: the only
// commit that held it is one the branch was at and its push no longer has.
func rfAmended(t *testing.T) (work, root, base, dropped string) {
	t.Helper()
	work, root, base = cuHeld(t)
	dropped = strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	return work, root, base, dropped
}

func rfJudge(root, base string) verdictOf {
	v := verdictOf{root: root}
	judgeRemoved(&v, base, false)
	return v
}

// ⛔ Whichever answer about the commits the branch dropped is missing, the push is
// UNREAD.
func TestADroppedCommitThatCannotBeReadIsUnread(t *testing.T) {
	for name, pick := range map[string]func(a []string, dropped string) bool{
		"the reflog of HEAD": func(a []string, _ string) bool {
			return a[0] == "log" && slices.Contains(a, "-g") && a[len(a)-1] == "HEAD"
		},
		"the reflog of the branch": func(a []string, _ string) bool {
			return a[0] == "log" && slices.Contains(a, "-g") && a[len(a)-1] == "refs/heads/feature"
		},
		"which of them the push dropped": func(a []string, _ string) bool {
			return a[0] == "rev-list" && slices.Contains(a, "--ignore-missing")
		},
		"the files the dropped commits name": func(a []string, dropped string) bool {
			return a[0] == "log" && slices.Contains(a, "-m") && slices.Contains(a, "--root") && slices.Contains(a, dropped)
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, root, base, dropped := rfAmended(t)
			if v := rfJudge(root, base); len(v.removed) != 1 || len(v.unread) != 0 {
				t.Fatalf("control: removed %q unread %q", removedOf(v), v.unread)
			}
			cuRefuse(t, func(a []string) bool { return pick(a, dropped) })
			v := rfJudge(root, base)
			if len(v.unread) != 1 || v.unread[0] != "branch ledger not read against the push: git said no" || len(v.removed) != 0 {
				t.Errorf("unread %q removed %q failed %q", v.unread, removedOf(v), v.failed)
			}
		})
	}
}

// A HEAD git kept no reflog of says nothing of what the branch held: UNREAD.
func TestAHeadWithoutAReflogIsUnread(t *testing.T) {
	_, root, base, _ := rfAmended(t)
	withGit(t, func(a []string) ([]byte, error, bool) {
		return nil, nil, a[0] == "log" && slices.Contains(a, "-g") && a[len(a)-1] == "HEAD"
	})
	v := rfJudge(root, base)
	if len(v.unread) != 1 || v.unread[0] != "branch ledger not read against the push: HEAD has no reflog to say what this branch held" || len(v.removed) != 0 {
		t.Errorf("unread %q removed %q", v.unread, removedOf(v))
	}
}

// A reflog whose oldest entry is a checkout ends there.
func TestAReflogThatEndsOnACheckoutIsRead(t *testing.T) {
	work, root, base, _ := rfAmended(t)
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	withGit(t, func(a []string) ([]byte, error, bool) {
		if a[0] == "log" && slices.Contains(a, "-g") && a[len(a)-1] == "HEAD" {
			return []byte(head + "\tcheckout: moving from main to feature\n"), nil, true
		}
		return nil, nil, false
	})
	// The branch's own reflog still says it was at the commit amended away.
	ciWant(t, rfJudge(root, base), "n.go:One  if with == nil")
}

// The reflog of HEAD is read back to the checkout that brought it here: over
// maxReflog entries without one it is UNREAD, at the bound exactly it is read.
func TestTheReflogOfHeadIsBounded(t *testing.T) {
	_, root, base, _ := rfAmended(t)
	t.Cleanup(func(old int) func() { return func() { maxReflog = old } }(maxReflog))
	// The base, the checkout that stayed on it, h.go, n.go, the amend.
	maxReflog = 5
	ciWant(t, rfJudge(root, base), "n.go:One  if with == nil")
	maxReflog = 4
	v := rfJudge(root, base)
	if len(v.unread) != 1 || v.unread[0] != "branch ledger not read against the push: the reflog of HEAD holds over 4 entries since its last checkout" || len(v.removed) != 0 {
		t.Errorf("unread %q removed %q", v.unread, removedOf(v))
	}
}

// The branch's own reflog is read whole, whatever HEAD did in between: a checkout
// away and back does not hide the amend. Over maxReflog entries it is UNREAD.
func TestTheReflogOfTheBranchIsReadWholeAndBounded(t *testing.T) {
	work, root, base, _ := rfAmended(t)
	gitIn(t, work, "checkout", "-q", "main")
	gitIn(t, work, "checkout", "-q", "feature")
	t.Cleanup(func(old int) func() { return func() { maxReflog = old } }(maxReflog))
	// Its creation, h.go, n.go, the amend.
	maxReflog = 4
	ciWant(t, rfJudge(root, base), "n.go:One  if with == nil")
	maxReflog = 3
	v := rfJudge(root, base)
	if len(v.unread) != 1 || v.unread[0] != "branch ledger not read against the push: the reflog of feature holds over 3 entries" || len(v.removed) != 0 {
		t.Errorf("unread %q removed %q", v.unread, removedOf(v))
	}
}

// A checkout that stays on its commit is the same line of work under another
// name: `checkout -b` after the amend does not hide it.
func TestABranchCreatedWhereHeadStoodInheritsWhatItHeld(t *testing.T) {
	work, _, _, _ := rfAmended(t)
	gitIn(t, work, "checkout", "-q", "-b", "renamed")
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// ⛔ A detached HEAD has no branch reflog; its own is read all the same.
func TestADetachedHeadIsReadFromItsOwnReflog(t *testing.T) {
	work, _, _, _ := rfAmended(t)
	gitIn(t, work, "checkout", "-q", "--detach")
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// A branch that stood for a moment on another branch's head was never at that
// branch's EARLIER commits: a guard the other branch swept and removed itself is
// not this push's.
func TestACommitTheBranchNeverStoodAtIsNotItsOwn(t *testing.T) {
	work := ciRepo(t)
	mine := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "checkout", "-q", "-b", "other", "main")
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciNone)
	gitIn(t, work, "checkout", "-q", "feature")
	gitIn(t, work, "reset", "-q", "--hard", "other")
	gitIn(t, work, "reset", "-q", "--hard", mine)
	ciWant(t, judged(t, work))
}

// rfRebased is a branch rebased over a base that deleted a swept guard of o.go
// since: the commit the rebase dropped holds that guard, from the base of its day.
func rfRebased(t *testing.T) (work, root, base, old string) {
	t.Helper()
	work = removalRepo(t, map[string]string{"o.go": ciBaseDraft}, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
	ciFiled(t, work, "o.go", ciBaseDraft)
	old = strings.TrimSpace(gitIn(t, work, "rev-parse", "main"))
	gitIn(t, work, "checkout", "-q", "main")
	ciCommit(t, work, "o.go", ciBase)
	gitIn(t, work, "push", "-q", "origin", "main")
	gitIn(t, work, "checkout", "-q", "feature")
	gitIn(t, work, "rebase", "-q", "main")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	if base == old {
		t.Fatalf("the base did not move: %s", base)
	}
	return work, rootOf(t, work), base, old
}

// What a dropped commit held is counted over what IT started from: a guard the
// base deleted since is no removal of the branch rebased over it.
func TestAGuardTheBaseDeletedSinceIsNotRemovedByARebase(t *testing.T) {
	work, _, _, _ := rfRebased(t)
	ciWant(t, judged(t, work))
}

// The same branch, which then drops a swept guard of its own by an amend: refused.
func TestAGuardOfTheBranchDroppedAfterARebaseIsRefused(t *testing.T) {
	work, _, _, _ := rfRebased(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// ⛔ The tree a dropped commit started from, when it cannot be read: UNREAD.
func TestTheStartOfADroppedCommitThatCannotBeReadIsUnread(t *testing.T) {
	// rfRebased no longer asks: its dropped commit did not change o.go, which is
	// then as the base's history left it. A commit that held the guard itself asks.
	work, root, base := dbSquashed(t)
	ciWant(t, rfJudge(root, base))
	old := strings.TrimSpace(gitIn(t, work, "rev-parse", base+"~2"))
	cuRefuse(t, func(a []string) bool { return a[0] == "ls-tree" && slices.Contains(a, old) })
	v := rfJudge(root, base)
	if len(v.unread) != 1 || v.unread[0] != "branch ledger not read against the push: git said no" || len(v.removed) != 0 {
		t.Errorf("unread %q removed %q failed %q", v.unread, removedOf(v), v.failed)
	}
}
