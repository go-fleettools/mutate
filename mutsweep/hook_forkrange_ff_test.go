package main

// A branch whose history shares NO merge base with the remote's default branch
// (a fork's branches descend from an upstream tag, localhost-79) has no wide base.
// Its own remote-tracking ref is one when the push is a fast-forward.

import (
	"path/filepath"
	"strings"
	"testing"
)

// addUpstream adds a second network remote, "upstream", where a fork's upstream
// tag lives: the only kind of remote that may vouch for a fork point.
func addUpstream(t *testing.T, work string) {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "upstream.git")
	gitIn(t, filepath.Dir(bare), "init", "--bare", "-b", "main", bare)
	gitIn(t, work, "remote", "add", "upstream", bare)
}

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
	addUpstream(t, work)
	gitIn(t, work, "push", "upstream", "ob:upstreamtag") // the tag commit is on ANOTHER remote: the fork point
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
	addUpstream(t, work)
	gitIn(t, work, "push", "upstream", "ob:upstreamtag")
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
	// A throwaway branch of the DESTINATION remote holding the deletion does not
	// vouch for it, whatever it holds.
	gitIn(t, work, "push", "origin", "HEAD~1:refs/heads/throwaway")
	if v, err := judge(work, "origin", "ob"); err != nil || len(removedOf(v)) != 1 {
		t.Errorf("a throwaway of the destination hid the deletion: removed %v, err %v", removedOf(v), err)
	}
	// Without a fork point on ANOTHER remote there is nothing to read the removals
	// from: the refusal stands, in one line that says so, and the destination's
	// own refs are never the fallback.
	gitIn(t, work, "push", "upstream", "--delete", "upstreamtag")
	gitIn(t, work, "fetch", "--prune", "upstream")
	gitIn(t, work, "push", "origin", "HEAD~1:refs/heads/upstreamtag")
	_, err = judge(work, "origin", "ob")
	if err == nil || !strings.Contains(err.Error(), "origin/main") || !strings.Contains(err.Error(), `no remote other than "origin"`) {
		t.Errorf("no fork point: err = %v, want the missing-base refusal naming the remote", err)
	}
}

func TestOnlyTheDestinationsOwnRemoteIsNeverAForkPoint(t *testing.T) {
	work := orphanPushed(t)
	if fp := forkPoint(work, "origin"); !fp.ok {
		t.Errorf("the other remote holds the tag commit: %+v", fp)
	}
	if fp := forkPoint(work, "upstream"); !fp.ok {
		t.Errorf("seen from upstream, origin is the other remote and holds the tag commit: %+v", fp)
	}
	if fp := forkPoint(work, "nobody"); !fp.ok {
		t.Errorf("a name that is no remote skips nothing: %+v", fp)
	}
	if got := destRemote(work, "-u upstream ob"); got != "upstream" {
		t.Errorf("destRemote = %q", got)
	}
	gitIn(t, work, "config", "branch.ob.pushRemote", "upstream")
	if got := destRemote(work, ""); got != "upstream" {
		t.Errorf("bare push: destRemote = %q", got)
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
		// A refusal that is only a panic after its guard is gone is no refusal: the
		// panic is turned into the assertion.
		got, panicked := "", any(nil)
		func() {
			defer func() { panicked = recover() }()
			got = fastForwardBase(work, tc.dests, tc.bad, "origin ob")
		}()
		if panicked != nil || got != "" {
			t.Errorf("%s: base %q (panic %v), want none", name, got, panicked)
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

// git reads any unambiguous abbreviation of a long option and bundles short ones,
// so the options are read from an allow-list of exact spellings, not refused by a
// list of them.
func TestOnlyKnownSpellingsOfAnOptionAreRead(t *testing.T) {
	work := orphanPushed(t)
	for _, line := range []string{
		"origin --al", "origin --branche", "origin --mirro", "origin -fo -o evil:ob",
		"origin --push-opt -o evil:ob", "origin ob --tags", "origin --tag", "origin --delete",
		"origin -d", "origin --receive-pack=x", "origin --exec=x", "origin --force-with-leas",
	} {
		args := strings.Fields(line)
		if _, err := judge(work, args...); err == nil || !strings.Contains(err.Error(), "origin/main") {
			t.Errorf("%q: err = %v, want the missing-base refusal", line, err)
		}
	}
	for _, line := range []string{
		"-f origin ob", "--force-with-lease=ob:abc origin ob", "-u -q -v origin ob", "-n origin ob",
		"--no-verify --follow-tags --atomic origin ob", "-o evil:ob origin ob", "--push-option=x origin ob",
		"--force-with-lease --force-if-includes origin ob",
	} {
		if _, err := judge(work, strings.Fields(line)...); err != nil {
			t.Errorf("%q: %v, a known flag", line, err)
		}
	}
}

// A push refspec in the configuration decides what `gitpush origin` sends.
func TestAConfiguredPushRefspecIsNotAPushOfHead(t *testing.T) {
	for _, set := range [][]string{
		{"remote.origin.push", "refs/heads/evil:refs/heads/ob"},
		{"remote.origin.mirror", "true"},
		{"push.default", "matching"},
	} {
		work := orphanPushed(t)
		gitIn(t, work, "config", set[0], set[1])
		for _, args := range [][]string{{"origin"}, {}} {
			if _, err := judge(work, args...); err == nil || !strings.Contains(err.Error(), "origin/main") {
				t.Errorf("%v with %v: err = %v, want the missing-base refusal", args, set, err)
			}
		}
		if _, err := judge(work, "origin", "ob"); err != nil && set[0] != "remote.origin.mirror" {
			t.Errorf("a refspec on the line wins over %v: %v", set, err)
		}
	}
	work := orphanPushed(t)
	gitIn(t, work, "config", "push.default", "simple")
	if _, err := judge(work, "origin"); err != nil {
		t.Errorf("push.default simple sends HEAD: %v", err)
	}
}
