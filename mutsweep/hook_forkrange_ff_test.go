package main

// A branch whose history shares NO merge base with the remote's default branch
// (a fork's branches descend from an upstream tag, localhost-79) has no wide base.
// Its own remote-tracking ref is one when the push is a fast-forward.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// orphanPushed leaves work on an orphan branch "ob" (no common ancestor with
// main), pushed to origin, with one more commit on top adding h.go.
func orphanPushed(t *testing.T) string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "checkout", "--orphan", "ob")
	gitIn(t, work, "rm", "-rf", "--quiet", ".")
	writeIn(t, work, "go.mod", "module example.com/g\n\ngo 1.27\n")
	writeIn(t, work, "g.go", guardedOne)
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "the upstream tag")
	gitIn(t, work, "push", "origin", "ob")
	writeIn(t, work, "h.go", strings.Replace(upstreamGuard, "Upstream", "Mine", 1))
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "mine")
	return work
}

func TestABranchWithNoMergeBaseIsJudgedAsTheFastForwardOfItsOwnRef(t *testing.T) {
	work := orphanPushed(t)
	v, err := judge(work, "origin", "ob")
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedFiles(v); got != "h.go" {
		t.Errorf("judged %q, want only h.go (g.go is already on origin/ob)", got)
	}
	if n := strings.Join(v.notes, "\n"); !strings.Contains(n, "fast-forward of origin/ob") {
		t.Errorf("the base is not said: %q", n)
	}
	// A deletion in the new commit is read against the same base.
	if err := os.Remove(filepath.Join(work, "g.go")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "commit", "-am", "drop g")
	if _, err := judge(work, "origin", "ob"); err != nil {
		t.Fatal(err)
	}
}

func TestAFastForwardBaseNeedsExactlyOneCleanDestination(t *testing.T) {
	work := orphanPushed(t)
	if got := fastForwardBase(work, []string{"origin/ob"}, ""); got == "" {
		t.Fatal("one destination, a fast-forward: no base")
	}
	for name, tc := range map[string]struct {
		dests []string
		bad   string
	}{
		"none":      {nil, ""},
		"two":       {[]string{"origin/ob", "origin/fresh"}, ""},
		"misread":   {[]string{"origin/ob"}, "a reason"},
		"no such":   {[]string{"origin/fresh"}, ""},
		"misread 0": {nil, "a reason"},
	} {
		if got := fastForwardBase(work, tc.dests, tc.bad); got != "" {
			t.Errorf("%s: base %q, want none", name, got)
		}
	}
}

func TestAFastForwardBaseIsRefusedWhenThePushIsNotOne(t *testing.T) {
	work := orphanPushed(t)
	if _, err := judge(work, "origin", "fresh"); err == nil || !strings.Contains(err.Error(), "origin/main") {
		t.Errorf("new branch: err = %v, want the missing-base refusal", err)
	}
	for _, args := range [][]string{{"origin", "ob", "fresh"}, {"origin", "--all"}} {
		if _, err := judge(work, args...); err == nil {
			t.Errorf("%v: judged from a base that is not the one pushed to", args)
		}
	}
	// Not a fast-forward: the branch was rewritten under origin/ob.
	gitIn(t, work, "reset", "--hard", "--quiet", "HEAD~1")
	gitIn(t, work, "commit", "--amend", "--allow-empty", "-m", "rewritten the tag commit")
	if _, err := judge(work, "origin", "ob"); err == nil {
		t.Errorf("a rewritten branch was judged from origin/ob")
	}
}
