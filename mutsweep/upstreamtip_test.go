package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// What the remote's default branch reaches is upstream's, and the branches that
// stand on a commit of the push are the same work (droppedCommits).

// utMoved is ciRepo whose default branch moved on since, adding a swept guard to
// o.go: feature still starts from the base of before.
func utMoved(t *testing.T) (work, mine string) {
	t.Helper()
	work = ciRepo(t)
	mine = strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "checkout", "-q", "main")
	ciCommit(t, work, "o.go", ciBaseDraft)
	ciFiled(t, work, "o.go", ciBaseDraft)
	gitIn(t, work, "push", "-q", "origin", "main")
	gitIn(t, work, "checkout", "-q", "feature")
	return work, mine
}

// A branch reset to the new upstream and back was at an upstream commit: no
// commit of its own was dropped.
func TestABranchResetToUpstreamAndBackIsClean(t *testing.T) {
	work, mine := utMoved(t)
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	gitIn(t, work, "reset", "-q", "--hard", mine)
	ciWant(t, judged(t, work))
}

// A commit made over the new upstream, which edits the very file upstream's guard
// is in, and is then abandoned: the guard is what it started from, upstream's.
func TestACommitOverANewerUpstreamThatEditsItsFileIsClean(t *testing.T) {
	work, mine := utMoved(t)
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "o.go", ciBaseDraft+"\nfunc P() int { return 2 }\n")
	gitIn(t, work, "reset", "-q", "--hard", mine)
	ciWant(t, judged(t, work))
}

// ⛔ The same commit, holding a swept guard of the branch's own: dropped, refused.
func TestAGuardOfTheBranchDroppedOverANewerUpstreamIsRefused(t *testing.T) {
	work, mine := utMoved(t)
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "reset", "-q", "--hard", mine)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// ⛔ Whichever answer about the refs is missing, the push is UNREAD.
func TestTheRefsThatCannotBeReadAreUnread(t *testing.T) {
	for name, tc := range map[string]struct {
		pick func(a []string) bool
		want string
	}{
		"the name of the branch": {
			func(a []string) bool { return a[0] == "rev-parse" && slices.Contains(a, "--symbolic-full-name") },
			"git said no",
		},
		"the branches on the push": {
			func(a []string) bool { return a[0] == "for-each-ref" },
			"git said no",
		},
		"the default branch of the remote": {
			func(a []string) bool { return a[0] == "rev-parse" && slices.Contains(a, "--verify") },
			"no origin/HEAD, origin/main or origin/master to say what upstream holds",
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, root, base, _ := rfAmended(t)
			if v := rfJudge(root, base); len(v.removed) != 1 || len(v.unread) != 0 {
				t.Fatalf("control: removed %q unread %q", removedOf(v), v.unread)
			}
			cuRefuse(t, tc.pick)
			v := rfJudge(root, base)
			if len(v.unread) != 1 || v.unread[0] != "branch ledger not read against the push: "+tc.want || len(v.removed) != 0 {
				t.Errorf("unread %q removed %q failed %q", v.unread, removedOf(v), v.failed)
			}
		})
	}
}

// The default branch is read as baseOf reads it: origin/main where the clone has
// no origin/HEAD.
func TestTheDefaultTipFallsBackAsTheBaseDoes(t *testing.T) {
	work, _, _ := cuHeld(t)
	main := strings.TrimSpace(gitIn(t, work, "rev-parse", "origin/main"))
	for _, missing := range []string{"origin/HEAD", "origin/HEAD origin/main"} {
		t.Run(missing, func(t *testing.T) {
			withGit(t, func(a []string) ([]byte, error, bool) {
				if a[0] != "rev-parse" || !slices.Contains(a, "--verify") {
					return nil, nil, false
				}
				ref := strings.TrimSuffix(a[len(a)-1], "^{commit}")
				if slices.Contains(strings.Fields(missing), ref) {
					return nil, errors.New("git said no"), true
				}
				return []byte(main + "\n"), nil, true
			})
			if tip, err := defaultTip(rootOf(t, work)); err != nil || tip != main {
				t.Errorf("%q, %v", tip, err)
			}
		})
	}
}

// ⛔ A local branch standing on a commit of the push is read whole, and bounded as
// the checked-out one is: a backup branch on the amended commit, HEAD on another
// branch made there from elsewhere.
func TestABranchStandingOnThePushIsReadWholeAndBounded(t *testing.T) {
	work, _, _, _ := rfAmended(t)
	gitIn(t, work, "checkout", "-q", "main")
	gitIn(t, work, "checkout", "-q", "-b", "again", "feature")
	ciCommit(t, work, "h.go", "package g\n\nfunc H() int { return 3 }\n")
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
	t.Cleanup(func(old int) func() { return func() { maxReflog = old } }(maxReflog))
	// feature: its creation, h.go, n.go, the amend.
	maxReflog = 3
	v := judged(t, work)
	if len(v.unread) != 1 || v.unread[0] != "branch ledger not read against the push: the reflog of feature holds over 3 entries" || len(v.removed) != 0 {
		t.Errorf("unread %q removed %q", v.unread, removedOf(v))
	}
}

// A branch standing outside the push is another branch: its dropped commits are
// not this push's.
func TestABranchStandingOutsideThePushIsNotRead(t *testing.T) {
	work, _, _, _ := rfAmended(t)
	gitIn(t, work, "checkout", "-q", "-b", "next", "main")
	ciCommit(t, work, "h.go", "package g\n\nfunc H() int { return 3 }\n")
	ciWant(t, judged(t, work))
}
