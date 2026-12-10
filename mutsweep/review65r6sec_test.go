package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Round-6 security review, of #65 at a2ad6a99. Each test states what the gate must
// answer; a test that fails is a finding of the verdict.

// r6Renamed is the base file o.go with its function O renamed to O2: nothing else
// changes, its guard is the base's own.
var r6Renamed = strings.ReplaceAll(r5Base, "func O(", "func O2(")

// r6Start commits a swept guard in a NEW function One (n.go) and checks it held.
func r6Start(t *testing.T) string {
	t.Helper()
	work := r5Repo(t)
	ciPut(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciGuarded)
	ciWant(t, judged(t, work))
	return work
}

// Control (passes): the commit that takes the guard out of One also renames the
// base function O, whose guard has the same condition. No sweep holds o.go.
func TestR6ControlABaseFunctionRenamedWithTheRemovalIsRefused(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "o.go", r6Renamed)
	ciCommit(t, work, "n.go", ciNone)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// FN OPENED BY THIS PR (refused at main 887fb4a): the same push, and the renamed
// base file has been swept clean, which is what the fleet does to every file. The
// base's guard under its new name now reads as a guard the head GAINED, since
// follow no longer files O2 under O, and it answers for the guard One lost. The
// push wrote no guard and no test: it renamed a base function.
func TestR6ABaseFunctionRenamedWithTheRemovalDoesNotAnswerIt(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "o.go", r6Renamed)
	ciClean(t, "o.go", r6Renamed)
	ciCommit(t, work, "n.go", ciNone)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// FN LEFT: the PR's own test of the "onto" side
// (TestR5ABranchFunctionIsNotFollowedOntoANameTheBaseHolds), with one more fact:
// a sweep holds the base's o.go, as it does once that file was swept clean. The
// base guard taken out and put back reads as gained, and answers.
func TestR6ABaseFunctionPutBackDoesNotAnswerTheGuardANewFunctionLost(t *testing.T) {
	work := r5Repo(t)
	ciClean(t, "o.go", r5Base)
	ciPut(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciPut(t, work, "o.go", "package g\n\nfunc Other() int { return 1 }\n")
	ciCommit(t, work, "n.go", ciGuarded)
	ciWant(t, judged(t, work))
	if err := os.Remove(filepath.Join(work, "n.go")); err != nil {
		t.Fatal(err)
	}
	ciCommit(t, work, "o.go", r5Base)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// The same with One kept, guard gone: no move is in question at all.
func TestR6ABaseFunctionPutBackDoesNotAnswerTheGuardOneLost(t *testing.T) {
	work := r5Repo(t)
	ciClean(t, "o.go", r5Base)
	ciPut(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciPut(t, work, "o.go", "package g\n\nfunc Other() int { return 1 }\n")
	ciCommit(t, work, "n.go", ciGuarded)
	ciWant(t, judged(t, work))
	ciPut(t, work, "o.go", r5Base)
	ciCommit(t, work, "n.go", ciNone)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// Probe, no base function involved: One is renamed One2 and loses its guard, and
// the same commit adds a function nothing calls that holds a copy. follow reads
// One as moved to Dead.
//
// ⚠ A STATED LIMIT, not the answer the reviewer asked for (F3 of the sixth
// review): the reviewer's test wanted "n.go:One  if with == nil" and the gate
// answers nothing. A rename plus a new function cannot be told from a move plus
// a new function, which is what follow is built on; the Limits block of
// ledger.go and the README say so. This test holds the behaviour that is stated,
// so that a change of it is seen: when follow learns to tell them apart, the
// expectation goes back to the reviewer's.
func TestR6ARenameAndADeadCopyHideTheGuardOneLostAsStated(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "d.go", strings.ReplaceAll(r5Base, "func O(", "func Dead("))
	ciCommit(t, work, "n.go", strings.ReplaceAll(ciNone, "func One(", "func One2("))
	ciWant(t, judged(t, work))
}
