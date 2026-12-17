package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// mutate#83, from the review of #53 (case d): the upstream exclusion applies to the
// commits of the push as to the dropped ones. A push whose early commits predate a
// merge of main that took a guard out (or moved it) is not refused for that guard.

const (
	pupPad  = "\nfunc Pad() int {\n\treturn 1\n}\n"
	pupPad2 = "\nfunc Pad() int {\n\treturn 2\n}\n"
)

// pupMainMoves is a push on a base whose main holds n.go, with a commit of the push
// touching n.go (Pad only, the guard kept) and swept; then main takes the guard out
// and the branch merges main.
func pupMainMoves(t *testing.T, mainHolds bool) string {
	t.Helper()
	base := map[string]string{"o.go": ciBase}
	if mainHolds {
		base["n.go"] = ciGuarded + pupPad
	} else {
		base["n.go"] = ciNone + pupPad
	}
	work := removalRepo(t, base, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
	if mainHolds {
		ciCommit(t, work, "n.go", ciGuarded+pupPad2)
	} else {
		// The guard is the push's own, added and then taken out by it.
		ciCommit(t, work, "n.go", ciGuarded+pupPad)
		ciSweep(t, work, "n.go", ciGuarded)
		ciCommit(t, work, "n.go", ciNone+pupPad)
	}
	if mainHolds {
		ciSweep(t, work, "n.go", ciGuarded)
	}
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	if mainHolds {
		ciCommit(t, other, "n.go", ciNone+pupPad) // main's own change of the guard
	} else {
		ciCommit(t, other, "q.go", "package g\n\nfunc Q() int { return 1 }\n")
	}
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "merge", "-q", "--no-edit", "origin/main")
	return work
}

// A guard main held at the fork and then took out, in a file the push touched
// before it merged main, is main's removal, not the push's.
func TestAPushCommitBeforeAMergeOfMainIsNotRefusedForMainsChange(t *testing.T) {
	work := pupMainMoves(t, true)
	ciWant(t, judged(t, work))
}

// Control: a guard the push itself added and removed is still refused when main
// moved on meanwhile.
func TestAGuardTheOwnPushRemovedIsStillRefusedAfterAMergeOfMain(t *testing.T) {
	work := pupMainMoves(t, false)
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Fatalf("removed %q, want the guard the push took out", got)
	}
}
