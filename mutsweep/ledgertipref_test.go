package main

import (
	"strings"
	"testing"
)

// ⛔ A tip whose reflog does not say git put it there excuses nothing, though it
// holds the dropped commit and holds a tree without the guard: the same tip moved as
// a fetch moves it is the control (the test of the remote tip's tree).
func TestATipMovedByAPlainUpdateRefDoesNotExcuseAGuard(t *testing.T) {
	work := lbSquashed(t, true)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	root := rootOf(t, work)
	tip := strings.TrimSpace(gitIn(t, work, "commit-tree", "-p", "origin/feature", "-m", "tip", "origin/feature^{tree}"))
	gitIn(t, work, "update-ref", "refs/remotes/origin/feature", tip)
	ciWant(t, rfJudge(root, base), "n.go:One")
}
