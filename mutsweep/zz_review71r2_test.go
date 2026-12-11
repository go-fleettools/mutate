package main

import (
	"path/filepath"
	"strings"
	"testing"
)

const r2Copy = "if with == nil {\n\t\treturn errors.New(\"nil\")\n\t}"

var r2Twice = ciOne(r2Copy + "\n\t" + r2Copy)

const r2Renamed = "package g\n\nimport \"errors\"\n\nvar none error\n\nfunc Two(with *int) (err error) {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\t_ = errors.New\n\treturn nil\n}\n"

// r2Collab: D (src) is committed, swept and pushed to origin/feature; another clone
// then pushes `next` on feature (empty = an unrelated change), and moves main on;
// this clone resets onto the new main and commits an unrelated file.
func r2Collab(t *testing.T, src, next string) string {
	t.Helper()
	work := ciRepo(t)
	ciCommit(t, work, "n.go", src)
	ciSweep(t, work, "n.go", src)
	gitIn(t, work, "push", "-q", "origin", "feature")
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, filepath.Dir(other), "clone", "-q", origin, other)
	gitIn(t, other, "config", "user.email", "o@example.com")
	gitIn(t, other, "config", "user.name", "o")
	gitIn(t, other, "checkout", "-q", "feature")
	if next == "" {
		ciCommit(t, other, "q.go", "package g\n\nfunc Q() int { return 1 }\n")
	} else {
		ciCommit(t, other, "n.go", next)
	}
	gitIn(t, other, "push", "-q", "origin", "feature")
	gitIn(t, other, "checkout", "-q", "main")
	ciCommit(t, other, "h.go", "package g\n\nfunc H() int { return 2 }\n")
	gitIn(t, other, "push", "-q", "origin", "main")
	gitIn(t, work, "fetch", "-q", "origin")
	gitIn(t, work, "reset", "-q", "--hard", "origin/main")
	ciCommit(t, work, "p.go", "package g\n\nfunc P() int { return 1 }\n")
	return work
}

// Control: the pushed tip still holds the guard, the push does not: refused.
func TestR2ControlTipStillHoldsIt(t *testing.T) {
	ciWant(t, judged(t, r2Collab(t, ciGuarded, "")), "n.go:One")
}

// W1: D held two copies, the pushed tip removed ONE; the other is gone only from
// this push. One refusal expected.
func TestR2OneOfTwoCopiesRemovedByTipExcusesBoth(t *testing.T) {
	ciWant(t, judged(t, r2Collab(t, r2Twice, ciGuarded)), "n.go:One")
}

// W2: the pushed tip only RENAMED One to Two, guard kept; the push drops it.
func TestR2RenameInTipReadAsRemoval(t *testing.T) {
	v := judged(t, r2Collab(t, ciGuarded, r2Renamed))
	if len(removedOf(v)) == 0 {
		t.Fatalf("nothing refused: the tip's rename excused a guard it still holds (unread %q)", v.unread)
	}
}
