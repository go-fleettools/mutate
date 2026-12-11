package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Review of #71: pushes that delete a swept guard and that trees.upstream's
// remote-tracking exemption now lets through.

// r71Advance has another clone push an unrelated commit to main, and work fetch it.
func r71Advance(t *testing.T, work string) {
	t.Helper()
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	ciCommit(t, other, "h.go", "package g\n\nfunc H() int { return 1 }\n")
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
}

// DEFECT (wider than the stated trade-off): `from != base` is not "upstream moved
// on since the commit started". A guard committed on the CURRENT origin/main and
// pushed, then the branch reset onto an OLDER base commit: from (= origin/main) is
// a descendant of base, not an ancestor. Upstream never held the guard and never
// moved; the push of this branch is what deletes it. main refuses it; #71 allows it.
func TestR71AGuardPushedOnTheTipThenResetOntoAnOlderBaseIsRefused(t *testing.T) {
	work := ciRepo(t)
	m0 := strings.TrimSpace(gitIn(t, work, "rev-parse", "origin/main"))
	r71Advance(t, work)
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "push", "-q", "-f", "origin", "feature")
	gitIn(t, work, "reset", "-q", "--hard", m0)
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	ciWant(t, judged(t, work), "n.go:One")
}

// The stated trade-off, made concrete: the remote branch's TIP still holds the
// guard (unlike the squash case, where a pushed descendant already lacked it), so
// the push that rewrites the branch is the removal. #71 allows it.
func TestR71APushedGuardStillAtTheRemoteTipDroppedByAResetOntoNewerMainIsRefused(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "push", "-q", "origin", "feature")
	r71Advance(t, work)
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	ciWant(t, judged(t, work), "n.go:One")
}
