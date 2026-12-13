package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// r3Moved is n.go where a later pushed commit MOVED One's guard into Two, which
// holds a second guard too (so follow does not read Two as One renamed).
const r3Moved = "package g\n\nimport \"errors\"\n\nvar none error\n\nfunc One(with *int) (err error) {\n\t_ = errors.New\n\treturn nil\n}\n\nfunc Two(with *int) error {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\tif *with < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n\treturn nil\n}\n"

// ⛔ A remote tip that MOVED the guard into another function did not remove it: the
// guard is still there at the tip. A push that then drops it everywhere, after
// upstream moved on, removed it, and no push judged that.
func TestR3AGuardTheTipOnlyMovedIsStillRefused(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "push", "-q", "origin", "feature")
	// The move, made on another local branch and pushed to feature from there.
	gitIn(t, work, "checkout", "-q", "-b", "wip")
	ciCommit(t, work, "n.go", r3Moved)
	gitIn(t, work, "push", "-q", "origin", "wip:feature")
	gitIn(t, work, "checkout", "-q", "feature")
	gitIn(t, work, "branch", "-q", "-D", "wip")
	// Upstream moves on, by a change of its own.
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	ciPut(t, other, "m.go", "package g\n\nfunc M() int { return 1 }\n")
	gitIn(t, other, "add", "-A")
	gitIn(t, other, "commit", "-q", "-m", "m")
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	ciWant(t, judged(t, work), "n.go:One")
}

// Control: the same push without the move at the tip (the guard simply kept) is
// refused on the PR head too.
func TestR3AGuardTheTipKeptIsStillRefused(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "push", "-q", "origin", "feature")
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	ciPut(t, other, "m.go", "package g\n\nfunc M() int { return 1 }\n")
	gitIn(t, other, "add", "-A")
	gitIn(t, other, "commit", "-q", "-m", "m")
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	ciWant(t, judged(t, work), "n.go:One")
}
