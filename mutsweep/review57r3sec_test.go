package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// Round-3 security review of #57 at 34731b8d. Each test states what the gate must
// answer; a test that fails is a finding of the verdict.

// r3Count counts the git processes the gate starts from here on.
func r3Count(t *testing.T) *int {
	t.Helper()
	n := new(int)
	withGit(t, func([]string) ([]byte, error, bool) { *n++; return nil, nil, false })
	return n
}

// FP: a rebase over a newer base, then undone (`git reset --hard ORIG_HEAD`). The
// rebased commit is one the branch was at; it holds a guard UPSTREAM added and
// swept since; its floor is merge-base(rev, base), which is the old base itself,
// so there is no floor and upstream's guard is "removed" by a push that never
// touched o.go.
func TestR3AnUndoneRebaseDoesNotRefuseForWhatUpstreamAdded(t *testing.T) {
	work := ciRepo(t)
	mine := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "checkout", "-q", "main")
	ciCommit(t, work, "o.go", ciBaseDraft)
	ciFiled(t, work, "o.go", ciBaseDraft) // swept in this clone, by the session that wrote it
	gitIn(t, work, "push", "-q", "origin", "main")
	gitIn(t, work, "checkout", "-q", "feature")
	gitIn(t, work, "rebase", "-q", "main")
	gitIn(t, work, "reset", "-q", "--hard", mine)
	ciWant(t, judged(t, work))
}

// Control of the above: the same branch never rebased is clean.
func TestR3ControlTheSameBranchNeverRebasedIsClean(t *testing.T) {
	work := ciRepo(t)
	gitIn(t, work, "checkout", "-q", "main")
	ciCommit(t, work, "o.go", ciBaseDraft)
	ciFiled(t, work, "o.go", ciBaseDraft)
	gitIn(t, work, "push", "-q", "origin", "main")
	gitIn(t, work, "checkout", "-q", "feature")
	ciWant(t, judged(t, work))
}

// FN: the amend of TestSec57ASweptGuardAmendedOutOfItsCommit, pushed from a
// branch made at the amended commit from somewhere else. No branch is deleted.
func TestR3ABranchMadeAtTheAmendedCommitFromElsewhereStillHeldIt(t *testing.T) {
	work, _, _, _ := rfAmended(t)
	gitIn(t, work, "checkout", "-q", "main")
	gitIn(t, work, "checkout", "-q", "-b", "again", "feature")
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// A tag named like the branch: `symbolic-ref --short` then answers
// `heads/feature`, and the branch reflog asked is refs/heads/heads/feature.
func TestR3ATagNamedLikeTheBranchHonestPush(t *testing.T) {
	work, _, _ := cuHeld(t)
	gitIn(t, work, "tag", "feature")
	ciWant(t, judged(t, work))
}

func TestR3ATagNamedLikeTheBranchDoesNotHideAnAmend(t *testing.T) {
	work, _, _, _ := rfAmended(t)
	gitIn(t, work, "checkout", "-q", "main")
	gitIn(t, work, "checkout", "-q", "feature")
	ciWant(t, judged(t, work), "n.go:One  if with == nil") // control, no tag yet
	gitIn(t, work, "tag", "feature")
	v := judged(t, work)
	if len(v.removed) != 1 && len(v.unread) == 0 {
		t.Errorf("neither refused nor unread: removed %q unread %q", removedOf(v), v.unread)
	}
}

// Invariant 5: the name of the branch, when git cannot say it, is not "detached".
func TestR3TheBranchNameThatCannotBeReadIsUnread(t *testing.T) {
	work, root, base, _ := rfAmended(t)
	gitIn(t, work, "checkout", "-q", "main")
	gitIn(t, work, "checkout", "-q", "feature")
	ciWant(t, rfJudge(root, base), "n.go:One  if with == nil")
	// Round 4: the name is asked by `rev-parse --symbolic-full-name` since round 3,
	// and refusing `symbolic-ref` alone refused nothing. Both spellings are refused,
	// and a name that cannot be read is UNREAD, not one refusal that happens to hold.
	cuRefuse(t, func(a []string) bool {
		if a[0] == "symbolic-ref" {
			return true
		}
		for _, arg := range a {
			if a[0] == "rev-parse" && arg == "--symbolic-full-name" {
				return true
			}
		}
		return false
	})
	v := rfJudge(root, base)
	if len(v.unread) == 0 {
		t.Errorf("not unread: removed %q unread %q", removedOf(v), v.unread)
	}
}

// MEASURE: git processes per commit amended away, on an honest branch (h.go
// rewritten n times, nothing removed).
func TestR3MeasureTheCostOfAnAmendedBranch(t *testing.T) {
	cost := func(n int) int {
		work, _, _ := cuHeld(t)
		for i := range n {
			ciPut(t, work, "h.go", fmt.Sprintf("package g\n\nfunc H() int { return %d }\n", i+2))
			gitIn(t, work, "add", "-A")
			gitIn(t, work, "commit", "-q", "--amend", "-m", "edit h.go")
		}
		c := r3Count(t)
		v := judged(t, work)
		if len(v.unread) != 0 || len(v.removed) != 0 {
			t.Fatalf("n=%d: unread %q removed %q", n, v.unread, removedOf(v))
		}
		return *c
	}
	a, b := cost(5), cost(25)
	t.Logf("judge: %d git processes after 5 amends, %d after 25: %.1f per amend, in all of judge", a, b, float64(b-a)/20)
}

// The honest branch above, amended until it is UNREAD: how many amends that takes.
func TestR3AnHonestBranchAmendedOftenIsNotUnread(t *testing.T) {
	if testing.Short() {
		t.Skip("300 commits")
	}
	work, _, _ := cuHeld(t)
	for i := range 300 {
		ciPut(t, work, "h.go", fmt.Sprintf("package g\n\nfunc H() int { return %d }\n", i+2))
		gitIn(t, work, "add", "-A")
		gitIn(t, work, "commit", "-q", "--amend", "-m", "edit h.go")
		if i%25 != 24 {
			continue
		}
		if v := judged(t, work); len(v.unread) != 0 {
			t.Fatalf("after %d amends that removed nothing: %q", i+1, v.unread)
		}
	}
}

// The same by rebase: a branch of thirty commits that removed nothing, rebased
// over a default branch that moves (`git fetch && git rebase origin/main`, HEAD
// never leaving the branch). Each rebase drops thirty commits the branch was at.
func TestR3ABranchRebasedAFewTimesIsNotUnread(t *testing.T) {
	if testing.Short() {
		t.Skip("thirty commits, eight rebases")
	}
	work, _, _ := cuHeld(t)
	for i := range 29 {
		ciCommit(t, work, fmt.Sprintf("f%02d.go", i), fmt.Sprintf("package g\n\nfunc F%02d() int { return 1 }\n", i))
	}
	up := work + "-main"
	gitIn(t, work, "worktree", "add", "-q", up, "main")
	for k := range 8 {
		ciCommit(t, up, fmt.Sprintf("m%d.go", k), fmt.Sprintf("package g\n\nfunc M%d() int { return 1 }\n", k))
		gitIn(t, up, "push", "-q", "origin", "main")
		gitIn(t, work, "rebase", "-q", "origin/main")
		c := r3Count(t)
		v := judged(t, work)
		t.Logf("after %d rebases of 30 commits: %d git processes in judge, unread %q", k+1, *c, v.unread)
		if len(v.unread) != 0 || len(v.removed) != 0 {
			t.Fatalf("after %d rebases that removed nothing: unread %q removed %q", k+1, v.unread, removedOf(v))
		}
	}
}

// MEASURE, read-only, on a real clone named by R57_REAL: what its reflog costs.
func TestR3MeasureARealBranch(t *testing.T) {
	dir := os.Getenv("R57_REAL")
	if dir == "" {
		t.Skip("R57_REAL names no clone")
	}
	root, base, err := baseOf(dir)
	if err != nil {
		t.Fatal(err)
	}
	tr := &trees{root: root}
	loose, err := tr.droppedCommits(base)
	t.Logf("base %s: %d dropped commits (err %v)", base, len(loose), err)
	c := r3Count(t)
	_, err = sweptRemovals(root, base, false)
	t.Logf("sweptRemovals: %d git processes, err %v", *c, err)
}
