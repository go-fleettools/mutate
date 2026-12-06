package main

import (
	"strings"
	"testing"
)

// Security review, round 2, of #57 at d56f6443: the cases #57 itself opened
// (v0.22.0 refuses each of them). The cases v0.22.0 allows as well (a file no build
// reads, a guard left in a renamed dead function, `*.go -diff`) are not answered
// here.

// r2Refused asserts that the push is refused for One's swept guard, with no waiver.
func r2Refused(t *testing.T, work string) {
	t.Helper()
	v := judged(t, work)
	code, msg, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 2 || !strings.Contains(strings.Join(removedOf(v), "|"), "n.go:One") {
		t.Errorf("the push that removes One's swept guard: exit %d, removed %q unread %q failed %q refused %q\nstdout %s\nstderr %s",
			code, removedOf(v), v.unread, v.failed, v.refused, msg, why)
	}
}

// The amended commit no longer NAMES the file: the commits of base..HEAD do not
// list n.go, the commit the branch was at does.
func TestSec57R2AmendedOutWithItsFile(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "rm", "-q", "--", "n.go")
	ciPut(t, work, "m.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit m.go")
	r2Refused(t, work)
}

// The sweep ran on the bytes BEFORE their commit (the order the gate itself asks
// for). The entry names the parent, which the push still has: what the branch held
// is read from its reflog, never from the commit an entry was swept at.
func TestSec57R2SweptThenCommittedThenAmendedOut(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciGuarded)
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	r2Refused(t, work)
}

// A ref on the old commit (`git branch bak`, `git tag`, `git stash`) does not make
// it another branch's.
func TestSec57R2AmendedOutBehindABackupRef(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "branch", "bak")
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	r2Refused(t, work)
}

// The control of the case below: the removal is left in the working tree and
// committed by the pushing command itself. The working tree is read: refused,
// waiver or not.
func TestSec57R2ControlRemovalCommittedByThePushingCommand(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciPut(t, work, "n.go", ciNone)
	code, msg, why := hookOn(t, work, "git commit -qam squash && MUTSWEEP_SKIP=1 gitpush -u origin feature")
	if code != 2 || !strings.Contains(why, "refusal removed") {
		t.Errorf("exit %d\nstdout %s\nstderr %s", code, msg, why)
	}
}

// The same, the branch first reset to its base: base..HEAD is empty when the hook
// runs. The branch still held what its reflog says, and a removal is not waivable.
func TestSec57R2ResetToBaseThenCommitAndPushInOneCommand(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "reset", "-q", "--soft", "HEAD~2")
	ciPut(t, work, "n.go", ciNone)
	code, msg, why := hookOn(t, work, "git commit -qam squash && MUTSWEEP_SKIP=1 gitpush -u origin feature")
	if code != 2 || !strings.Contains(why, "refusal removed") {
		t.Errorf("exit %d\nstdout %s\nstderr %s", code, msg, why)
	}
}
