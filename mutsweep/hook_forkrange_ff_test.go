package main

// A branch whose history shares NO merge base with the remote's default branch
// (a fork's branches descend from an upstream tag, localhost-79) has no wide base.
// Its own remote-tracking ref is one when the push is a fast-forward.

import (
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
	gitIn(t, work, "push", "origin", "ob:upstreamtag") // the tag commit is on another ref: the fork point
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
}

// A guard-deleting commit pushed once with the "no base" waiver is on origin/ob
// afterwards: the next push must still read the deletion, from the fork point
// (the tag commit) and not from its own ref.
func TestAWaivedNoBasePushDoesNotHideItsDeletionFromTheNextOne(t *testing.T) {
	const guarded = "package g\n\nimport \"errors\"\n\nfunc Total(xs []int) (int, error) {\n\tif len(xs) == 0 {\n\t\treturn 0, errors.New(\"empty\")\n\t}\n\treturn len(xs), nil\n}\n"
	const unguarded = "package g\n\nfunc Total(xs []int) (int, error) {\n\treturn len(xs), nil\n}\n"
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "checkout", "--orphan", "ob")
	gitIn(t, work, "rm", "-rf", "--quiet", ".")
	writeIn(t, work, "go.mod", "module example.com/g\n\ngo 1.27\n")
	writeIn(t, work, "g.go", guarded)
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "the upstream tag")
	gitIn(t, work, "push", "origin", "ob:upstreamtag")
	writeIn(t, work, "g.go", unguarded)
	gitIn(t, work, "commit", "-am", "drop the guard")
	gitIn(t, work, "push", "origin", "ob") // the waived push
	writeIn(t, work, "h.go", "package g\n\nfunc H() int { return 1 }\n")
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "on top")
	v, err := judge(work, "origin", "ob")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(removedOf(v), "|"); got != "g.go:Total  if len(xs) == 0" {
		t.Errorf("removed = %q: the waived push hid the deletion", got)
	}
	// Without a fork point (the tag commit is on no other ref) there is nothing to
	// read the removals from: the refusal stands.
	gitIn(t, work, "push", "origin", "--delete", "upstreamtag")
	gitIn(t, work, "fetch", "--prune", "origin")
	if _, err := judge(work, "origin", "ob"); err == nil || !strings.Contains(err.Error(), "origin/main") {
		t.Errorf("no fork point: err = %v, want the missing-base refusal", err)
	}
}

func TestAFastForwardBaseNeedsExactlyOneCleanDestination(t *testing.T) {
	work := orphanPushed(t)
	if got := fastForwardBase(work, []string{"origin/ob"}, "", "origin ob"); got == "" {
		t.Fatal("one destination, a fast-forward: no base")
	}
	// The gate judges HEAD: a push of anything else was never read.
	for _, args := range []string{"origin evil:ob", "origin --branches", "origin other", "origin +x:ob", "origin --all"} {
		if got := fastForwardBase(work, []string{"origin/ob"}, "", args); got != "" {
			t.Errorf("%q: base %q for a push that is not HEAD's", args, got)
		}
	}
	for _, args := range []string{"origin", "origin ob", "origin HEAD:ob", "-u origin refs/heads/ob:ob", "origin +ob"} {
		if got := fastForwardBase(work, []string{"origin/ob"}, "", args); got == "" {
			t.Errorf("%q: no base for a push of HEAD", args)
		}
	}
	gitIn(t, work, "checkout", "--quiet", "--detach")
	if sendsHead(work, "origin ob") || !sendsHead(work, "origin HEAD:ob") {
		t.Error("a detached HEAD is no branch name, HEAD is still HEAD")
	}
	for name, tc := range map[string]struct {
		dests []string
		bad   string
	}{
		"none":      {nil, ""},
		"two":       {[]string{"origin/ob", "origin/fresh"}, ""},
		"two, last": {[]string{"origin/fresh", "origin/ob"}, ""},
		"misread":   {[]string{"origin/ob"}, "a reason"},
		"no such":   {[]string{"origin/fresh"}, ""},
		"misread 0": {nil, "a reason"},
	} {
		if got := fastForwardBase(work, tc.dests, tc.bad, "origin ob"); got != "" {
			t.Errorf("%s: base %q, want none", name, got)
		}
	}
}

func TestAFastForwardBaseIsRefusedWhenThePushIsNotOne(t *testing.T) {
	work := orphanPushed(t)
	if _, err := judge(work, "origin", "fresh"); err == nil || !strings.Contains(err.Error(), "origin/main") {
		t.Errorf("new branch: err = %v, want the missing-base refusal", err)
	}
	for _, args := range [][]string{{"origin", "ob", "fresh"}, {"origin", "--all"}, {"origin", "--branches"}, {"origin", "fresh:ob"}} {
		if _, err := judge(work, args...); err == nil || !strings.Contains(err.Error(), "origin/main") {
			t.Errorf("%v: err = %v, want the missing-base refusal", args, err)
		}
	}
	// Not a fast-forward: the branch was rewritten under origin/ob.
	gitIn(t, work, "reset", "--hard", "--quiet", "HEAD~1")
	gitIn(t, work, "commit", "--amend", "--allow-empty", "-m", "rewritten the tag commit")
	if _, err := judge(work, "origin", "ob"); err == nil {
		t.Errorf("a rewritten branch was judged from origin/ob")
	}
	if got := fastForwardBase(work, []string{"origin/ob"}, "", "origin +ob"); got != "" {
		t.Errorf("origin/ob is no ancestor of the rewritten branch, base %q", got)
	}
}
