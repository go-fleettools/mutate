package main

import (
	"strings"
	"testing"
)

// Round-4 security review of #57 at 7104e8d: the two tests of its finding D1,
// copied unchanged from the reviewer's file with the helper they use.

const r4H = "package g\n\nfunc H() int { return 7 }\n"

func r4Amend(t *testing.T, work, file, src string) {
	t.Helper()
	ciPut(t, work, file, src)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit "+file)
}

// The same refusal by an ordinary rebase over a default branch that moved.
func TestR4ARenamedFunctionOnARebasedBranchRemovesNothing(t *testing.T) {
	work, _, _ := cuHeld(t)
	ciCommit(t, work, "n.go", strings.ReplaceAll(ciGuarded, "func One(", "func Uno("))
	gitIn(t, work, "checkout", "-q", "main")
	ciCommit(t, work, "m.go", "package g\n\nfunc M() int { return 1 }\n")
	gitIn(t, work, "push", "-q", "origin", "main")
	gitIn(t, work, "checkout", "-q", "feature")
	ciWant(t, judged(t, work)) // control
	gitIn(t, work, "rebase", "-q", "origin/main")
	ciWant(t, judged(t, work))
}

// FP candidate: a function renamed by a commit of the push, which is then amended
// for another file. The dropped commit holds the guard under the new name.
func TestR4ARenamedFunctionInAnAmendedCommitRemovesNothing(t *testing.T) {
	work, _, _ := cuHeld(t)
	ciCommit(t, work, "n.go", strings.ReplaceAll(ciGuarded, "func One(", "func Uno("))
	ciWant(t, judged(t, work)) // control: the move is followed
	r4Amend(t, work, "h.go", r4H)
	ciWant(t, judged(t, work))
}
