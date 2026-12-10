package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Round-5 security review of #57 at 26380fa1. Each test states what the gate must
// answer; a test that fails is a finding of the verdict.

// r5Base is a base function that holds the very refusal the branch sweeps in One
// (ciGuarded): the same condition and the same body.
const r5Base = "package g\n\nimport \"errors\"\n\nfunc O(with *int) error {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n"

// r5Repo is ciRepo over that base.
func r5Repo(t *testing.T) string {
	t.Helper()
	return removalRepo(t, map[string]string{"o.go": r5Base}, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
}

// r5Push commits a swept guard in a NEW function One (n.go), then deletes it in
// the next commit. With rename, the commit that adds One also renames the base
// function O, which One never was, to O2; O2 keeps its guard.
func r5Push(t *testing.T, work string, rename bool) verdictOf {
	t.Helper()
	ciPut(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	if rename {
		ciPut(t, work, "o.go", strings.ReplaceAll(r5Base, "func O(", "func O2("))
	}
	ciCommit(t, work, "n.go", ciGuarded)
	ciWant(t, judged(t, work)) // the guard is held: nothing removed yet
	ciCommit(t, work, "n.go", ciNone)
	return judged(t, work)
}

// Control: the swept guard of One, deleted by the next commit, is refused.
func TestR5ControlASweptGuardDeletedByTheNextCommitIsRefused(t *testing.T) {
	ciWant(t, r5Push(t, r5Repo(t), false), "n.go:One  if with == nil")
}

// FN: the same push, whose first commit also renames a base function that holds
// the same refusal. One is new, was swept, and lost its guard; it is still One in
// the head. Renaming another function must not make that removal disappear.
func TestR5ARenamedBaseFunctionDoesNotHideTheGuardANewFunctionLost(t *testing.T) {
	ciWant(t, r5Push(t, r5Repo(t), true), "n.go:One  if with == nil")
}

// FN, the same with no rename at all: the commit that adds One DELETES the base
// function O, and the commit that takes the guard out of One adds a function
// nothing calls, in another file, holding the same refusal. The ledger reads One
// as O moved and its guard as the base's own; the base check reads Dead as O
// moved. Each excuses the other, and the swept guard of One is gone.
func TestR5ADeletedBaseFunctionAndADeadCopyDoNotHideTheGuardANewFunctionLost(t *testing.T) {
	work := r5Repo(t)
	ciPut(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciPut(t, work, "o.go", "package g\n\nfunc Other() int { return 1 }\n")
	ciCommit(t, work, "n.go", ciGuarded)
	ciWant(t, judged(t, work)) // the guard is held: nothing removed yet
	ciPut(t, work, "d.go", strings.ReplaceAll(r5Base, "func O(", "func Dead("))
	ciCommit(t, work, "n.go", ciNone)
	v := judged(t, work)
	if len(v.removed) == 0 && len(v.unread) == 0 {
		t.Errorf("neither refused nor unread: the swept guard of n.go:One is gone")
	}
}

// HOLDS (passes): the guard is amended away with its file (refused, the control),
// and the same two commits follow. The dropped commit holds One and O; rekey files
// both under O, two copies over the base's one, so the push is still refused,
// though under the name o.go:O, a function the push did not take a guard from.
func TestR5ARenamedBaseFunctionDoesNotHideTheGuardADroppedCommitHeld(t *testing.T) {
	work := r5Repo(t)
	ciPut(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciGuarded)
	if err := os.Remove(filepath.Join(work, "n.go")); err != nil {
		t.Fatal(err)
	}
	r4Amend(t, work, "h.go", r4H)
	ciWant(t, judged(t, work), "n.go:One  if with == nil") // control
	ciPut(t, work, "o.go", strings.ReplaceAll(r5Base, "func O(", "func O2("))
	ciCommit(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciNone)
	if v := judged(t, work); len(v.removed) != 1 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q, want one removal", removedOf(v), v.unread)
	}
}
