package main

import (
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

func TestACaughtBranchOnlyGuardTheBranchDropsRemovesNothing(t *testing.T) {
	work := sweptNewAs(t, caught)
	commitNew(t, work, newUnguarded)
	if v := judged(t, work); len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
}

func TestAWholeBranchOnlyFileOfCaughtGuardsDroppedRemovesNothing(t *testing.T) {
	work := sweptNewAs(t, caught)
	gitIn(t, work, "rm", "-q", "n.go")
	gitIn(t, work, "commit", "-m", "drop it")
	if v := judged(t, work); len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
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
