package main

import (
	"strings"
	"testing"
)

// ⛔ A tip whose reflog does not say git put it there excuses nothing, though it
// holds the dropped commit and holds a tree without the guard: the same tip moved as
// a fetch moves it is the control (the test of the remote tip's tree).
func TestATipMovedByAPlainUpdateRefDoesNotExcuseAGuard(t *testing.T) {
	work := lbSquashed(t, false) // the draft was never pushed: nothing git wrote holds it
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	root := rootOf(t, work)
	draft := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD@{2}"))
	gitIn(t, work, "update-ref", "-m", "by hand", "refs/remotes/origin/feature", draft)
	ciWant(t, rfJudge(root, base), "n.go:One")
}
