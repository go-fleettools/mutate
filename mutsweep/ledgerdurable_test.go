package main

import (
	"fmt"
	"strings"
	"testing"
)

// Review of #71 at 772eeb6 (reviewer agent, round 4): the excuse of a pushed draft
// had to outlive the push that rewrites the branch, and the remote-tracking tips
// were read too loosely. Each test states what the gate should answer.

// ⛔ A branch squash-merged and reused is force-pushed once (the push that follows
// the reset), and its remote-tracking ref then points at a commit that no longer
// holds the drafts. The NEXT push is not a removal of the drafts' guard either: the
// reflog of the ref still says git put a commit that held them there.
func TestASecondPushAfterASquashResetStillExcusesTheDraftsGuard(t *testing.T) {
	work := lbSquashed(t, true)
	gitIn(t, work, "push", "-q", "--force", "origin", "feature")
	ciCommit(t, work, "q.go", "package g\n\nfunc Q() int { return 1 }\n")
	ciWant(t, judged(t, work))
}

// ⛔ The converse, and the known limit: once the remote branch is deleted and
// pruned, git deletes the reflog of its remote-tracking ref with it. Nothing then
// says that a commit holding the drafts was ever pushed, which is what a draft that
// was never pushed looks like (the 12th recurrence). The push is refused, and the
// trailer of its author lifts it.
func TestAPrunedRemoteBranchHoldsNoWitnessAndTheGuardIsRefused(t *testing.T) {
	work := lbSquashed(t, true)
	gitIn(t, work, "push", "-q", "origin", "--delete", "feature")
	gitIn(t, work, "fetch", "-q", "--prune", "origin")
	ciWant(t, judged(t, work), "n.go:One")
}

// ⛔ A branch whose name a tag also has: `--abbrev-ref` says `heads/feature`, and no
// tip was found.
func TestATagOfTheNameOfTheBranchDoesNotHideItsRemoteTips(t *testing.T) {
	work := lbSquashed(t, true)
	gitIn(t, work, "tag", "feature", "HEAD")
	ciWant(t, judged(t, work))
}

// ⛔ A tip that only MOVED the guard (to Two, in the same file) holds as many copies
// of it as the draft did, and excuses none: the whole-tree count caps what a
// function's own count says it lost. Without the cap the guard of One is excused
// although the tip still holds it, in Two.
func TestATipThatOnlyMovedTheGuardExcusesNoneOfIt(t *testing.T) {
	moved := "package g\n\nimport \"errors\"\n\nfunc One(with *int) error {\n\treturn nil\n}\n\n" +
		"func Two(with *int) error {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n"
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", moved)
	gitIn(t, work, "push", "-q", "origin", "feature")
	other := s3Other(t, work)
	ciCommit(t, other, "n.go", moved) // the squash
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	ciWant(t, judged(t, work), "n.go:One")
}

// ⛔ `refs/remotes/o/p/feature` is the branch `feature` of the remote `o/p`, never
// the branch `p/feature` of the remote `o`, whatever the first "/" says.
func TestARemoteWhoseNameHoldsASlashIsNotTheTipOfAnotherBranch(t *testing.T) {
	work := lbSquashed(t, true)
	url := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	gitIn(t, work, "remote", "add", "o/p", url)
	gitIn(t, work, "fetch", "-q", "o/p")
	gitIn(t, work, "update-ref", "-d", "refs/remotes/origin/feature")
	gitIn(t, work, "branch", "-m", "feature", "p/feature")
	ciWant(t, judged(t, work), "n.go:One")
}

func TestOwnTipReadsTheRemoteNamesNotTheFirstSlash(t *testing.T) {
	for _, c := range []struct {
		ref, branch string
		remotes     []string
		want        bool
	}{
		{"refs/remotes/origin/feature", "feature", []string{"origin"}, true},
		{"refs/remotes/origin/p/feature", "p/feature", []string{"origin"}, true},
		{"refs/remotes/o/p/feature", "p/feature", []string{"o/p"}, false},
		{"refs/remotes/o/p/feature", "feature", []string{"o/p"}, true},
		{"refs/remotes/o/p/feature", "feature", []string{"o", "o/p"}, false},
		{"refs/remotes/o/p/feature", "p/feature", []string{"o", "o/p"}, false},
		{"refs/remotes/origin/other", "feature", []string{"origin"}, false},
		{"refs/remotes/stranger/feature", "feature", []string{"origin"}, false},
		{"refs/heads/origin/feature", "feature", []string{"origin"}, false},
		{"refs/remotes/origin/feature", "feature", []string{""}, false},
		{"origin/feature", "feature", []string{"origin"}, false}, // not under refs/remotes at all
	} {
		if got := ownTip(c.ref, c.branch, c.remotes); got != c.want {
			t.Errorf("ownTip(%q, %q, %q) = %t, want %t", c.ref, c.branch, c.remotes, got, c.want)
		}
	}
}

func TestGitWroteRefKnowsTheSubjectsOfFetchPullAndPush(t *testing.T) {
	for subject, want := range map[string]bool{
		"fetch origin: fast-forward":          true,
		"fetch: storing head":                 true,
		"pull: fast-forward":                  true,
		"update by push":                      true,
		"":                                    false,
		"reset: moving to origin/main":        false,
		"branch: Created from HEAD":           false,
		" fetch":                              false,
		"update-ref: refs/remotes/origin/foo": false,
	} {
		if got := gitWroteRef(subject); got != want {
			t.Errorf("gitWroteRef(%q) = %t, want %t", subject, got, want)
		}
	}
}

// ⛔ A tip holding hundreds of commits beyond the default branch is read by the
// questions asked of it, never by listing them: the list is as long as the tip is,
// and git's output is capped (maxGitOut), so a listing makes an honest push UNREAD.
func TestATipHoldingManyCommitsIsNotListed(t *testing.T) {
	work := lbSquashed(t, true)
	other := s3Other(t, work)
	gitIn(t, other, "checkout", "-q", "feature")
	for i := range 200 {
		gitIn(t, other, "commit", "-q", "--allow-empty", "-m", fmt.Sprint("c", i))
	}
	gitIn(t, other, "push", "-q", "origin", "feature")
	gitIn(t, work, "fetch", "-q", "origin")
	t.Cleanup(func(old int) func() { return func() { maxGitOut = old } }(maxGitOut))
	maxGitOut = 4096 // under the 200 commit names (8200 bytes), over every answer asked
	ciWant(t, judged(t, work))
}

// A tip a collaborator's `pull` wrote is a tip git wrote. The reflog is expired first,
// so the pull entry is the ONLY one holding the draft (the push entry would excuse it
// alone otherwise).
func TestATipWrittenByAPullExcusesTheDraftsGuard(t *testing.T) {
	work := lbSquashed(t, true)
	gitIn(t, work, "reflog", "expire", "--expire=now", "refs/remotes/origin/feature")
	other := s3Other(t, work)
	gitIn(t, other, "checkout", "-q", "feature")
	gitIn(t, other, "commit", "-q", "--allow-empty", "-m", "collab")
	gitIn(t, other, "push", "-q", "origin", "feature")
	t.Setenv("GIT_REFLOG_ACTION", "pull")
	gitIn(t, work, "fetch", "-q", "origin")
	ciWant(t, judged(t, work))
}

// Many honest tips are read at most maxTips at a time, newest first, and an older
// one excuses nothing.
func TestOnlyTheNewestTipsOfARefAreRead(t *testing.T) {
	work := lbSquashed(t, true)
	other := s3Other(t, work)
	gitIn(t, other, "checkout", "-q", "feature")
	t.Cleanup(func(old int) func() { return func() { maxTips = old } }(maxTips))
	maxTips = 2
	for i := range 3 {
		gitIn(t, other, "commit", "-q", "--allow-empty", "-m", fmt.Sprint("c", i))
		gitIn(t, other, "push", "-q", "-f", "origin", "feature")
		gitIn(t, work, "fetch", "-q", "origin")
	}
	// Each force-push below leaves the tip on a commit WITHOUT the drafts.
	for i := range 3 {
		gitIn(t, other, "checkout", "-q", "--orphan", fmt.Sprint("o", i))
		gitIn(t, other, "commit", "-q", "--allow-empty", "-m", fmt.Sprint("o", i))
		gitIn(t, other, "push", "-q", "-f", "origin", fmt.Sprint("o", i, ":feature"))
		gitIn(t, work, "fetch", "-q", "origin")
	}
	ciWant(t, judged(t, work), "n.go:One")
}
