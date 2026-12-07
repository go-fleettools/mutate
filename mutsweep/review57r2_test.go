package main

import "testing"

// Round-2 review of #57 at d56f6443. Each test states what the gate must answer.

const r2Other = "package g\n\nfunc Two() int { return 2 }\n"

// Control: the swept guard's file is deleted by a later commit: refused.
func TestR2ControlSweptFileDeletedByALaterCommitIsRefused(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciDrop(t, work, "n.go")
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// FN: the same deletion done by --amend. The dropped commit is found, but its tree
// is read only for the files the commits of base..HEAD name, and none names n.go.
func TestR2SweptFileAmendedOutOfItsCommitIsRefused(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "rm", "-q", "--", "n.go")
	ciPut(t, work, "h.go", "package g\n\nfunc H() int { return 2 }\n")
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit h.go")
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// FN: a guard swept in a base file and amended out, leaving that file as the base
// has it: no pushed commit names o.go.
func TestR2SweptGuardInABaseFileAmendedOutIsRefused(t *testing.T) {
	work := ciRepo(t)
	guarded := ciGuarded + "\nfunc O(x int) (int, error) {\n\treturn x, nil\n}\n"
	ciCommit(t, work, "o.go", guarded)
	ciSweep(t, work, "o.go", guarded)
	ciPut(t, work, "o.go", ciBase)
	ciPut(t, work, "h.go", "package g\n\nfunc H() int { return 2 }\n")
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit h.go")
	ciWant(t, judged(t, work), "o.go:One  if with == nil")
}

// FN: a stash made at the swept commit is a ref that reaches it, so the amend that
// takes the guard out is no longer "this push".
func TestR2AStashHidesASweptGuardAmendedOut(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciPut(t, work, "h.go", "package g\n\nfunc H() int { return 3 }\n")
	gitIn(t, work, "stash", "push", "-q")
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// FP: a branch abandoned (deleted) after a sweep; a new branch from the same base
// that never held the guard, touching the same file, is refused for it.
func TestR2AnAbandonedBranchDoesNotRefuseTheNextOne(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "checkout", "-q", "-b", "restart", "main")
	gitIn(t, work, "branch", "-D", "feature")
	ciCommit(t, work, "n.go", r2Other)
	ciWant(t, judged(t, work))
}
