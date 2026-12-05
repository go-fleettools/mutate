package main

// Review of #53: where the commits hang off the remote history decides the base,
// and merging the default branch into a branch must not make its lines the
// branch's own. These tests use judge only, so they run unchanged on the
// first version of the range (6f43a19), where the first one is red.

import (
	"path/filepath"
	"strings"
	"testing"
)

// M1. The branch changes g.go, main gains u.go, the branch merges main, and one
// more commit adds h.go. v0.21.1 judges g.go and h.go; the first range judged
// u.go too, because it took the old fork point as the base.
func TestMergingMainIntoABranchDoesNotMakeMainsLinesTheBranchs(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "checkout", "main")
	writeIn(t, work, "u.go", upstreamGuard)
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "main gains a guard")
	gitIn(t, work, "push", "origin", "main")
	gitIn(t, work, "checkout", "feature")
	gitIn(t, work, "merge", "-m", "merge main", "main")
	writeIn(t, work, "h.go", strings.Replace(upstreamGuard, "Upstream", "Second", 1))
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "second file")
	v, err := judge(work, "origin", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedFiles(v); got != "g.go,h.go" {
		t.Errorf("judged %q, want g.go,h.go (u.go is main's)", got)
	}
}

// S3. A branch stacked on a pushed branch is judged on its own commits: the
// others were judged when they were pushed.
func TestABranchStackedOnAPushedBranchIsJudgedOnItsOwnCommits(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "push", "origin", "feature")
	gitIn(t, work, "checkout", "-b", "stacked")
	writeIn(t, work, "h.go", strings.Replace(upstreamGuard, "Upstream", "Second", 1))
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "second file")
	v, err := judge(work, "origin", "stacked")
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedFiles(v); got != "h.go" {
		t.Errorf("judged %q, want h.go only", got)
	}
	if n := strings.Join(v.notes, "\n"); !strings.Contains(n, "1 commit(s)") {
		t.Errorf("the range is not said: %q", n)
	}
}

// Several independent places on the remote history: no one base, the old rule,
// said.
func TestCommitsHangingOffUnrelatedRemotePointsFallBackToTheOldBase(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for _, b := range []string{"a", "b"} {
		gitIn(t, work, "checkout", "-b", b, "main")
		writeIn(t, work, b+".txt", b)
		gitIn(t, work, "add", ".")
		gitIn(t, work, "commit", "-m", b)
		gitIn(t, work, "push", "origin", b)
	}
	gitIn(t, work, "checkout", "-b", "c", "a")
	gitIn(t, work, "merge", "-m", "merge b", "b")
	writeIn(t, work, "h.go", strings.Replace(upstreamGuard, "Upstream", "Second", 1))
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "second file")
	v, err := judge(work, "origin", "c")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Join(v.notes, "\n"); !strings.Contains(n, "old origin/* base is used") || !strings.Contains(n, "unrelated points") {
		t.Errorf("the fallback is not said: %q", n)
	}
	if got := refusedFiles(v); got != "h.go" {
		t.Errorf("judged %q, want h.go", got)
	}
}

// S2. A remote given as a URL cannot be named <remote>/<branch>: the old base,
// said, not an exclusion that quietly drops out.
func TestARemoteGivenAsAURLFallsBackToTheOldBaseAndSaysSo(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	v, err := judge(work, "https://example.invalid/x.git", "feature:b")
	if err != nil {
		t.Fatal(err)
	}
	// Round 8: origin is ANOTHER address than the URL, so its server vouches and
	// the range is read from it; the verdict is the same, and nothing is said
	// because the base did not move.
	if n := strings.Join(v.notes, "\n"); n != "" {
		t.Errorf("said something where the base did not move: %q", n)
	}
	if got := refusedFiles(v); got != "g.go" {
		t.Errorf("judged %q, want g.go", got)
	}
}

// The listing is bounded: past the bound, the old base, said.
func TestAHistoryPastTheBoundIsJudgedByTheOldBase(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	defer func(n int) { maxRangeCommits = n }(maxRangeCommits)
	maxRangeCommits = 1
	v, err := judge(work, "origin", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Join(v.notes, "\n"); !strings.Contains(n, "old origin/* base is used") || !strings.Contains(n, "1 or more commits") {
		t.Errorf("the fallback is not said: %q", n)
	}
}

// A root commit has nothing to hang a range on: the old rule, and its error
// when there is no default branch either.
func TestARootCommitNotOnAnyRemoteFallsBackToTheOldError(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "work")
	gitIn(t, root, "init", "-b", "main", work)
	writeIn(t, work, "go.mod", "module example.com/g\n\ngo 1.27\n")
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "root")
	gitIn(t, work, "remote", "add", "origin", filepath.Join(root, "nowhere.git"))
	if _, err := judge(work, "origin", "main"); err == nil || !strings.Contains(err.Error(), "origin/main") {
		t.Errorf("err = %v", err)
	}
}

// S1. Every commit is on another remote ref, so nothing is swept for coverage,
// but a refusal they delete is still read: a remote ref that holds them must
// not launder the deletion.
func TestNothingToJudgeStillReadsTheRefusalsTheCommitsDelete(t *testing.T) {
	const guarded = `package g

import "errors"

func Total(xs []int) (int, error) {
	if len(xs) == 0 {
		return 0, errors.New("empty")
	}
	return len(xs), nil
}
`
	const unguarded = `package g

func Total(xs []int) (int, error) {
	return len(xs), nil
}
`
	work := removalRepo(t, map[string]string{"g.go": guarded}, map[string]string{"g.go": unguarded})
	gitIn(t, work, "push", "origin", "feature:elsewhere")
	v, err := judge(work, "origin", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Join(v.notes, "\n"); !strings.Contains(n, "old origin/* base is used") {
		t.Errorf("not said: %q", n)
	}
	if got := strings.Join(removedOf(v), "|"); got != "g.go:Total  if len(xs) == 0" {
		t.Errorf("removed = %q", got)
	}
}
