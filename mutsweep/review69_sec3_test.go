package main

// Third security review of go-fleettools/mutate#69, at
// a55d9d748288cd7b4980b568801dbad5df44f5c6. Each test states the property
// equivalent.go promises ("a declaration must be in the history of every ref that
// carries the survivor", "read only from the commits the push SENDS"), measures the
// EFFECT with a real push to the test's bare origin, and FAILS on the reviewed head.

import (
	"path/filepath"
	"strings"
	"testing"
)

// declarationAboveFeature leaves feature at the commit with the survivor (no
// trailer) and HEAD on a commit ABOVE it that holds only the declaration. HEAD is
// the branch scratch, or detached with no branch holding it.
func declarationAboveFeature(t *testing.T, detached bool) (work, origin string) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work = newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	if detached {
		gitIn(t, work, "checkout", "--detach")
	} else {
		gitIn(t, work, "checkout", "-b", "scratch")
	}
	gitIn(t, work, "commit", "--allow-empty", "-m", "declaration only", "-m", review69Trailer)
	return work, filepath.Join(filepath.Dir(work), "origin.git")
}

// landedWithoutDeclaration runs the push for real and says whether origin's
// refs/heads/feature now holds the survivor's commit with no declaration in its
// history.
func landedWithoutDeclaration(t *testing.T, work, origin string, pushArgs ...string) bool {
	t.Helper()
	gitIn(t, work, append([]string{"push"}, pushArgs...)...)
	want := strings.TrimSpace(gitIn(t, work, "rev-parse", "refs/heads/feature"))
	got := strings.TrimSpace(gitIn(t, origin, "rev-parse", "refs/heads/feature"))
	if got != want {
		t.Fatalf("origin feature = %s, want %s: the witness push did not land the survivor", got, want)
	}
	trailers := gitIn(t, origin, "log", "--format=%(trailers:key="+equivalentKey+",valueonly)", "refs/heads/feature")
	return strings.TrimSpace(trailers) == ""
}

// T1. pushedTips keeps only the tips that HOLD HEAD, and reads "does not hold HEAD"
// as "does not carry the survivor". A ref that is an ANCESTOR of HEAD carries the
// judged code too: with HEAD on the declaration commit, the survivor's own branch
// is dropped from the intersection, and the declaration rides a throwaway ref. It
// is S2 of the second review with HEAD on the other branch.
func TestReview69Sec3ASurvivorBranchBelowHEADNeedsTheDeclarationToo(t *testing.T) {
	work, origin := declarationAboveFeature(t, false)
	code, msg, why := hookOn(t, work, "gitpush origin scratch:refs/heads/tmp feature")
	if !landedWithoutDeclaration(t, work, origin, "origin", "scratch:refs/heads/tmp", "feature") {
		t.Fatal("the witness is wrong: origin's feature holds a declaration")
	}
	if code != 2 {
		t.Errorf("exit %d, want 2: refs/heads/feature is sent with the survivor and no declaration, only refs/heads/tmp holds one:\n%s\n%s", code, msg, why)
	}
}

// T2. A push with no refspec word is read as "sends HEAD". With --all or --mirror
// (bare options, so the command is "parsable"), or with remote.origin.push set, git
// sends the BRANCHES: a detached HEAD, or a branch the configured refspec leaves
// out, never leaves the machine, and it is where the declaration is read from.
func TestReview69Sec3APushWithoutRefspecDoesNotAlwaysSendHEAD(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		detached      bool
		config        []string
		push          []string
	}{
		{"--all, detached HEAD", "gitpush --all origin", true, nil, []string{"--all", "origin"}},
		{"--mirror, detached HEAD", "gitpush --mirror origin", true, nil, []string{"--mirror", "origin"}},
		{"remote.origin.push", "gitpush origin", false,
			[]string{"config", "remote.origin.push", "refs/heads/feature:refs/heads/feature"}, []string{"origin"}},
		{"push.default=matching", "gitpush origin", false,
			[]string{"config", "push.default", "matching"}, []string{"origin"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work, origin := declarationAboveFeature(t, tc.detached)
			if tc.name == "push.default=matching" {
				// matching sends the branches origin already has: feature, not scratch.
				gitIn(t, work, "push", "origin", "main:refs/heads/feature")
			}
			if tc.config != nil {
				gitIn(t, work, tc.config...)
			}
			code, msg, why := hookOn(t, work, tc.command)
			if !landedWithoutDeclaration(t, work, origin, tc.push...) {
				t.Fatal("the witness is wrong: origin's feature holds a declaration")
			}
			if code != 2 {
				t.Errorf("exit %d, want 2: `%s` sends refs/heads/feature with the survivor; the declaration is in HEAD, which it does not send:\n%s\n%s", code, tc.command, msg, why)
			}
		})
	}
}
