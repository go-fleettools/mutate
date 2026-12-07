package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Round-3 review of #57 at 34731b8dc4e33bf70f0424a726f1ba88220ad0ec.

// TestR3MeasureDroppedOn measures droppedCommits on a real clone named by
// R3ROOT (read-only git reads). Skipped otherwise.
func TestR3MeasureDroppedOn(t *testing.T) {
	dir := os.Getenv("R3ROOT")
	if dir == "" {
		t.Skip("R3ROOT unset")
	}
	root, base, err := baseOf(dir)
	if err != nil {
		t.Fatal(err)
	}
	old := maxWork
	maxWork = 1 << 30
	t.Cleanup(func() { maxWork = old })
	tr := &trees{root: root, parsed: map[string]state{}}
	loose, err := tr.droppedCommits(base)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("root %s base %s: %d dropped commits, %d git processes to list them; the read then costs >= 3 more per dropped commit (diff, merge-base, ls-tree) = %d before any cat-file",
		root, base, len(loose), tr.work, tr.work+3*len(loose))
}

// r3Rebased is a branch that holds a swept guard it never removes, with n more
// commits, rebased k times over a main another clone moves, the way an agent
// keeps a pull request current: `git fetch && git rebase origin/main`, never a
// checkout of another branch.
func r3Rebased(t *testing.T, n, k int) string {
	t.Helper()
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	for i := range n {
		ciCommit(t, work, fmt.Sprintf("f%d.go", i), fmt.Sprintf("package g\n\nfunc F%d() int { return %d }\n", i, i))
	}
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	for r := range k {
		ciCommit(t, other, fmt.Sprintf("m%d.go", r), fmt.Sprintf("package g\n\nfunc M%d() int { return %d }\n", r, r))
		gitIn(t, other, "push", "-q", "origin", "main")
		gitIn(t, work, "fetch", "-q", "origin")
		gitIn(t, work, "rebase", "-q", "origin/main")
	}
	return work
}

// False refusal: an honest branch that removes nothing, kept current by
// rebases, becomes UNREAD (refused, whatever the waiver) once the commits its
// rebases dropped cost over maxWork processes. 25 commits rebased 10 times.
func TestR3AnHonestBranchRebasedTenTimesIsNotUnread(t *testing.T) {
	work := r3Rebased(t, 24, 10)
	ciWant(t, judged(t, work))
}

// Control: the same branch rebased twice is read, and removes nothing.
func TestR3ControlAnHonestBranchRebasedTwiceRemovesNothing(t *testing.T) {
	work := r3Rebased(t, 24, 2)
	ciWant(t, judged(t, work))
}

// False refusal: a branch squash-merged, then reset to the new main to go on
// working under its name. Main later deletes the guard the branch had swept
// (through its own reviewed change). The next push of the branch removes
// nothing against its base, yet is refused for that guard: the commit the
// branch was at before its squash-merge is "dropped", its floor is the base of
// ITS day, which never held the guard.
func TestR3ABranchReusedAfterASquashMergeIsNotRefusedForMainsDeletion(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	// The squash-merge, then main's own later deletion of the guard.
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	ciPut(t, other, "h.go", "package g\n\nfunc H() int { return 1 }\n")
	ciCommit(t, other, "n.go", ciGuarded)
	ciCommit(t, other, "n.go", ciNone)
	gitIn(t, other, "push", "-q", "origin", "main")
	// The branch goes on under its name.
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	ciWant(t, judged(t, work))
}

// Control: the same history on a branch made afresh from the new main is not
// refused.
func TestR3ControlAFreshBranchAfterASquashMergeIsNotRefused(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	ciPut(t, other, "h.go", "package g\n\nfunc H() int { return 1 }\n")
	ciCommit(t, other, "n.go", ciGuarded)
	ciCommit(t, other, "n.go", ciNone)
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "checkout", "-q", "-b", "next", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	ciWant(t, judged(t, work))
}
