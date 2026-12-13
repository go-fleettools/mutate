package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// go-vcs/gitproto, 2026-12-10 (mutate v0.24.0): a branch had held a guard in
// refs_files.go and deleted it again before its pull request (#40) was
// squash-merged. A branch cut afterwards from origin/main was refused for that
// removal, which the push does not make: the guard is absent at its merge base, and
// the branch that held it was pushed (and judged) long ago.

// lbSquashed is a branch that committed a swept guard and deleted it again, was
// pushed, then squash-merged by another clone (main moves on without the guard ever
// being in its history), and whose clone then went on from the new origin/main.
// pushed says whether the branch had reached the remote.
func lbSquashed(t *testing.T, pushed bool) string {
	t.Helper()
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciNone)
	if pushed {
		gitIn(t, work, "push", "-q", "origin", "feature")
	}
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	ciPut(t, other, "h.go", "package g\n\nfunc H() int { return 1 }\n")
	ciCommit(t, other, "n.go", ciNone) // the squash: the guard was never in main
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	return work
}

// A guard only a branch held, that the branch deleted before it was squash-merged,
// is not removed by the push of a branch cut afterwards.
func TestAGuardOfAPushedBranchSquashMergedIsNotRemovedByTheNextBranch(t *testing.T) {
	ciWant(t, judged(t, lbSquashed(t, true)))
}

// ⛔ A draft never pushed is still a refusal (the 12th recurrence): the guard was
// swept, deleted, and no push ever judged it.
func TestAGuardNeverPushedAndDeletedBeforeAResetIsStillRefused(t *testing.T) {
	ciWant(t, judged(t, lbSquashed(t, false)), "n.go:One")
}

// ⛔ The converse: a guard the merge base holds and the branch deletes is refused.
func TestAGuardPresentAtTheMergeBaseAndDeletedByThePushIsRefused(t *testing.T) {
	work := removalRepo(t, map[string]string{"o.go": ciBaseDraft}, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
	ciFiled(t, work, "o.go", ciBaseDraft)
	ciCommit(t, work, "o.go", ciBase)
	ciWant(t, judged(t, work), "o.go:O")
}

// ⛔ A pushed branch amended to delete its guard, still on the base it started
// from, is a removal of this push.
func TestAGuardOfAPushedBranchAmendedAwayOnItsBaseIsRefused(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "push", "-q", "origin", "feature")
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "guard")
	ciWant(t, judged(t, work), "n.go:One")
}

// ⛔ Whether a remote-tracking branch holds a dropped commit, when git cannot say:
// UNREAD, never a dropped commit read as pushed.
func TestAPushedDroppedCommitGitCannotSayIsUnread(t *testing.T) {
	work := lbSquashed(t, true)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	root := rootOf(t, work)
	ciWant(t, rfJudge(root, base))
	cuRefuse(t, func(a []string) bool { return a[0] == "for-each-ref" && slices.Contains(a, "refs/remotes") })
	dbWantUnread(t, rfJudge(root, base), "git said no")
}

// ⛔ How far the dropped commit started behind the base, when git cannot say:
// UNREAD, never a removal judged or excused.
func TestAPushedDroppedCommitWhoseDistanceGitCannotReadIsUnread(t *testing.T) {
	work := lbSquashed(t, true)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	root := rootOf(t, work)
	ciWant(t, rfJudge(root, base))
	cuRefuse(t, func(a []string) bool { return a[0] == "rev-list" && slices.Contains(a, "--count") })
	dbWantUnread(t, rfJudge(root, base), "git said no")
}

// ⛔ The tree of the dropped commit, read again to count its copies under the names
// it holds, when git cannot read it THEN: UNREAD, never a count of nothing. Only the
// reads after the distance was taken are refused: the earlier ones would make the
// push UNREAD whether or not this one is checked.
func TestAPushedDroppedCommitWhoseOwnTreeGitCannotReadAgainIsUnread(t *testing.T) {
	work := lbSquashed(t, true)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	root := rootOf(t, work)
	ciWant(t, rfJudge(root, base))
	// The first tree read once the distance is taken is the dropped commit's own;
	// the remote tip's is read after git said which tips hold it.
	counted, refused := false, false
	cuRefuse(t, func(a []string) bool {
		if a[0] == "rev-list" && slices.Contains(a, "--count") {
			counted = true
		}
		if counted && !refused && a[0] == "ls-tree" {
			refused = true
			return true
		}
		return false
	})
	dbWantUnread(t, rfJudge(root, base), "git said no")
}

// ⛔ The tree of a remote tip that holds the dropped commit, when git cannot read it:
// UNREAD, never that tip read as a tree without the guard (a removal excused).
func TestAPushedDroppedCommitWhoseRemoteTipTreeGitCannotReadIsUnread(t *testing.T) {
	work := lbSquashed(t, true)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	root := rootOf(t, work)
	// A tip nobody else reads: a commit on top of the pushed branch, which the
	// branch's own remote-tracking ref is moved to as a fetch would. Only ITS tree is
	// refused: any other read failing would make the push UNREAD whether or not this
	// one is checked.
	tip := strings.TrimSpace(gitIn(t, work, "commit-tree", "-p", "origin/feature", "-m", "tip", "origin/feature^{tree}"))
	gitIn(t, work, "update-ref", "-m", "fetch origin: fast-forward", "refs/remotes/origin/feature", tip)
	ciWant(t, rfJudge(root, base))
	cuRefuse(t, func(a []string) bool { return a[0] == "ls-tree" && slices.Contains(a, tip) })
	dbWantUnread(t, rfJudge(root, base), "git said no")
}

// ⛔ A pushed branch whose guard a LATER pushed commit deleted, reset to the base it
// started from and pushed again: the dropped commits started from the base of today,
// so the deletion is this push's, not an old push's (the tip's removal is no excuse).
func TestAGuardOfAPushedBranchDeletedThenResetToItsBaseIsRefused(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciNone)
	gitIn(t, work, "push", "-q", "origin", "feature")
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	ciWant(t, judged(t, work), "n.go:One")
}

// ⛔ A dropped commit that started from a commit AHEAD of the base of this push is not
// answered by a tip that removed its guard: its removal is this push's.
func TestAGuardOfAPushedBranchStartedAheadOfTheBaseIsRefused(t *testing.T) {
	work := ciRepo(t)
	old := strings.TrimSpace(gitIn(t, work, "rev-parse", "origin/main"))
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	ciCommit(t, other, "m.go", "package g\n\nfunc M() int { return 1 }\n")
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "rebase", "-q", "origin/main")
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciNone)
	gitIn(t, work, "push", "-q", "origin", "feature")
	gitIn(t, work, "reset", "-q", "--hard", old)
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	ciWant(t, judged(t, work), "n.go:One")
}
