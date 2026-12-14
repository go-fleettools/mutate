package main

import (
	"path"
	"path/filepath"
	"strings"
	"testing"
)

// mutate#81, invariant 3b (ledger.go): a guard only a commit the push dropped held
// (an amend, a reset, a rebase) is refused if and only if a sweep of it found it
// not caught. Neither the base nor the head holds it, and a draft no sweep showed
// to be dead is no removal.

// dvSweepAs files every refusal of src as a sweep that found verdict v.
func dvSweepAs(t *testing.T, work, file, src string, v verdict) {
	t.Helper()
	fns, err := funcsOf(".", path.Base(file), []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var rs []result
	for _, fn := range fns {
		for _, r := range fn.refs {
			rs = append(rs, result{guard: guard{file: path.Base(file), line: r.line, cond: r.cond}, verdict: v})
		}
	}
	if len(rs) == 0 {
		t.Fatalf("no refusal in %s", file)
	}
	if err := noteBranch(filepath.Join(work, filepath.FromSlash(file)), []byte(src), rs); err != nil {
		t.Fatal(err)
	}
}

// dvDrafted commits the guarded n.go, after the sweeps (in order) found what they
// found, then amends it out of its commit: only a dropped commit held it.
func dvDrafted(t *testing.T, sweeps ...verdict) (root, base string) {
	t.Helper()
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciGuarded)
	for _, v := range sweeps {
		dvSweepAs(t, work, "n.go", ciGuarded, v)
	}
	ciCommit(t, work, "n.go", ciGuarded)
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	return rootOf(t, work), base
}

func dvRemoved(root, base string) verdictOf {
	v := verdictOf{root: root}
	judgeRemoved(&v, base, false)
	return v
}

// Witness: swept as caught, then amended away: nothing is removed. (Fails at main.)
func TestADraftSweptAsCaughtAndAmendedAwayIsNotRemoved(t *testing.T) {
	root, base := dvDrafted(t, caught)
	if v := dvRemoved(root, base); len(v.removed) != 0 || len(v.unread) != 0 || len(v.failed) != 0 {
		t.Fatalf("removed %q unread %q failed %q", removedOf(v), v.unread, v.failed)
	}
}

// Witness: never swept, then amended away: nothing is removed.
func TestADraftNeverSweptAndAmendedAwayIsNotRemoved(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	if v := dvRemoved(rootOf(t, work), base); len(v.removed) != 0 || len(v.unread) != 0 || len(v.failed) != 0 {
		t.Fatalf("removed %q unread %q failed %q", removedOf(v), v.unread, v.failed)
	}
}

// Controls: the abuse the ledger exists for stays refused, whatever the sweep that
// found the guard dead called it.
func TestADraftSweptAsNotCaughtAndAmendedAwayIsRemoved(t *testing.T) {
	for name, v := range map[string]verdict{"survived": survived, "hung": hung, "caught by PANIC": caughtByPanic, "unread": unread} {
		t.Run(name, func(t *testing.T) {
			root, base := dvDrafted(t, v)
			if got := dvRemoved(root, base); len(got.removed) != 1 || len(got.unread) != 0 {
				t.Fatalf("removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
			}
		})
	}
}

// The LAST sweep of a guard decides: a test written after a survivor holds it, and
// one that stops holding it does not.
func TestTheLastSweepOfADraftDecides(t *testing.T) {
	for name, tc := range map[string]struct {
		sweeps  []verdict
		removed int
	}{
		"survived, then caught": {[]verdict{survived, caught}, 0},
		"caught, then survived": {[]verdict{caught, survived}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			root, base := dvDrafted(t, tc.sweeps...)
			if got := dvRemoved(root, base); len(got.removed) != tc.removed || len(got.unread) != 0 {
				t.Fatalf("removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
			}
		})
	}
}

// A legacy entry (filed by a version that kept no verdict) is settled by a fresh
// sweep of the same guard: caught lifts the refusal, survived keeps it.
func TestAFreshSweepSettlesALegacyEntry(t *testing.T) {
	for name, tc := range map[string]struct {
		v       verdict
		removed int
	}{
		"no verdict, then caught":   {caught, 0},
		"no verdict, then survived": {survived, 1},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciFiled(t, work, "n.go", ciGuarded)
			ciPut(t, work, "n.go", ciGuarded)
			dvSweepAs(t, work, "n.go", ciGuarded, tc.v)
			ciCommit(t, work, "n.go", ciGuarded)
			ciPut(t, work, "n.go", ciNone)
			gitIn(t, work, "add", "-A")
			gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
			_, base, err := baseOf(work)
			if err != nil {
				t.Fatal(err)
			}
			if got := dvRemoved(rootOf(t, work), base); len(got.removed) != tc.removed || len(got.unread) != 0 {
				t.Fatalf("removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
			}
		})
	}
}

// Fail closed: an entry no verdict was filed for (an older ledger, or one written
// by hand) is not caught, and a verdict this version does not know is not either.
func TestADraftWhoseVerdictIsMissingOrUnknownIsRemoved(t *testing.T) {
	for name, file := range map[string]func(t *testing.T, work string){
		"no verdict": func(t *testing.T, work string) { ciFiled(t, work, "n.go", ciGuarded) },
		"unknown verdict": func(t *testing.T, work string) {
			ciFiled(t, work, "n.go", ciGuarded)
			fns, _ := funcsOf(".", "n.go", []byte(ciGuarded))
			root, _, err := baseOf(work)
			if err != nil {
				t.Fatal(err)
			}
			for key, fn := range fns {
				for _, r := range fn.refs {
					if err := addJudged(root, "feature", nil, map[string]string{verdictKey("feature", "n.go", key, r.cond, r.body): "held, apparently"}); err != nil {
						t.Fatal(err)
					}
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciPut(t, work, "n.go", ciGuarded)
			ciCommit(t, work, "n.go", ciGuarded)
			file(t, work)
			ciPut(t, work, "n.go", ciNone)
			gitIn(t, work, "add", "-A")
			gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
			_, base, err := baseOf(work)
			if err != nil {
				t.Fatal(err)
			}
			if got := dvRemoved(rootOf(t, work), base); len(got.removed) != 1 {
				t.Fatalf("removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
			}
		})
	}
}

// The abuse variant: the guard AND the test that caught it are both deleted in the
// draft. The sweep found it caught, and the pushed tree holds neither the guard nor
// anything that was leaning on it, so it is not a removal; had the guard survived
// the sweep it would be refused (above), whatever else the draft deleted.
func TestADraftAndItsTestBothAmendedAwayIsNotRemoved(t *testing.T) {
	work := ciRepo(t)
	test := "package g\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) {\n\tif One(nil) == nil {\n\t\tt.Fatal(\"nil accepted\")\n\t}\n}\n"
	// The test is committed before the sweep: a verdict measured with a test no
	// commit holds is filed unread (draftrecord_test.go).
	ciPut(t, work, "n_test.go", test)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", "its test")
	ciPut(t, work, "n.go", ciGuarded)
	dvSweepAs(t, work, "n.go", ciGuarded, caught)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", "guard")
	gitIn(t, work, "rm", "-q", "--", "n.go", "n_test.go")
	gitIn(t, work, "commit", "-q", "--amend", "--allow-empty", "-m", "nothing of it")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	if got := dvRemoved(rootOf(t, work), base); len(got.removed) != 0 || len(got.unread) != 0 || len(got.failed) != 0 {
		t.Fatalf("removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}

// Control: a guard the merge base holds, deleted by a commit of the push, is a
// removal whatever the ledger says of it (removed.go compares with the base).
func TestAGuardOfTheBaseDeletedIsStillRemoved(t *testing.T) {
	work := removalRepo(t, map[string]string{"o.go": ciBaseDraft}, map[string]string{"h.go": "package g\n"})
	dvSweepAs(t, work, "o.go", ciBaseDraft, caught)
	ciCommit(t, work, "o.go", ciBase)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	v := dvRemoved(rootOf(t, work), base)
	if got := removedOf(v); len(got) != 1 || !strings.HasPrefix(got[0], "o.go:") {
		t.Fatalf("removed %q unread %q failed %q", got, v.unread, v.failed)
	}
}

// dvSweepModeAs is dvSweepAs for a sweep in a given mutation mode.
func dvSweepModeAs(t *testing.T, work, file, src string, v verdict, deletion bool) {
	t.Helper()
	fns, err := funcsOf(".", path.Base(file), []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var rs []result
	for _, fn := range fns {
		for _, r := range fn.refs {
			rs = append(rs, result{guard: guard{file: path.Base(file), line: r.line, cond: r.cond}, verdict: v})
		}
	}
	if err := noteBranchAs(filepath.Join(work, filepath.FromSlash(file)), []byte(src), rs, deletion); err != nil {
		t.Fatal(err)
	}
}

// dvAmendedAway commits the guarded n.go and amends it out, as dvDrafted does after
// its sweeps.
func dvAmendedAway(t *testing.T, work string) (root, base string) {
	t.Helper()
	ciCommit(t, work, "n.go", ciGuarded)
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	return rootOf(t, work), base
}

// The verdict is the branch's own: a caught sweep on another branch of the clone
// does not lift what this branch's sweep found not caught (review of #83).
func TestAnotherBranchsCaughtSweepDoesNotLiftThisBranchsSurvived(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciGuarded)
	dvSweepAs(t, work, "n.go", ciGuarded, survived)
	gitIn(t, work, "checkout", "-q", "-b", "other")
	dvSweepAs(t, work, "n.go", ciGuarded, caught)
	gitIn(t, work, "checkout", "-q", "feature")
	root, base := dvAmendedAway(t, work)
	if got := dvRemoved(root, base); len(got.removed) != 1 {
		t.Fatalf("survived on feature, caught on other: removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}

// Same from a linked worktree, which shares the ledger.
func TestAWorktreesCaughtSweepDoesNotLiftThisBranchsSurvived(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciGuarded)
	dvSweepAs(t, work, "n.go", ciGuarded, survived)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, work, "worktree", "add", "-q", "-b", "wt", wt)
	ciPut(t, wt, "n.go", ciGuarded)
	dvSweepAs(t, wt, "n.go", ciGuarded, caught)
	root, base := dvAmendedAway(t, work)
	if got := dvRemoved(root, base); len(got.removed) != 1 {
		t.Fatalf("survived here, caught in worktree: removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}

// The other side of the same rule: a caught sweep of THIS branch still settles it.
func TestThisBranchsCaughtSweepStillSettlesItsDraft(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciGuarded)
	gitIn(t, work, "checkout", "-q", "-b", "other")
	dvSweepAs(t, work, "n.go", ciGuarded, survived)
	gitIn(t, work, "checkout", "-q", "feature")
	dvSweepAs(t, work, "n.go", ciGuarded, caught)
	root, base := dvAmendedAway(t, work)
	if got := dvRemoved(root, base); len(got.removed) != 0 {
		t.Fatalf("caught here, survived on other: removed %q", removedOf(got))
	}
}

// "Not a mutant" ran no test against the guard: it lifts nothing.
func TestALaterNotAMutantDoesNotLiftASurvived(t *testing.T) {
	root, base := dvDrafted(t, survived, noBuild)
	if got := dvRemoved(root, base); len(got.removed) != 1 {
		t.Fatalf("survived then not-a-mutant: removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}

// Only a deletion's verdict says whether a guard's removal is caught: a boundary
// sweep that caught its mutant does not replace a deletion that survived.
func TestABoundarySweepCaughtDoesNotLiftADeletionSurvived(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciGuarded)
	dvSweepModeAs(t, work, "n.go", ciGuarded, survived, true)
	dvSweepModeAs(t, work, "n.go", ciGuarded, caught, false)
	root, base := dvAmendedAway(t, work)
	if got := dvRemoved(root, base); len(got.removed) != 1 {
		t.Fatalf("deletion survived, boundary caught: removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}

// A boundary sweep alone says nothing about the deletion: the draft stays refused.
func TestABoundarySweepAloneDoesNotSettleADraft(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciGuarded)
	dvSweepModeAs(t, work, "n.go", ciGuarded, caught, false)
	root, base := dvAmendedAway(t, work)
	if got := dvRemoved(root, base); len(got.removed) != 1 {
		t.Fatalf("boundary caught alone: removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}

// A detached HEAD names no branch: its sweeps settle nothing.
func TestADetachedSweepSettlesNothing(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciGuarded)
	gitIn(t, work, "checkout", "-q", "--detach")
	dvSweepAs(t, work, "n.go", ciGuarded, caught)
	gitIn(t, work, "checkout", "-q", "feature")
	root, base := dvAmendedAway(t, work)
	if got := dvRemoved(root, base); len(got.removed) != 1 {
		t.Fatalf("caught on a detached HEAD: removed %q unread %q failed %q", removedOf(got), got.unread, got.failed)
	}
}
