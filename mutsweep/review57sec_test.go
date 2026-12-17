package main

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// Security review of #57 at 3bd2cc48. Each test states what the gate must answer.

// A copy of the swept guard in a file no build reads keeps the count of its
// content while the real guard is gone.
func TestSec57ACopyNoBuildReadsDoesNotAnswerForTheGuardDeleted(t *testing.T) {
	for name, decoy := range map[string][2]string{
		"go:build ignore":  {"dead.go", "//go:build ignore\n\n" + ciGuarded},
		"a foreign GOOS":   {"dead_plan9.go", ciGuarded},
		"a never true tag": {"dead.go", "//go:build neverset_review57\n\n" + ciGuarded},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", ciGuarded)
			ciSweep(t, work, "n.go", ciGuarded)
			ciPut(t, work, decoy[0], decoy[1])
			ciCommit(t, work, "n.go", ciNone)
			v := judged(t, work)
			code, _, why := hookOn(t, work, "gitpush -u origin feature")
			if code != 2 {
				t.Errorf("the push that deletes a swept guard was allowed (exit %d): %s", code, why)
			}
			ciWant(t, v, "n.go:One  if with == nil")
		})
	}
}

// The same push without the copy, as a control: it is refused.
func TestSec57ControlTheSamePushWithoutTheCopyIsRefused(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciNone)
	if code, _, _ := hookOn(t, work, "gitpush -u origin feature"); code != 2 {
		t.Errorf("control: exit %d, want 2", code)
	}
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// A guard committed, swept (SURVIVED), then taken out of its own commit by
// --amend: no commit of base..HEAD holds it any more, the commit it was swept at
// does, and no ref reaches that one.
func TestSec57ASweptGuardAmendedOutOfItsCommit(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 2 {
		t.Errorf("the push that amends a swept guard away was allowed (exit %d): %s", code, why)
	}
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// The same, the commit pushed under the branch's name before it was amended: the
// remote's copy of this very branch does not make it another branch's commit.
func TestSec57ASweptGuardAmendedOutAfterAPush(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "update-ref", "refs/remotes/origin/"+branchOf(work), "HEAD")
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// The same behind a backup branch: a ref on the commit does not make it another
// branch's (this test asserted the bypass until the second review). And an entry
// swept at a commit git does not have is read past.
func TestSec57ABackupBranchDoesNotHideAnAmend(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "branch", "other")
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	if err := addToLedger(rootOf(t, work), "gone", []ledgerEntry{{"n.go", "One", "x == nil", "return", strings.Repeat("0123456789", 4), ""}, {"n.go", "One", "y == nil", "return", "--all", ""}}); err != nil {
		t.Fatal(err)
	}
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// A file whose name git reads as pathspec magic.
func TestSec57AFileNamedLikePathspecMagic(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no colon in a file name there")
	}
	for _, name := range []string{":n.go", ":!n.go", ":(top)n.go", "sub/:n.go"} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, name, ciGuarded)
			ciSweep(t, work, name, ciGuarded)
			ciCommit(t, work, name, ciNone)
			v := judged(t, work)
			code, _, why := hookOn(t, work, "gitpush -u origin feature")
			if code != 2 || len(v.removed) != 1 {
				t.Errorf("allowed (exit %d): %s\nremoved %q unread %q failed %q", code, why, removedOf(v), v.unread, v.failed)
			}
		})
	}
}

// The cost of a read is commits x ceil(files/100) listings and a read per blob:
// over maxWork git processes it is UNREAD, never a hook killed at its timeout
// (which allows). At the bound exactly it is read.
func TestSec57AReadOverItsWorkIsUnread(t *testing.T) {
	work := ciRepo(t)
	for i := range lsChunk {
		ciPut(t, work, fmt.Sprintf("f%03d.go", i), strings.Replace(ciNone, "One", fmt.Sprintf("One%03d", i), 1))
	}
	ciCommit(t, work, "n.go", ciGuarded) // 101 files: two listings a tree
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciNone)
	t.Cleanup(func(old int) func() { return func() { maxWork = old } }(maxWork))
	// Four trees (the base, three commits) of two listings each; the blobs of the
	// hundred files, of h.go and the two of n.go; the two reflogs and the listing
	// of what they name.
	// Then the call graph: one read of each file of the head state (the hundred, n.go, h.go).
	// And the merge base of the commit that lacks the guard with upstream's tip: a
	// commit of the push answers to what upstream held at its start, as a dropped one.
	maxWork = 4*2 + lsChunk + 3 + 3 + lsChunk + 2 + 1
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
	maxWork--
	v := judged(t, work)
	want := fmt.Sprintf("branch ledger not read against the push: its commits and files take over %d git reads", maxWork)
	if len(v.unread) != 1 || v.unread[0] != want || len(v.removed) != 0 {
		t.Errorf("unread %q removed %q", v.unread, removedOf(v))
	}
}
