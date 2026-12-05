package main

// A push is judged against the commits it ADDS, not against how far HEAD is
// from one named branch (forkrange.go). usbarmory/tamago#157: a branch cut from
// the upstream project's development branch, pushed to a fork whose default
// branch is far behind it, was asked to cover every line upstream had written.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const upstreamGuard = `package g

import "errors"

// Upstream refuses zero.
func Upstream(n int) error {
	if n == 0 {
		return errors.New("zero")
	}
	return nil
}
`

func writeIn(t *testing.T, work, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(work, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func refusedFiles(v verdictOf) string {
	var fs []string
	for f := range v.refused {
		fs = append(fs, f)
	}
	sort.Strings(fs)
	return strings.Join(fs, ",")
}

// forkRepo is the tamago case: origin is a fork whose master is far behind,
// upstream holds a development branch with a guard the fork never saw, and the
// work branch is two commits (g.go, then more of g.go) on upstream/dev.
func forkRepo(t *testing.T) string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	root := t.TempDir()
	origin, upstream := filepath.Join(root, "origin.git"), filepath.Join(root, "upstream.git")
	work := filepath.Join(root, "work")
	gitIn(t, root, "init", "--bare", "-b", "master", origin)
	gitIn(t, root, "init", "--bare", "-b", "dev", upstream)
	gitIn(t, root, "init", "-b", "master", work)
	writeIn(t, work, "go.mod", "module example.com/g\n\ngo 1.27\n")
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "the fork's master")
	gitIn(t, work, "remote", "add", "origin", origin)
	gitIn(t, work, "remote", "add", "upstream", upstream)
	gitIn(t, work, "push", "origin", "master")
	gitIn(t, work, "checkout", "-b", "dev")
	writeIn(t, work, "u.go", upstreamGuard)
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "upstream development: a guard")
	gitIn(t, work, "push", "upstream", "dev")
	gitIn(t, work, "checkout", "-b", "v4-new")
	writeIn(t, work, "g.go", guardedOne)
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "mine 1")
	writeIn(t, work, "g.go", guardedTwo)
	gitIn(t, work, "commit", "-am", "mine 2")
	return work
}

// (a) THE BUG. Against origin/master the upstream guard u.go was demanded too.
func TestAForkPushIsJudgedOnlyOnTheCommitsItAdds(t *testing.T) {
	work := forkRepo(t)
	v, err := judge(work, "origin", "v4-new:arm64-virt-upstream-v4")
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedFiles(v); got != "g.go" {
		t.Errorf("judged %q, want only g.go (u.go is upstream's)", got)
	}
	if n := strings.Join(v.notes, "\n"); !strings.Contains(n, "2 commit(s)") {
		t.Errorf("the range is not said: %q", n)
	}
	// The same push through a remote that is not called origin: the wide base is
	// read from THAT remote's default branch, so it is judged, not refused.
	gitIn(t, work, "remote", "rename", "origin", "fork")
	if _, err = judge(work, "fork", "v4-new:arm64-virt-upstream-v4"); err != nil {
		t.Errorf("remote named fork: err = %v, want it judged against fork/main", err)
	}
	// A remote with no default branch here has no wide base: refused, naming it.
	if _, err = judge(work, "elsewhere", "v4-new:x"); err == nil || !strings.Contains(err.Error(), "elsewhere/main") {
		t.Errorf("remote with no refs: err = %v, want the missing-base refusal", err)
	}
}

// (b) A branch of the same repository is judged as before.
func TestASameRepositoryBranchIsJudgedAsBefore(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	bare, err := judge(work)
	if err != nil {
		t.Fatal(err)
	}
	named, err := judge(work, "-u", "origin", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if refusedFiles(bare) != "g.go" || fmt.Sprint(bare.refused) != fmt.Sprint(named.refused) {
		t.Errorf("verdicts differ: %v vs %v", bare.refused, named.refused)
	}
	// The range is the old one, so nothing is said: the hook runs before every push.
	if len(named.notes) != 0 {
		t.Errorf("said something where nothing changed: %q", named.notes)
	}
}

// (c) A branch already pushed keeps being judged from its fork point: the
// destination ref is excluded, so a second push, or an amended one, is not
// reduced to its newest commit.
func TestAPushedThenAmendedBranchIsJudgedFromItsForkPoint(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "push", "origin", "feature")
	writeIn(t, work, "h.go", strings.Replace(upstreamGuard, "Upstream", "Second", 1))
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "second file")
	check := func(what string) {
		t.Helper()
		v, err := judge(work, "origin", "feature")
		if err != nil {
			t.Fatal(err)
		}
		if got := refusedFiles(v); got != "g.go,h.go" {
			t.Errorf("%s: judged %q, want g.go,h.go", what, got)
		}
	}
	check("pushed, then one more commit")
	gitIn(t, work, "commit", "--amend", "-m", "second file, amended")
	check("amended")
}

// (d) Everything is already on another remote ref: that says it was fetched,
// not that it was judged, so the old rule applies, and says so.
func TestACommitAlreadyOnAnotherRemoteRefIsJudgedByTheOldRuleAndSaysSo(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "push", "origin", "feature:elsewhere")
	v, err := judge(work, "origin", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if got := refusedFiles(v); got != "g.go" {
		t.Errorf("judged %q, want g.go as v0.21.1 does", got)
	}
	if n := strings.Join(v.notes, "\n"); !strings.Contains(n, "merge base with the default branch is used") || !strings.Contains(n, "origin/feature") {
		t.Errorf("not said: %q", n)
	}
}

// (e) No remote-tracking ref at all: the old error path, unchanged.
func TestWithNoRemoteTheRangeFallsBackToTheOldError(t *testing.T) {
	work := newPushRepo(t)
	gitIn(t, work, "remote", "remove", "origin")
	if _, err := judge(work, "origin", "feature"); err == nil || !strings.Contains(err.Error(), "origin/main") {
		t.Errorf("err = %v", err)
	}
}

// A repository with no commit has no HEAD to list: the old error, not a crash.
func TestAnUnbornRepositoryFallsBackToTheOldError(t *testing.T) {
	work := t.TempDir()
	gitIn(t, work, "init", "-b", "main")
	gitIn(t, work, "remote", "add", "origin", filepath.Join(t.TempDir(), "nowhere.git"))
	if _, err := judge(work, "origin", "main"); err == nil || !strings.Contains(err.Error(), "origin/main") {
		t.Errorf("err = %v", err)
	}
}
