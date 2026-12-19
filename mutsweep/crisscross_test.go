package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Review of mutate#104 L1/L2: an answer with ZERO merge bases is refused too (the
// `!= 1` has a zero half), and it is not called a criss-cross: its own message.
// Real git exits 1 with no output for unrelated histories, so the empty answer is
// fed through the gitOut seam.
func TestZeroMergeBasesAreRefusedWithTheirOwnMessage(t *testing.T) {
	work := newPushRepo(t)
	tip := strings.TrimSpace(gitIn(t, work, "rev-parse", "origin/main"))
	real := gitOut
	t.Cleanup(func() { gitOut = real })
	gitOut = func(dir string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "merge-base" {
			return nil, nil
		}
		return real(dir, args...)
	}
	_, base, err := hookBaseOf(work, "origin")
	want := "HEAD and the remote's default branch " + shortOid(tip) + " have no merge base (unrelated histories), so the base of the push cannot be told (rebase the branch onto the remote's default branch, and push again)"
	if err == nil || err.Error() != want || base != "" {
		t.Fatalf("base %q, error %v\nwant %q", base, err, want)
	}
}

// Review of mutate#109 F5: real git answers two unrelated histories with exit
// status 1 and no output, and that gets the unrelated-histories message too.
func TestRealUnrelatedHistoriesGetTheUnrelatedHistoriesMessage(t *testing.T) {
	work := newPushRepo(t)
	tip := strings.TrimSpace(gitIn(t, work, "rev-parse", "origin/main"))
	gitIn(t, work, "checkout", "-q", "--orphan", "feature2")
	gitIn(t, work, "commit", "-q", "-m", "unrelated")
	_, base, err := hookBaseOf(work, "origin")
	want := "HEAD and the remote's default branch " + shortOid(tip) + " have no merge base (unrelated histories), so the base of the push cannot be told (rebase the branch onto the remote's default branch, and push again)"
	if err == nil || err.Error() != want || base != "" {
		t.Fatalf("base %q, error %v\nwant %q", base, err, want)
	}
}

// Review of mutate#109 F2/F5: every other failure of merge-base keeps git's own
// error, whatever its exit status or whether it spoke.
func TestAFailureOfMergeBaseOtherThanASilentExit1KeepsGitsOwnError(t *testing.T) {
	work := newPushRepo(t)
	tip := strings.TrimSpace(gitIn(t, work, "rev-parse", "origin/main"))
	gitIn(t, work, "checkout", "-q", "--orphan", "feature2")
	gitIn(t, work, "commit", "-q", "-m", "unrelated")
	real := gitOut
	t.Cleanup(func() { gitOut = real })
	silent1 := func() *gitError {
		_, err := real(work, "merge-base", "--all", "HEAD", tip)
		ge, ok := err.(*gitError)
		if !ok {
			t.Fatalf("fixture: want a git failure, got %v", err)
		}
		return ge
	}()
	_, err128 := real(work, "rev-parse", "--verify", "nosuch")
	loud128, ok := err128.(*gitError)
	if !ok {
		t.Fatalf("fixture: want a git failure, got %v", err128)
	}
	cases := map[string]error{
		"a plain error":            errors.New("git merge-base: boom"),
		"exit 1 that spoke":        &gitError{args: []string{"merge-base"}, err: silent1.err, stderr: "fatal: bad object"},
		"silent exit but not 1":    &gitError{args: []string{"merge-base"}, err: loud128.err},
		"silent without exit code": &gitError{args: []string{"merge-base"}, err: errors.New("killed")},
	}
	for name, failure := range cases {
		t.Run(name, func(t *testing.T) {
			gitOut = func(dir string, args ...string) ([]byte, error) {
				if len(args) > 0 && args[0] == "merge-base" {
					return nil, failure
				}
				return real(dir, args...)
			}
			_, base, err := hookBaseOf(work, "origin")
			want := "HEAD has no merge base with the remote's default branch " + shortOid(tip) + ": " + failure.Error()
			if err == nil || err.Error() != want || base != "" {
				t.Fatalf("base %q, error %v\nwant %q", base, err, want)
			}
		})
	}
	if !silent1.answeredNo() || loud128.answeredNo() {
		t.Fatalf("answeredNo: silent exit 1 %v, loud exit 128 %v", silent1.answeredNo(), loud128.answeredNo())
	}
}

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
