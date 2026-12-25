package main

import (
	"fmt"
	"strings"
	"testing"
)

// Which dropped commits a remote-tracking tip holds is ONE git process per tip,
// whatever the number of dropped commits (one per pair was 1008 of the 1419 reads
// of a real push, and UNREAD).
func TestATipIsAskedOnceAboutAllTheDroppedCommits(t *testing.T) {
	root := t.TempDir()
	gitIn(t, root, "init", "-q", "-b", "main")
	commit := func(msg string) string {
		gitIn(t, root, "commit", "-q", "--allow-empty", "-m", msg)
		return strings.TrimSpace(gitIn(t, root, "rev-parse", "HEAD"))
	}
	a := commit("a")
	b := commit("b")
	c := commit("c")
	gitIn(t, root, "checkout", "-q", "--detach", a)
	side := commit("side")
	all := []string{a, b, c, side}
	ask := func(t *testing.T, tr *trees, tip *remoteTip, want map[string]bool) {
		t.Helper()
		for _, rev := range all {
			got, err := tip.has(tr, rev)
			if err != nil || got != want[rev] {
				t.Fatalf("tip %.7s holds %.7s: %t, %v; want %t", tip.sha, rev, got, err, want[rev])
			}
		}
	}
	tr := &trees{root: root, loose: all}
	ask(t, tr, &remoteTip{sha: b, holds: map[string]bool{}}, map[string]bool{a: true, b: true})
	ask(t, tr, &remoteTip{sha: side, holds: map[string]bool{}}, map[string]bool{a: true, side: true})
	if tr.work != 2 {
		t.Fatalf("2 tips asked about %d commits: %d git reads, want 2", len(all), tr.work)
	}

	// A commit that is not among the dropped ones is asked about all the same.
	tr = &trees{root: root}
	if got, err := (&remoteTip{sha: b, holds: map[string]bool{}}).has(tr, c); err != nil || got || tr.work != 1 {
		t.Fatalf("holds %t, %v, %d reads; want false, nil, 1", got, err, tr.work)
	}

	// A tip or a dropped commit git cannot read is an error, never an answer.
	gone := strings.Repeat("0123456789", 4)
	for name, tc := range map[string]struct {
		tip   string
		loose []string
	}{"the tip": {gone, all}, "another dropped commit": {b, []string{gone}}} {
		tip := &remoteTip{sha: tc.tip, holds: map[string]bool{}}
		if held, err := tip.has(&trees{root: root, loose: tc.loose}, a); err == nil || held || len(tip.holds) != 0 {
			t.Errorf("%s unreadable: held %t, error %v, %d answers kept; want false, an error, none", name, held, err, len(tip.holds))
		}
	}

	// Over the bound it is unread, and git is not started.
	tr = &trees{root: gone, work: maxWork}
	want := fmt.Sprintf("its commits and files take over %d git reads", maxWork)
	if held, err := (&remoteTip{sha: b, holds: map[string]bool{}}).has(tr, a); held || err == nil || err.Error() != want {
		t.Fatalf("held %t, error %v; want false, %q", held, err, want)
	}
}
