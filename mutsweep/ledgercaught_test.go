package main

import (
	"io"
	"path/filepath"
	"testing"
)

// A guard that exists only on a branch and was CAUGHT when swept removes nothing
// if the branch drops it; one the sweep did not cleanly catch still does (the 12th
// recurrence: fix49_test.go, ledgerbase_test.go and ledgerinvariant_test.go hold
// that, unchanged).

// sweptNewAs is a branch that wrote the guard in a new file and swept it, the
// suite's answers being rs.
func sweptNewAs(t *testing.T, vs ...verdict) string {
	t.Helper()
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
	var rs []result
	for _, v := range vs {
		rs = append(rs, result{guard: guard{dir: work, file: "n.go", line: 4, cond: "with == nil"}, verdict: v})
	}
	if err := noteBranch(filepath.Join(work, "n.go"), []byte(newGuarded), rs); err != nil {
		t.Fatal(err)
	}
	return work
}

// A CAUGHT guard exempts only work never published: a commit the push DROPPED
// (amended away here) that no remote ref reaches.
func TestACaughtGuardInACommitAmendedAwayBeforeAnyPushRemovesNothing(t *testing.T) {
	work := sweptNewAs(t, caught)
	logBegunLongAgo(t, work)
	commitNew(t, work, newUnguarded, "--amend")
	if v := judged(t, work); len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
}

func TestAWholeFileOfCaughtGuardsAmendedAwayBeforeAnyPushRemovesNothing(t *testing.T) {
	work := sweptNewAs(t, caught)
	logBegunLongAgo(t, work)
	gitIn(t, work, "rm", "-q", "n.go")
	gitIn(t, work, "commit", "--amend", "--allow-empty", "-m", "drop it")
	if v := judged(t, work); len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
}

// The reviewer's first scenario (mutate#103): commit 1 holds the guard, the sweep
// says caught, commit 2 deletes it. The guard is in a commit of the push: a removal.
func TestACaughtGuardCommittedInThePushAndDeletedByALaterCommitIsARemoval(t *testing.T) {
	work := sweptNewAs(t, caught)
	commitNew(t, work, newUnguarded)
	if got := removedOf(judged(t, work)); len(got) != 1 || got[0] != "n.go:New  if with == nil" {
		t.Errorf("removed = %q", got)
	}
}

func TestACaughtFileCommittedInThePushAndDeletedWholeByALaterCommitIsARemoval(t *testing.T) {
	work := sweptNewAs(t, caught)
	gitIn(t, work, "rm", "-q", "n.go")
	gitIn(t, work, "commit", "-m", "drop it")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("removed = %q", got)
	}
}

// The reviewer's other scenario: the guard was published on a feature branch that
// has not merged, then amended away. A remote ref reaches the dropped commit.
func TestACaughtGuardPushedToAFeatureBranchAndAmendedAwayIsARemoval(t *testing.T) {
	work := sweptNewAs(t, caught)
	gitIn(t, work, "push", "origin", "feature")
	commitNew(t, work, newUnguarded, "--amend")
	if got := removedOf(judged(t, work)); len(got) != 1 || got[0] != "n.go:New  if with == nil" {
		t.Errorf("removed = %q", got)
	}
}

// A sweep whose caught exits hold a runner's own status (127: command not found)
// read every mutant as caught: none of it is a clean catch, whole file deleted too.
func TestACaughtVerdictUnderASuspectExitSetIsNeverFiledAsACleanCatch(t *testing.T) {
	for name, cfg := range map[string]config{
		"suspect caught exit": {caughtExit: "1,127"},
		"unreadable set":      {caughtExit: "not-a-number"},
	} {
		t.Run(name, func(t *testing.T) {
			work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
			rs := []result{{guard: guard{dir: work, file: "n.go", line: 4, cond: "with == nil"}, verdict: caught}}
			if err := writeRecords(cfg, rs, io.Discard); err != nil {
				t.Fatal(err)
			}
			l, err := readLedger(rootOf(t, work))
			if err != nil || len(l.Caught) != 0 || len(l.Branches) != 1 {
				t.Fatalf("ledger = %+v, %v", l, err)
			}
			gitIn(t, work, "rm", "-q", "n.go")
			gitIn(t, work, "commit", "--amend", "--allow-empty", "-m", "drop it")
			if got := removedOf(judged(t, work)); len(got) != 1 {
				t.Errorf("removed = %q", got)
			}
		})
	}
}

// The same sweep under the default exit set is a clean catch.
func TestACaughtVerdictUnderTheDefaultExitSetIsFiledAsACleanCatch(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
	rs := []result{{guard: guard{dir: work, file: "n.go", line: 4, cond: "with == nil"}, verdict: caught}}
	if err := writeRecords(config{}, rs, io.Discard); err != nil {
		t.Fatal(err)
	}
	if l, err := readLedger(rootOf(t, work)); err != nil || len(l.Caught) != 1 || len(l.Branches) != 0 {
		t.Fatalf("ledger = %+v, %v", l, err)
	}
}

func TestABranchOnlyGuardNoCleanCatchHeldIsStillRemovedWhenDropped(t *testing.T) {
	for name, vs := range map[string][]verdict{
		"survived":                         {survived},
		"hung":                             {hung},
		"caught by panic":                  {caughtByPanic},
		"unread":                           {unread},
		"no verdict":                       {""},
		"caught then survived at one line": {caught, survived},
		"survived then caught at one line": {survived, caught},
	} {
		t.Run(name, func(t *testing.T) {
			work := sweptNewAs(t, vs...)
			commitNew(t, work, newUnguarded)
			if got := removedOf(judged(t, work)); len(got) != 1 || got[0] != "n.go:New  if with == nil" {
				t.Errorf("removed = %q", got)
			}
		})
	}
}

func TestAnEntryFiledBeforeVerdictsWereRecordedIsTakenAsSurvived(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
	root := rootOf(t, work)
	old := []ledgerEntry{{File: "n.go", Fn: "New", Cond: "with == nil", Body: "return -1"}}
	fns, err := funcsOf(".", "n.go", []byte(newGuarded))
	if err != nil {
		t.Fatal(err)
	}
	old[0].Cond, old[0].Body = fns["New"].refs[0].cond, fns["New"].refs[0].body
	if err := addToLedger(root, "feature", old); err != nil {
		t.Fatal(err)
	}
	commitNew(t, work, newUnguarded)
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("removed = %q", got)
	}
}

func TestACleanCatchIsFiledApartFromTheEntriesThatCount(t *testing.T) {
	work := sweptNewAs(t, caught)
	l, err := readLedger(rootOf(t, work))
	if err != nil || len(l.Branches) != 0 || len(l.Caught) != 1 {
		t.Fatalf("ledger = %+v, %v", l, err)
	}
	for _, es := range l.Caught {
		if len(es) != 1 || es[0].File != "n.go" || es[0].Fn != "New" {
			t.Errorf("entries %+v", es)
		}
	}
	// Filed twice, it is one entry.
	if err := noteBranch(filepath.Join(work, "n.go"), []byte(newGuarded), []result{{guard: guard{file: "n.go", line: 4, cond: "with == nil"}, verdict: caught}}); err != nil {
		t.Fatal(err)
	}
	if l, err = readLedger(rootOf(t, work)); err != nil || len(l.Caught) != 1 {
		t.Fatalf("ledger = %+v, %v", l, err)
	}
	for _, es := range l.Caught {
		if len(es) != 1 {
			t.Errorf("entries %+v", es)
		}
	}
}
