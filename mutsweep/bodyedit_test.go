package main

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// go-widgets/toolkit, virtual/virtual.go, VirtualList.ensure, 2026-12-22: v0.25.0
// refused a push with
//
//	refusal removed  virtual/virtual.go:VirtualList.ensure  if v.closed  (its returned value or error changed)
//
// for a closed branch that rebuilt its index unconditionally and, in the head,
// rebuilt it only `if v.idx == nil || ...`. Nothing was lost: a sweep of the head
// asked about the guard and about the condition inserted into it, and a test failed
// on an assertion for each. These tests hold that rule and the cases it must not
// reach (bodyedit.go).

const (
	beBase = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\treturn 1\n\t}\n\treturn b\n}\n"
	// A condition is inserted into the guard's body: lines 4 and 5 are sites.
	beHead = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\treturn 2\n\t\t}\n\t\treturn 1\n\t}\n\treturn b\n}\n"
	// A body of a guard that only lost a statement: no condition is inserted.
	beWrite     = "package g\n\nfunc H(ok bool, w interface{ WriteHeader(int) }) {\n\tif !ok {\n\t\tw.WriteHeader(403)\n\t\treturn\n\t}\n}\n"
	beWriteLess = "package g\n\nfunc H(ok bool, w interface{ WriteHeader(int) }) {\n\tif !ok {\n\t\treturn\n\t}\n}\n"
	// The inserted condition spelled twice, where the base spelled it once.
	beBaseInner = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\treturn 2\n\t\t}\n\t\treturn 1\n\t}\n\treturn b\n}\n"
	beHeadTwice = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\treturn 2\n\t\t}\n\t\tif b > 0 {\n\t\t\treturn 3\n\t\t}\n\t\treturn 1\n\t}\n\treturn b\n}\n"

	beGone = "f.go:F  if a < 0  (its returned value or error changed)"
)

// beRepo is a clone whose branch edits f.go from base to head.
func beRepo(t *testing.T, base, head string) string {
	t.Helper()
	return removalRepo(t, map[string]string{"f.go": base}, map[string]string{"f.go": head})
}

// beSweep files the record of a sweep of head: it asked about lines (every site of
// head when lines is nil, as a full sweep does) and left needed unheld.
func beSweep(t *testing.T, head string, lines []int, needed ...entry) {
	t.Helper()
	rec := record{Version: recordVersion, SHA256: contentKey([]byte(head)), File: "f.go", Guards: 2, Lines: lines, Needed: needed, At: time.Now()}
	if err := storeRecord(rec); err != nil {
		t.Fatal(err)
	}
}

func TestAConditionInsertedIntoAGuardTheSweepCaughtByAssertionIsNotARemoval(t *testing.T) {
	for name, rec := range map[string]func(t *testing.T){
		"-only sweep of the two lines": func(t *testing.T) { beSweep(t, beHead, []int{4, 5}) },
		"a full sweep":                 func(t *testing.T) { beSweep(t, beHead, nil) },
		"another line survived":        func(t *testing.T) { beSweep(t, beHead, []int{4, 5, 8}, entry{Line: 8, Verdict: survived}) },
	} {
		t.Run(name, func(t *testing.T) {
			work := beRepo(t, beBase, beHead)
			ciWant(t, judged(t, work), beGone) // no sweep yet: refused
			rec(t)
			v := judged(t, work)
			ciWant(t, v)
			if len(v.refused) != 0 {
				t.Errorf("refused %v", v.refused)
			}
			if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 0 || strings.Contains(why, "refusal removed") {
				t.Errorf("exit %d:\n%s", code, why)
			}
		})
	}
}

// Everything else stays refused.
func TestABodyEditedInPlaceStaysRefusedUnlessEveryLineIsCaughtByAssertion(t *testing.T) {
	for name, tc := range map[string]struct {
		base, head string
		rec        func(t *testing.T)
	}{
		// 1. The body only lost a statement: nothing was inserted, whatever was swept.
		"a body that only lost statements": {beWrite, beWriteLess, func(t *testing.T) {
			beSweep(t, beWriteLess, []int{4})
		}},
		// 2. An inserted condition whose line is not caught by an assertion.
		"the inserted condition was caught by PANIC": {beBase, beHead, func(t *testing.T) {
			beSweep(t, beHead, []int{4, 5}, entry{Line: 5, Verdict: caughtByPanic})
		}},
		"the inserted condition survived": {beBase, beHead, func(t *testing.T) {
			beSweep(t, beHead, []int{4, 5}, entry{Line: 5, Verdict: survived})
		}},
		"the inserted condition hung": {beBase, beHead, func(t *testing.T) {
			beSweep(t, beHead, []int{4, 5}, entry{Line: 5, Verdict: hung})
		}},
		"the inserted condition was never swept": {beBase, beHead, func(t *testing.T) {
			beSweep(t, beHead, []int{4})
		}},
		"one of two inserted conditions was never swept": {beBaseInner, beHeadTwice, func(t *testing.T) {
			beSweep(t, beHeadTwice, []int{4, 5})
		}},
		// 3. The guard line itself is not caught.
		"the guard survived": {beBase, beHead, func(t *testing.T) {
			beSweep(t, beHead, []int{4, 5}, entry{Line: 4, Verdict: survived})
		}},
		"the guard was caught by PANIC": {beBase, beHead, func(t *testing.T) {
			beSweep(t, beHead, []int{4, 5}, entry{Line: 4, Verdict: caughtByPanic})
		}},
		"the guard was never swept": {beBase, beHead, func(t *testing.T) {
			beSweep(t, beHead, []int{5})
		}},
		// 4. A record of other bytes.
		"a stale record": {beBase, beHead, func(t *testing.T) {
			beSweep(t, beHead+"\n", []int{4, 5})
		}},
		"no record": {beBase, beHead, func(t *testing.T) {}},
		// What judgeFile refuses of a record, this refuses too.
		"a record from a newer mutsweep": {beBase, beHead, func(t *testing.T) {
			rec := record{Version: recordVersion + 1, SHA256: contentKey([]byte(beHead)), File: "f.go", Lines: []int{4, 5}, At: time.Now()}
			if err := storeRecord(rec); err != nil {
				t.Fatal(err)
			}
		}},
		"a record that called a runner status a failed test": {beBase, beHead, func(t *testing.T) {
			rec := record{Version: recordVersion, Caught: []int{71}, SHA256: contentKey([]byte(beHead)), File: "f.go", Lines: []int{4, 5}, At: time.Now()}
			if err := storeRecord(rec); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			tc.rec(t)
			v := judged(t, work)
			if got := removedOf(v); len(got) != 1 || !strings.HasPrefix(got[0], "f.go:") || !strings.Contains(got[0], "(its returned value or error changed)") {
				t.Errorf("removed %q (unread %q failed %q)", got, v.unread, v.failed)
			}
		})
	}
}

// mutate#92: triage.go's `if hasTestMain(pkgDir) { return notRun(...) }` keeps its
// guard, and its unconditional return becomes three conditional ones. The guard
// then falls through on some inputs, which is a weakening unless each condition is
// held: the head's sweep asked about the guard (line 4) and about the conditions
// (lines 5, 8 and 11).
const (
	beTriBase = "package g\n\nfunc T(dir string, mains []string, err error) int {\n\tif hasTestMain(dir) {\n\t\treturn notRun(\"its own TestMain\")\n\t}\n\treturn 0\n}\n"
	beTriHead = "package g\n\nfunc T(dir string, mains []string, err error) int {\n\tif hasTestMain(dir) {\n\t\tif len(mains) > 1 {\n\t\t\treturn notRun(\"several\")\n\t\t}\n\t\tif err != nil {\n\t\t\treturn notRun(err.Error())\n\t\t}\n\t\tif err = check(dir); err != nil {\n\t\t\treturn notRun(err.Error())\n\t\t}\n\t}\n\treturn 0\n}\n"
)

// beOpen is what the verdict refuses: removals and refusals never swept.
func beOpen(v verdictOf) []string {
	out := removedOf(v)
	for f, why := range v.refused {
		out = append(out, f+": "+strings.Join(why, "; "))
	}
	return out
}

// FLIPPED (mutate#119, R3). This used to be accepted once the three conditions were
// held by assertion. Proof it cannot be: the base refuses with
// notRun("its own TestMain") and no head return has that value, so the returned
// values differ and equivalence of the refusals is not provable syntactically (a
// condition held by an assertion shows the condition is tested, not that it leads
// to the base's refusal: `if verbose { return nil }` or a println beside an
// unrelated refusal passes the same check, maybebound_test.go). By the rule that a
// changed returned value is a changed refusal, the loss is reported, and the
// Refusal-Removed trailer of a reviewer is the way through (the twin below).
func TestTheGuardKeptWithItsUnconditionalReturnReplacedByHeldConditionsIsReportedLost(t *testing.T) {
	work := beRepo(t, beTriBase, beTriHead)
	beSweep(t, beTriHead, []int{4, 5, 8, 11})
	if got := beOpen(judged(t, work)); len(got) == 0 {
		t.Error("accepted: the returned values differ from the base's")
	}
}

func TestTheGuardKeptWithItsUnconditionalReturnReplacedByHeldConditionsAndATrailerIsAccepted(t *testing.T) {
	work := removalRepo(t, map[string]string{"f.go": beTriBase}, map[string]string{"f.go": beTriHead},
		"-m", "Refusal-Removed: f.go:T: hasTestMain(dir): the three conditions return notRun, reviewed")
	beSweep(t, beTriHead, []int{4, 5, 8, 11})
	v := judged(t, work)
	if got := beOpen(v); len(got) != 0 || len(v.unread) != 0 || len(v.failed) != 0 {
		t.Errorf("refused %q (unread %q failed %q)", got, v.unread, v.failed)
	}
}

func TestTheGuardKeptWithItsUnconditionalReturnReplacedByConditionsStaysRefusedWhenOneIsNotHeld(t *testing.T) {
	for name, needed := range map[string]entry{
		"survived":        {Line: 8, Verdict: survived},
		"caught by PANIC": {Line: 11, Verdict: caughtByPanic},
		"the first":       {Line: 5, Verdict: survived},
	} {
		t.Run(name, func(t *testing.T) {
			work := beRepo(t, beTriBase, beTriHead)
			beSweep(t, beTriHead, []int{4, 5, 8, 11}, needed)
			if got := beOpen(judged(t, work)); len(got) == 0 {
				t.Error("accepted")
			}
		})
	}
	t.Run("one condition not swept", func(t *testing.T) {
		work := beRepo(t, beTriBase, beTriHead)
		beSweep(t, beTriHead, []int{4, 5, 8})
		if got := beOpen(judged(t, work)); len(got) == 0 {
			t.Error("accepted")
		}
	})
}

// The hook reads the working tree as the head for a push that follows a commit of
// its own command.
func TestABodyEditedInPlaceIsJudgedOnTheWorkingTree(t *testing.T) {
	work := beRepo(t, beBase, beBase+"\n// c\n")
	if err := os.WriteFile(filepath.Join(work, "f.go"), []byte(beHead), 0o644); err != nil {
		t.Fatal(err)
	}
	v := &verdictOf{root: work}
	_, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	r := removal{file: "f.go", fn: "F", cond: "a < 0", changed: true, edit: editSite{was: 4, now: 4}}
	if bodyEditCaught(v, base, true, r) {
		t.Error("no sweep, yet answered")
	}
	beSweep(t, beHead, []int{4, 5})
	if !bodyEditCaught(v, base, true, r) {
		t.Error("the sweep of the working tree does not answer")
	}
	if bodyEditCaught(v, base, false, r) {
		t.Error("the committed head is not the edited one, yet answered")
	}
}

func TestBodyEditCaughtIsFalseWhatItCannotRead(t *testing.T) {
	work := beRepo(t, beBase, beHead)
	beSweep(t, beHead, []int{4, 5})
	v := &verdictOf{root: work}
	_, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	ok := removal{file: "f.go", fn: "F", cond: "a < 0", changed: true, edit: editSite{was: 4, now: 4}}
	if !bodyEditCaught(v, base, false, ok) {
		t.Fatal("the control is refused")
	}
	for name, r := range map[string]removal{
		"not an edit":                 {file: "f.go", fn: "F", cond: "a < 0"},
		"no lines":                    {file: "f.go", fn: "F", cond: "a < 0", changed: true},
		"a file the base lacks":       {file: "nope.go", fn: "F", cond: "a < 0", changed: true, edit: editSite{was: 4, now: 4}},
		"a line that is no `if`":      {file: "f.go", fn: "F", cond: "a < 0", changed: true, edit: editSite{was: 4, now: 3}},
		"another condition":           {file: "f.go", fn: "F", cond: "a > 0", changed: true, edit: editSite{was: 4, now: 4}},
		"a head line that is no site": {file: "f.go", fn: "F", cond: "a < 0", changed: true, edit: editSite{was: 4, now: 4}},
	} {
		if name == "a head line that is no site" {
			continue
		}
		if bodyEditCaught(v, base, false, r) {
			t.Errorf("%s: answered", name)
		}
	}
	// A file that does not parse, and a generated one, are not read.
	bad := "package g\n\nfunc F( {\n"
	gen := "// Code generated by x. DO NOT EDIT.\n\n" + beHead
	for name, src := range map[string]string{"unparsable": bad, "generated": gen} {
		w := beRepo(t, beBase, src)
		beSweep(t, src, []int{4, 5, 6, 7})
		_, b, err := hookBaseOf(w, "")
		if err != nil {
			t.Fatal(err)
		}
		shifted := ok
		if name == "generated" {
			shifted.edit.now = 6 // two header lines: the guard is on 6, its inserted condition on 7
			beSweep(t, src, []int{6, 7})
		}
		if bodyEditCaught(&verdictOf{root: w}, b, false, shifted) {
			t.Errorf("%s: answered", name)
		}
	}
}

func TestCaughtByAssertionAsksEverySite(t *testing.T) {
	sites := []guard{{line: 4}, {line: 5}, {line: 9, kind: "branch"}}
	for name, tc := range map[string]struct {
		rec   record
		lines []int
		want  bool
	}{
		"both asked":               {record{Lines: []int{4, 5}}, []int{4, 5}, true},
		"one not asked":            {record{Lines: []int{4}}, []int{4, 5}, false},
		"not a site":               {record{Lines: []int{4, 6}}, []int{4, 6}, false},
		"held by a full sweep":     {record{Guards: 2}, []int{4, 5}, true},
		"an older full sweep":      {record{Guards: 1}, []int{4, 5}, false},
		"a branch needs all sites": {record{Guards: 2}, []int{9}, false},
		"a branch asked":           {record{Lines: []int{9}}, []int{9}, true},
		"one listed as needed":     {record{Lines: []int{4, 5}, Needed: []entry{{Line: 5, Verdict: caughtByPanic}}}, []int{4, 5}, false},
	} {
		if got := caughtByAssertion(tc.rec, sites, 2, tc.lines); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

func TestInsertedCondsComparesConditionsAsAMultisetByText(t *testing.T) {
	r := removal{file: "f.go", cond: "a < 0", edit: editSite{was: 4, now: 4}}
	for name, tc := range map[string]struct {
		was, now string
		lines    []int
		ok       bool
	}{
		"inserted":                          {beBase, beHead, []int{5}, true},
		"nothing inserted":                  {beWrite, beWriteLess, nil, false},
		"the same twice":                    {beBaseInner, beBaseInner, nil, false},
		"spelled twice":                     {beBaseInner, beHeadTwice, []int{5, 8}, true}, // which copy is new cannot be told: both are inserted
		"base unparsable":                   {"package g\nfunc(", beHead, nil, false},
		"head unparsable":                   {beBase, "package g\nfunc(", nil, false},
		"guard not at its line in the base": {"package g\n\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\treturn 1\n\t}\n\treturn b\n}\n", beHead, nil, false},
	} {
		lines, ok := insertedConds(r, []byte(tc.was), []byte(tc.now))
		if ok != tc.ok || !slices.Equal(lines, tc.lines) {
			t.Errorf("%s: %v %v, want %v %v", name, lines, ok, tc.lines, tc.ok)
		}
	}
}

func TestKeptGuardHeldDropsWhatIsNotTheShapeAndRefusesWhatIsNotHeld(t *testing.T) {
	kept := removal{file: "f.go", fn: "T", cond: "hasTestMain(dir)", changed: true, edit: editSite{was: 4, kept: true}}
	work := beRepo(t, beTriBase, beTriHead)
	v := &verdictOf{root: work}
	_, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	if keptGuardHeld(v, base, false, kept) {
		t.Fatal("no sweep, yet held")
	}
	// Not a kept guard.
	if keptGuardHeld(v, base, false, removal{file: "f.go", fn: "T", cond: "hasTestMain(dir)", changed: true}) {
		t.Error("a removal that is not kept is dropped")
	}
	for name, r := range map[string]removal{
		"a function the head has not":  {file: "f.go", fn: "U", cond: "hasTestMain(dir)", changed: true, edit: editSite{was: 4, kept: true}},
		"a condition the head has not": {file: "f.go", fn: "T", cond: "zz", changed: true, edit: editSite{was: 4, kept: true}},
	} {
		// #119 flip (proof: a guard that is gone or never was cannot hand its
		// refusal to another: dropping it was the R1 hole): never dropped now.
		if keptGuardHeld(v, base, false, r) {
			t.Errorf("%s: dropped, but nothing proves the refusal answered", name)
		}
	}
	// A file the base cannot read is no judgement: refused.
	if keptGuardHeld(v, base, false, removal{file: "nope.go", fn: "T", cond: "hasTestMain(dir)", changed: true, edit: editSite{was: 4, kept: true}}) {
		t.Error("a file the base lacks, yet dropped")
	}
	// Nothing inserted into the kept guard: not the shape.
	w2 := beRepo(t, beWrite, beWriteLess)
	_, b2, err := hookBaseOf(w2, "")
	if err != nil {
		t.Fatal(err)
	}
	// #119 flip: nothing inserted is no proof either; refused.
	if keptGuardHeld(&verdictOf{root: w2}, b2, false, removal{file: "f.go", fn: "H", cond: "!ok", changed: true, edit: editSite{was: 4, kept: true}}) {
		t.Error("nothing inserted, yet dropped")
	}
	// A head that does not parse or is generated.
	for name, src := range map[string]string{"unparsable": "package g\n\nfunc T( {\n", "generated": "// Code generated by x. DO NOT EDIT.\n\n" + beTriHead} {
		w := beRepo(t, beTriBase, src)
		_, b, err := hookBaseOf(w, "")
		if err != nil {
			t.Fatal(err)
		}
		// #119 flip: generated or unreadable bytes prove nothing: refused.
		if keptGuardHeld(&verdictOf{root: w}, b, false, kept) {
			t.Errorf("%s: dropped", name)
		}
	}
	// A record the hook does not trust.
	for name, rec := range map[string]record{
		"newer":     {Version: recordVersion + 1, Lines: []int{5, 8, 11}},
		"suspected": {Version: recordVersion, Caught: []int{71}, Lines: []int{5, 8, 11}},
	} {
		rec.SHA256, rec.File, rec.At = contentKey([]byte(beTriHead)), "f.go", time.Now()
		if err := storeRecord(rec); err != nil {
			t.Fatal(err)
		}
		if keptGuardHeld(v, base, false, kept) {
			t.Errorf("%s: held", name)
		}
	}
}

func TestBodyEditHoldsOnlyWhatABuildAndASiteCanAnswer(t *testing.T) {
	// A head that falls through its guard: the guard is no site.
	fall := "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\treturn 2\n\t\t}\n\t\tb++\n\t}\n\treturn b\n}\n"
	excluded := "//go:build ignore\n\n" + beHead
	for name, tc := range map[string]struct {
		base, head string
		lines      []int
	}{
		"a guard that is no site": {beBase, fall, []int{5}},
		"a file the build leaves": {beBase, excluded, []int{6, 7}},
	} {
		work := beRepo(t, tc.base, tc.head)
		beSweep(t, tc.head, tc.lines)
		v := &verdictOf{root: work}
		_, base, err := hookBaseOf(work, "")
		if err != nil {
			t.Fatal(err)
		}
		now := 4
		if name == "a file the build leaves" {
			now = 6
		}
		if bodyEditCaught(v, base, false, removal{file: "f.go", fn: "F", cond: "a < 0", changed: true, edit: editSite{was: 4, now: now}}) {
			t.Errorf("%s: answered", name)
		}
		// The kept guard is no site by construction: only the build matters.
		if name == "a file the build leaves" && keptGuardHeld(v, base, false, removal{file: "f.go", fn: "F", cond: "a < 0", changed: true, edit: editSite{was: 4, kept: true}}) {
			t.Errorf("%s: kept guard held", name)
		}
	}
	// The kept guard is judged on the working tree too.
	work := beRepo(t, beTriBase, beTriBase+"\n// c\n")
	if err := os.WriteFile(filepath.Join(work, "f.go"), []byte(beTriHead), 0o644); err != nil {
		t.Fatal(err)
	}
	_, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	kept := removal{file: "f.go", fn: "T", cond: "hasTestMain(dir)", changed: true, edit: editSite{was: 4, kept: true}}
	if keptGuardHeld(&verdictOf{root: work}, base, true, kept) {
		t.Error("no sweep, yet held")
	}
	beSweep(t, beTriHead, []int{5, 8, 11})
	// #119 flip (R3): a sweep that holds the inserted conditions by assertion does
	// not hand the refusal of a guard that merely stayed to another guard: refused.
	if keptGuardHeld(&verdictOf{root: work}, base, true, kept) {
		t.Error("the sweep of the working tree answers a kept guard")
	}
}

func TestBodyEditHelpersAnswerWhatTheyCannotParseOrFind(t *testing.T) {
	bad := []byte("package g\n\nfunc F( {\n")
	if got := keptLine("f.go", bad, "F", "a < 0"); got != 0 {
		t.Errorf("keptLine of an unparsable file = %d", got)
	}
	if _, _, ok := innerIfs("f.go", bad, 4, "a < 0"); ok {
		t.Error("innerIfs of an unparsable file found a guard")
	}
	if _, _, ok := innerIfs("f.go", []byte(beHead), 9, "a < 0"); ok {
		t.Error("innerIfs found a guard on a line that has none")
	}
	if caughtByAssertion(record{Version: recordVersion, Guards: 1}, []guard{{line: 4}}, 1, []int{9}) {
		t.Error("a line that is no site was held")
	}
	// A record of bytes that do not parse, beside a head on disk that does.
	work := beRepo(t, beBase, beHead)
	rec := record{Version: recordVersion, File: "f.go", SHA256: contentKey(bad), At: time.Now(), Guards: 1}
	if err := storeRecord(rec); err != nil {
		t.Fatal(err)
	}
	if heldByAssertion(&verdictOf{root: work}, "f.go", bad, []int{4}) {
		t.Error("bytes that do not parse were held")
	}
	// An edit the walk did not mark as changed is not answered, whatever the sweep says.
	beSweep(t, beHead, []int{4, 5})
	_, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	if bodyEditCaught(&verdictOf{root: work}, base, false, removal{file: "f.go", fn: "F", cond: "a < 0", edit: editSite{was: 4, now: 4}}) {
		t.Error("an unchanged removal was answered")
	}
}

// seamErr runs a body with one seam replaced and restores it after.
func beRead(t *testing.T, failRef string, failHead bool) {
	t.Helper()
	old := editRead
	t.Cleanup(func() { editRead = old })
	editRead = func(s source, file string) ([]byte, error) {
		b, err := s.read(file)
		if err != nil {
			return b, err
		}
		if (failHead && s.ref != failRef) || (!failHead && s.ref == failRef) {
			return b, errors.New("forced read error")
		}
		return b, nil
	}
}

func TestAnUnreadSourceOfABodyEditIsRefused(t *testing.T) {
	work := beRepo(t, beBase, beHead)
	beSweep(t, beHead, []int{4, 5})
	v := &verdictOf{root: work}
	_, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	r := removal{file: "f.go", fn: "F", cond: "a < 0", changed: true, edit: editSite{was: 4, now: 4}}
	if !bodyEditCaught(v, base, false, r) {
		t.Fatal("the control is refused")
	}
	for name, failHead := range map[string]bool{"the base": false, "the head": true} {
		beRead(t, base, failHead)
		if bodyEditCaught(v, base, false, r) {
			t.Errorf("%s unread, yet answered", name)
		}
	}
}

func TestAnUnreadSourceOfAKeptGuardIsRefused(t *testing.T) {
	// A source that cannot be read judges nothing: the removal stays refused.
	work := beRepo(t, beTriBase, beTriHead)
	v := &verdictOf{root: work}
	_, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	kept := removal{file: "f.go", fn: "T", cond: "hasTestMain(dir)", changed: true, edit: editSite{was: 4, kept: true}}
	if keptGuardHeld(v, base, false, kept) {
		t.Fatal("the control is held without a sweep")
	}
	// Swept, the kept guard is held: unread, it is no longer.
	beSweep(t, beTriHead, []int{4, 5, 8, 11})
	// #119 flip (R3): held by assertion is no longer an answer for a kept guard.
	if keptGuardHeld(v, base, false, kept) {
		t.Fatal("a swept kept guard is dropped")
	}
	for name, failHead := range map[string]bool{"the base": false, "the head": true} {
		beRead(t, base, failHead)
		if keptGuardHeld(v, base, false, kept) {
			t.Errorf("%s unread, yet dropped", name)
		}
	}
}

// A kept guard that is gone from the head is judged by the sweep of the edited
// line: keptGuardHeld answers at once, with the one parse of the head that looks
// for the guard, and does not walk the base and the head again for inserted conditions.
func TestAKeptGuardGoneFromTheHeadTakesTheFastPath(t *testing.T) {
	work := beRepo(t, beTriBase, beTriHead)
	v := &verdictOf{root: work}
	_, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	old := parseSource
	t.Cleanup(func() { parseSource = old })
	parses := 0
	parseSource = func(fset *token.FileSet, name string, src any, mode parser.Mode) (*ast.File, error) {
		parses++
		return old(fset, name, src, mode)
	}
	gone := removal{file: "f.go", fn: "T", cond: "noSuchCondition(dir)", changed: true, edit: editSite{was: 4, kept: true}}
	// #119 flip (R1): a guard gone from the head answers nothing; it is refused
	// without reading anything.
	if keptGuardHeld(v, base, false, gone) {
		t.Fatal("a kept guard gone from the head is dropped")
	}
	if parses != 0 {
		t.Errorf("the refusal parsed %d times, want 0", parses)
	}
	here := removal{file: "f.go", fn: "T", cond: "hasTestMain(dir)", changed: true, edit: editSite{was: 4, kept: true}}
	if keptGuardHeld(v, base, false, here) {
		t.Error("a guard still in the head is dropped")
	}
}

func TestAParseErrorOfTheGuardSourcesIsNoGuard(t *testing.T) {
	old := parseSource
	t.Cleanup(func() { parseSource = old })
	parseSource = func(fset *token.FileSet, name string, src any, mode parser.Mode) (*ast.File, error) {
		f, _ := old(fset, name, src, mode)
		return f, errors.New("forced parse error")
	}
	if got := keptLine("f.go", []byte(beTriHead), "T", "hasTestMain(dir)"); got != 0 {
		t.Errorf("keptLine on a parse error = %d", got)
	}
	if _, _, ok := innerIfs("f.go", []byte(beHead), 4, "a < 0"); ok {
		t.Error("innerIfs found a guard on a parse error")
	}
}

func TestAnErrorReadingTheSitesRefusesTheBodyEdit(t *testing.T) {
	work := beRepo(t, beBase, beHead)
	beSweep(t, beHead, []int{4, 5})
	v := &verdictOf{root: work}
	if !heldByAssertion(v, "f.go", []byte(beHead), []int{4, 5}) {
		t.Fatal("the control is not held")
	}
	oldS, oldP := guardsInSitesOf, guardsInOf
	t.Cleanup(func() { guardsInSitesOf, guardsInOf = oldS, oldP })
	guardsInSitesOf = func(dir, name string, src []byte, boundary, all bool) ([]guard, error) {
		g, _ := oldS(dir, name, src, boundary, all)
		return g, errors.New("forced")
	}
	if heldByAssertion(v, "f.go", []byte(beHead), []int{4, 5}) {
		t.Error("sites unread, yet held")
	}
	guardsInSitesOf = oldS
	guardsInOf = func(dir, name string, src []byte, boundary bool) ([]guard, error) {
		g, _ := oldP(dir, name, src, boundary)
		return g, errors.New("forced")
	}
	if heldByAssertion(v, "f.go", []byte(beHead), []int{4, 5}) {
		t.Error("the plain walk unread, yet held")
	}
}
