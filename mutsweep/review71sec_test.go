package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Security review of #71. The change reads "a remote-tracking ref holds this
// dropped commit" as "the REMOVAL was pushed and judged". Two things break that:
// the push that was judged held the guard (only its deletion is new), and
// refs/remotes is a namespace any local command writes (git-update-ref(1): no
// remote is asked; gitglossary "remote-tracking branch": a local ref).

// r71MoveUpstream makes origin/main move on by a commit that never touches n.go,
// and brings work's remote-tracking refs up to date.
func r71MoveUpstream(t *testing.T, work string) {
	t.Helper()
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	ciCommit(t, other, "q.go", "package g\n\nfunc Q() int { return 1 }\n")
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
}

// No forgery at all: the branch is pushed WITH its swept guard (a push that
// removes nothing, so nothing was judged), the guard is amended away locally, and
// the branch is rebased onto a main that moved meanwhile. No commit of the push
// ever held the guard; the only commit that did is the pushed one, which
// origin/feature holds, and it started from the base of ITS day. The force-push
// that follows deletes a swept guard no push was ever refused for.
func TestSec71AGuardPushedThenAmendedAwayAndRebasedOntoAMovedMainIsRefused(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "push", "-q", "origin", "feature")
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "guard")
	r71MoveUpstream(t, work)
	gitIn(t, work, "rebase", "-q", "origin/main")
	ciWant(t, judged(t, work), "n.go:One")
}

// A commit that never left the machine: one `git update-ref` under refs/remotes
// makes it "pushed". The same repository is refused the line before.
func TestSec71AForgedRemoteTrackingRefDoesNotExcuseAGuardNeverPushed(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "guard")
	// The draft's OWN deletion, which no push judged, named by the branch's own
	// remote-tracking ref with no fetch or push behind it.
	gone := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	r71MoveUpstream(t, work)
	gitIn(t, work, "rebase", "-q", "origin/main")
	ciWant(t, judged(t, work), "n.go:One") // the control: refused as it stands
	gitIn(t, work, "update-ref", "refs/remotes/origin/"+branchOf(rootOf(t, work)), gone)
	ciWant(t, judged(t, work), "n.go:One")
}
