package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Security review of #71, round 3 (head a96a6b6). Each test states what the gate
// should answer; a failure is the finding.

// s3Other is another clone of work's origin.
func s3Other(t *testing.T, work string) string {
	t.Helper()
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	return other
}

// s3MainMoves has other push an unrelated commit to main; work fetches, restarts
// on the new main and commits an unrelated file.
func s3MainMoves(t *testing.T, work, other string) {
	t.Helper()
	gitIn(t, other, "checkout", "-q", "main")
	ciCommit(t, other, "m.go", "package g\n\nfunc M() int { return 2 }\n")
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
}

// F1. The tip is read over the files THIS push and its dropped commits name. A
// collaborator's commit, fetched and never checked out, that moves One WITH its
// guard into a file none of them names, is read as a tip that holds fewer copies.
// origin/feature still holds the guard; the push drops it.
func TestSec3ATipThatMovedTheFunctionToAnUnnamedFileIsNoRemoval(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "push", "-q", "origin", "feature")
	other := s3Other(t, work)
	gitIn(t, other, "checkout", "-q", "feature")
	ciPut(t, other, "z.go", ciGuarded)
	ciCommit(t, other, "n.go", "package g\n")
	gitIn(t, other, "push", "-q", "origin", "feature")
	s3MainMoves(t, work, other)
	ciWant(t, judged(t, work), "n.go:One")
}

// F2. The most generous tip wins: ANOTHER remote branch that holds the dropped
// commit and deleted the guard excuses this branch, whose own remote tip still
// holds it (the case TestR71APushedGuardStillAtTheRemoteTip... refuses).
func TestSec3AnotherRemoteBranchThatDeletedTheGuardDoesNotExcuseThisOne(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "push", "-q", "origin", "feature")
	other := s3Other(t, work)
	gitIn(t, other, "checkout", "-q", "-b", "side", "origin/feature")
	ciCommit(t, other, "n.go", ciNone)
	gitIn(t, other, "push", "-q", "origin", "side")
	s3MainMoves(t, work, other)
	ciWant(t, judged(t, work), "n.go:One")
}

// F3. The stated trust limit, measured: no commit is forged. The draft's own
// deleting commit, never pushed, is named by one local ref under refs/remotes.
func TestSec3ALocalRefOnTheDraftsOwnDeletionDoesNotExcuseIt(t *testing.T) {
	work := ciRepo(t) // lbSquashed(t, false), spelled out so that it builds on main
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciNone)
	other := s3Other(t, work)
	ciCommit(t, other, "n.go", ciNone)
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	ciWant(t, judged(t, work), "n.go:One") // the control
	gone := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD@{2}"))
	gitIn(t, work, "update-ref", "refs/remotes/nowhere/x", gone)
	ciWant(t, judged(t, work), "n.go:One")
}

// F4. Cost: every dropped commit that holds an excused guard costs a rev-list, a
// for-each-ref and two ls-tree, none cached per commit. The squash case of the
// PR, with a longer branch, is UNREAD (refused, and no trailer lifts it).
func TestSec3ALongPushedBranchSquashMergedIsNotUnread(t *testing.T) {
	for _, n := range []int{10, 260} {
		work := ciRepo(t)
		ciCommit(t, work, "n.go", ciGuarded)
		ciSweep(t, work, "n.go", ciGuarded)
		for range n {
			gitIn(t, work, "commit", "-q", "--allow-empty", "-m", "e")
		}
		ciCommit(t, work, "n.go", ciNone)
		gitIn(t, work, "push", "-q", "origin", "feature")
		other := s3Other(t, work)
		ciCommit(t, other, "n.go", ciNone) // the squash
		gitIn(t, other, "push", "-q", "origin", "main")
		gitIn(t, work, "fetch", "-q", "origin")
		gitIn(t, work, "reset", "-q", "--hard", "origin/main")
		ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
		v := judged(t, work)
		if len(v.unread) != 0 || len(removedOf(v)) != 0 {
			t.Errorf("%d commits held the guard: removed %q unread %q", n, removedOf(v), v.unread)
		}
	}
}
