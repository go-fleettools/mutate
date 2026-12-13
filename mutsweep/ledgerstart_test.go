package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// The start of a dropped commit says whether its removal was an old push's. The two
// tests below pin the two early answers of pushed (the commit started from the base
// of today; it started AHEAD of it) against a tip that holds exactly what the
// default branch holds, so that the file-equals-default check cannot answer for
// them: the guard's file is deleted outright, which is what main holds too.

// ⛔ A pushed branch that added a guard and deleted its file, reset to the base it
// started from and pushed again: the dropped commit started from the base of today,
// so the removal is this push's, though the tip holds what main holds.
func TestAGuardOfAPushedBranchWhoseFileWentAndIsResetToItsBaseIsRefused(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "rm", "-q", "n.go")
	gitIn(t, work, "commit", "-q", "-m", "drop")
	gitIn(t, work, "push", "-q", "origin", "feature")
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	ciWant(t, judged(t, work), "n.go:One")
}

// ⛔ The same for a dropped commit that started AHEAD of the base of this push.
func TestAGuardOfAPushedBranchWhoseFileWentStartedAheadOfTheBaseIsRefused(t *testing.T) {
	work := ciRepo(t)
	old := strings.TrimSpace(gitIn(t, work, "rev-parse", "origin/main"))
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	ciCommit(t, other, "m.go", "package g\n\nfunc M() int { return 1 }\n")
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "rebase", "-q", "origin/main")
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "rm", "-q", "n.go")
	gitIn(t, work, "commit", "-q", "-m", "drop")
	gitIn(t, work, "push", "-q", "origin", "feature")
	gitIn(t, work, "reset", "-q", "--hard", old)
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	ciWant(t, judged(t, work), "n.go:One")
}
