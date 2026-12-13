package main

import (
	"strings"
	"testing"
)

// ⛔ A tip that holds a commit changing a file this push does not name excuses
// nothing: what that commit did to the guard cannot be read from here.
func TestATipWithACommitOnAFileThePushDoesNotNameDoesNotExcuseAGuard(t *testing.T) {
	work := lbSquashed(t, false) // no honest older entry of the ref may excuse it
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	root := rootOf(t, work)
	branch := branchOf(root)
	gitIn(t, work, "checkout", "-q", "-b", "scratch", "HEAD@{2}") // the draft that dropped the guard
	ciCommit(t, work, "z.go", "package g\n\nfunc Z() int { return 1 }\n")
	tip := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "checkout", "-q", branch)
	gitIn(t, work, "branch", "-q", "-D", "scratch")
	gitIn(t, work, "update-ref", "-m", "fetch origin: fast-forward", "refs/remotes/origin/feature", tip)
	ciWant(t, rfJudge(root, base), "n.go:One")
}
