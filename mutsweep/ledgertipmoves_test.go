package main

import (
	"strings"
	"testing"
)

// A tip that excuses the dropped commit, judged for a push that also renames a
// guarded function: the push's own renames are applied to both sides of the count
// before the copies are compared, and the squash-merged guard is still not a
// removal of this push.
func TestARenameInThePushDoesNotRefuseTheGuardOfASquashMergedBranch(t *testing.T) {
	work := lbSquashed(t, true)
	two := strings.ReplaceAll(ciGuarded, "One", "Two")
	three := strings.ReplaceAll(ciGuarded, "One", "Three")
	ciCommit(t, work, "q.go", two)
	ciSweep(t, work, "q.go", two)
	ciCommit(t, work, "q.go", three)
	ciWant(t, judged(t, work))
}
