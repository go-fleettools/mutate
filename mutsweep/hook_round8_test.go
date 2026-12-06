package main

// Round 8 (mutate#53): a push is judged on the commits HEAD adds beyond what
// ANOTHER server advertises (git-rev-list(1): HEAD --not <tips>), read from
// git ls-remote (git-ls-remote(1)), never from the destination.

import (
	"strings"
	"testing"
	"time"
)

// stackedRepo is forkRepo with upstream's tracking ref gone: only the upstream
// SERVER still says that u.go is upstream's. Judged against origin/master, u.go
// would be demanded as the pusher's own.
func stackedRepo(t *testing.T) string {
	t.Helper()
	work := forkRepo(t)
	gitIn(t, work, "update-ref", "-d", "refs/remotes/upstream/dev")
	return work
}

// The stacked-PR case: u.go came from upstream's development branch.
func TestAStackedBranchIsJudgedBeyondWhatAnotherServerAdvertises(t *testing.T) {
	work := stackedRepo(t)
	v, err := judge(work, "origin", "v4-new:stacked")
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedFiles(v); got != "g.go" {
		t.Errorf("judged %q, want only g.go (u.go is upstream's, vouched by its server)", got)
	}
	if n := strings.Join(v.notes, "\n"); !strings.Contains(n, "2 commit(s)") {
		t.Errorf("the range is not said: %q", n)
	}
}

// A remote with the DESTINATION'S address vouches for nothing, whatever it is
// called: the pusher's own commits, already on the destination, stay judged.
func TestARemoteAtTheDestinationsAddressDoesNotVouch(t *testing.T) {
	work := stackedRepo(t)
	gitIn(t, work, "push", "origin", "v4-new:pre")
	dest := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	gitIn(t, work, "remote", "remove", "upstream")
	gitIn(t, work, "remote", "add", "upstream", dest) // "upstream" is the destination
	if fp := forkPoint(work, "origin"); fp.ok {
		t.Fatalf("the destination vouched under another name: %+v", fp)
	}
	v, err := judge(work, "origin", "v4-new:other")
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedFiles(v); !strings.Contains(got, "g.go") {
		t.Errorf("judged %q: the pusher's g.go was excused by the destination", got)
	}
}

// An upstream that does not answer within the deadline vouches for nothing: the
// old base stands and the pusher's commits are judged.
func TestAnUnreachableUpstreamFallsBackAndStillJudges(t *testing.T) {
	work := forkRepo(t)
	blackHoles(t, work)
	old, oldLs := hookDeadline, lsRemoteTimeout
	// Round 7's shape in miniature: the ls-remote bound (20 s) is well inside the
	// hook's budget (30 s), which leaves the old rule time to run.
	hookDeadline = time.Now().Add(8 * time.Second)
	lsRemoteTimeout = time.Second
	t.Cleanup(func() { hookDeadline, lsRemoteTimeout = old, oldLs })
	start := time.Now()
	v, err := judge(work, "origin", "v4-new:x")
	if d := time.Since(start); d > 8*time.Second {
		t.Errorf("took %v with an 8 s deadline", d)
	}
	if err != nil {
		t.Fatal(err) // the old base exists: a fallback, not a refusal
	}
	if got := refusedFiles(v); !strings.Contains(got, "g.go") {
		t.Errorf("judged %q, want g.go among the files", got)
	}
}

// No other remote at all: the old behaviour, the merge base with origin/HEAD.
func TestWithNoOtherRemoteTheMergeBaseStands(t *testing.T) {
	work := stackedRepo(t)
	gitIn(t, work, "remote", "remove", "upstream")
	if fp := forkPoint(work, "origin"); fp.ok {
		t.Fatalf("no other remote, yet something vouched: %+v", fp)
	}
	v, err := judge(work, "origin", "v4-new:x")
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedFiles(v); got != "g.go,u.go" {
		t.Errorf("judged %q, want g.go,u.go (the old base)", got)
	}
}

// A tip whose objects are not here vouches for nothing.
func TestATipThatIsNotHereDoesNotVouch(t *testing.T) {
	work := stackedRepo(t)
	old := lsRemote
	t.Cleanup(func() { lsRemote = old })
	lsRemote = func(root, remote string) ([]string, error) {
		return []string{strings.Repeat("ab", 20)}, nil
	}
	v, err := judge(work, "origin", "v4-new:x")
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedFiles(v); got != "g.go,u.go" {
		t.Errorf("judged %q, want g.go,u.go", got)
	}
}
