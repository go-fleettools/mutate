package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Review of mutate#104 (repro by the reviewer): in a criss-cross history HEAD and
// the remote's tip have TWO merge bases. `git merge-base` prints one; if it is the
// branch-side one, a guard main added (in the other base) and the branch then
// deletes is absent on both sides of the tree diff, and the deletion was not seen
// (hook exit 0). The base is never guessed: several bases are refused as unread,
// whichever of them git would have printed (both orders are run).
func TestCrissCrossBasesAreRefusedWhicheverGitWouldPick(t *testing.T) {
	for _, order := range []string{"branch-newer", "main-newer"} {
		t.Run(order, func(t *testing.T) {
			setDate := func(d string) {
				t.Setenv("GIT_COMMITTER_DATE", d)
				t.Setenv("GIT_AUTHOR_DATE", d)
			}
			setDate("2026-01-01T00:00:00Z")
			work := removalRepo(t, map[string]string{"t.go": totalUnguarded}, map[string]string{"notes.txt": "n\n"})
			f1 := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
			// M1 on main: main adds the guard.
			gitIn(t, work, "checkout", "-q", "main")
			if order == "branch-newer" {
				setDate("2026-01-01T00:00:00Z")
			} else {
				setDate("2026-01-03T00:00:00Z")
			}
			if err := os.WriteFile(filepath.Join(work, "t.go"), []byte(totalGuarded), 0o644); err != nil {
				t.Fatal(err)
			}
			gitIn(t, work, "commit", "-qam", "main adds the guard")
			m1 := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
			if order == "branch-newer" {
				// make F1 look newer: amend the branch commit's date
				gitIn(t, work, "checkout", "-q", "feature")
				setDate("2026-01-05T00:00:00Z")
				gitIn(t, work, "commit", "-q", "--amend", "--no-edit")
				f1 = strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
				gitIn(t, work, "checkout", "-q", "main")
			}
			setDate("2026-01-06T00:00:00Z")
			// M2: main merges the branch's first commit.
			gitIn(t, work, "merge", "-q", "--no-ff", "-m", "main merges F1", f1)
			gitIn(t, work, "push", "-q", "origin", "main")
			gitIn(t, work, "fetch", "-q", "origin")
			// F2: the branch merges M1 (not M2), then F3 deletes the guard.
			gitIn(t, work, "checkout", "-q", "feature")
			gitIn(t, work, "merge", "-q", "--no-ff", "-m", "branch merges M1", m1)
			if err := os.WriteFile(filepath.Join(work, "t.go"), []byte(totalUnguarded), 0o644); err != nil {
				t.Fatal(err)
			}
			gitIn(t, work, "commit", "-qam", "branch deletes main's guard")

			if all := strings.Fields(gitIn(t, work, "merge-base", "--all", "HEAD", "origin/main")); len(all) != 2 {
				t.Fatalf("fixture: want a criss-cross with 2 merge bases, got %v", all)
			}
			if _, err := judge(work, ""); err == nil || !strings.Contains(err.Error(), "merge bases") {
				t.Errorf("judge: want an error naming the several merge bases, got %v", err)
			}
			refusedWith(t, work, "merge bases")
		})
	}
}
