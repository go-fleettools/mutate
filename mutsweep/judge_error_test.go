package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// judge answers a directory that is not inside a repository with an error and
// no verdict: the guard after baseOf (hook.go, judge) must hand it back, not
// read on with an empty base.
func TestJudgeOfADirectoryOutsideAnyRepositoryIsAnError(t *testing.T) {
	t.Setenv("GIT_CEILING_DIRECTORIES", t.TempDir())
	v, err := judge(t.TempDir(), "")
	if err == nil {
		t.Fatalf("judge of a directory with no repository returned no error: %+v", v)
	}
	if len(v.refused) != 0 || len(v.panics) != 0 {
		t.Errorf("judge returned a verdict beside its error: %+v", v)
	}
	// The error is baseOf's own: without the guard the later `git diff` fails too,
	// and err != nil alone cannot tell the two apart.
	if strings.Contains(err.Error(), "diff") {
		t.Errorf("the error is git diff's, not baseOf's: the guard after baseOf did not return: %v", err)
	}
}

// judge answers a push whose HEAD tree git cannot read with an error and no
// verdict: baseOf succeeds (it reads commits only), so it is the guard after
// `git diff` (hook.go, judge) that must hand the failure back, not read on as if
// nothing had changed.
func TestJudgeOfAPushGitCannotDiffIsAnError(t *testing.T) {
	work := newPushRepo(t)
	tree := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD^{tree}"))
	loose := filepath.Join(work, ".git", "objects", tree[:2], tree[2:])
	if err := os.Remove(loose); err != nil {
		t.Fatalf("the HEAD tree is not a loose object: %v", err)
	}
	v, err := judge(work, "")
	if err == nil {
		t.Fatalf("judge of a push whose diff git cannot read returned no error: %+v", v)
	}
	if len(v.refused) != 0 || len(v.panics) != 0 {
		t.Errorf("judge returned a verdict beside its error: %+v", v)
	}
}
