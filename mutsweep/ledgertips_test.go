package main

import (
	"errors"
	"slices"
	"testing"
)

// The remote-tracking tips of the branch, one read at a time: each git answer the
// reading of a tip needs is missing in turn, and the push is UNREAD, never a tip
// read as holding nothing (a removal excused or refused on a half-read tip).

// ltRefuse is lbSquashed(pushed) judged once untouched, then again with git refusing
// what pick names AFTER the distance of the dropped commit was taken: the tips are
// read after it, and an earlier refusal would make the push UNREAD whether or not
// the read under test is checked.
func ltRefuse(t *testing.T, pick func(args []string) bool) {
	t.Helper()
	work := lbSquashed(t, true)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	root := rootOf(t, work)
	ciWant(t, rfJudge(root, base))
	counted := false
	cuRefuse(t, func(a []string) bool {
		if a[0] == "rev-list" && slices.Contains(a, "--count") {
			counted = true
		}
		return counted && pick(a)
	})
	dbWantUnread(t, rfJudge(root, base), "git said no")
}

// The branch the clone is on.
func TestTheBranchOfTheCloneGitCannotNameIsUnread(t *testing.T) {
	ltRefuse(t, func(a []string) bool { return a[0] == "rev-parse" && slices.Contains(a, "--symbolic-full-name") })
}

// The remotes the clone has.
func TestTheRemotesGitCannotListAreUnread(t *testing.T) {
	ltRefuse(t, func(a []string) bool { return a[0] == "remote" })
}

// The reflog of a tip.
func TestTheReflogOfATipGitCannotReadIsUnread(t *testing.T) {
	ltRefuse(t, func(a []string) bool { return a[0] == "log" && slices.Contains(a, "-g") })
}

// The commits a tip holds beyond the default branch.
func TestTheCommitsATipHoldsGitCannotListIsUnread(t *testing.T) {
	// has asks it on the standard input (gitFed), after the same reads.
	old := gitFed
	t.Cleanup(func() { gitFed = old })
	// ltRefuse calls its pick only once its own control read is over.
	armed, asked := false, 0
	gitFed = func(dir, in string, args ...string) ([]byte, error) {
		if armed && args[0] == "rev-list" {
			asked++
			return nil, errors.New("git said no")
		}
		return old(dir, in, args...)
	}
	ltRefuse(t, func([]string) bool { armed = true; return false })
	if asked != 1 {
		t.Errorf("the tips were asked %d times, want 1", asked)
	}
}

// The files those commits touched.
func TestTheFilesTheCommitsOfATipTouchedGitCannotListIsUnread(t *testing.T) {
	ltRefuse(t, func(a []string) bool { return a[0] == "log" && slices.Contains(a, "--name-only") })
}

// The files a tip holds otherwise than the default branch.
func TestTheFilesATipHoldsOtherwiseThanTheDefaultBranchGitCannotListIsUnread(t *testing.T) {
	ltRefuse(t, func(a []string) bool { return a[0] == "diff" && slices.Contains(a, "--name-only") })
}

// The tree of the dropped commit itself, read after the tree of the tip.
func TestTheTreeOfTheDroppedCommitGitCannotReadAfterTheTipsIsUnread(t *testing.T) {
	read := 0
	ltRefuse(t, func(a []string) bool {
		if a[0] != "ls-tree" {
			return false
		}
		read++
		return read == 2
	})
}
