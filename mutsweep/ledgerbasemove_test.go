package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The fifth review of #57, the other side of its finding: a move is not followed
// ONTO a name the base holds either. The first commit adds One with a swept guard
// and takes the base function O out; the next deletes One and puts O back as the
// base has it. Read as "One moved to O", the swept guard of One was held by a
// copy that is the base's own, and nothing was refused.
func TestR5ABranchFunctionIsNotFollowedOntoANameTheBaseHolds(t *testing.T) {
	work := r5Repo(t)
	ciPut(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciPut(t, work, "o.go", "package g\n\nfunc Other() int { return 1 }\n")
	ciCommit(t, work, "n.go", ciGuarded)
	ciWant(t, judged(t, work)) // the guard is held: nothing removed yet
	if err := os.Remove(filepath.Join(work, "n.go")); err != nil {
		t.Fatal(err)
	}
	ciCommit(t, work, "o.go", r5Base)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}
