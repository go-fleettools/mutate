package main

import (
	"path"
	"path/filepath"
	"strings"
	"testing"
)

// dvSweep files every refusal of src as a sweep that gave verdict v to the lines in
// lines (all of them when lines is nil, and the others caught).
func dvSweep(t *testing.T, work, file, src string, v verdict, lines ...int) {
	t.Helper()
	fns, err := funcsOf(".", path.Base(file), []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var rs []result
	for _, fn := range fns {
		for _, r := range fn.refs {
			got := v
			if len(lines) > 0 {
				got = caught
				for _, l := range lines {
					if l == r.line {
						got = v
					}
				}
			}
			rs = append(rs, result{guard: guard{file: path.Base(file), line: r.line, cond: r.cond}, verdict: got})
		}
	}
	if len(rs) == 0 {
		t.Fatalf("no refusal in %s", file)
	}
	if err := noteBranch(filepath.Join(work, filepath.FromSlash(file)), []byte(src), rs); err != nil {
		t.Fatal(err)
	}
}

var (
	dvA = ciBody(`return errors.New("nil")`)
	// Another condition AND another body: nothing the head gained answers dvA's guard
	// but the verdict of its sweep.
	dvB = ciOne("if with != nil && *with < 0 {\n\t\treturn none\n\t}")
	// Two copies of one refusal, told apart by their lines only.
	dvTwin = "package g\n\nimport \"errors\"\n\nfunc One(with *int) error {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n"
)

// The draft a sweep found caught, rewritten before the push: no refusal is removed.
func TestTwoCaughtDraftFormsOfAGuardTheHeadReplacesRemoveNothing(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", dvA)
	dvSweep(t, work, "n.go", dvA, caught)
	ciCommit(t, work, "n.go", dvB)
	dvSweep(t, work, "n.go", dvB, caught)
	ciClean(t, "n.go", dvB)
	ciWant(t, judged(t, work))
	if code, _, why := hookOn(t, work, "gitpush"); code != 0 || strings.Contains(why, "refusal removed") {
		t.Errorf("the hook refuses (exit %d):\n%s", code, why)
	}
}

// The hole: a survivor added, then deleted, then the head swept afterwards.
func TestADraftSurvivorTheHeadReplacesIsStillRemoved(t *testing.T) {
	for name, v := range map[string]verdict{"a survivor": survived, "a hang": hung, "no verdict": ""} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", dvA)
			dvSweep(t, work, "n.go", dvA, v)
			ciCommit(t, work, "n.go", dvB)
			dvSweep(t, work, "n.go", dvB, caught)
			ciClean(t, "n.go", dvB)
			ciWant(t, judged(t, work), "n.go:One  if with == nil")
		})
	}
}

// mutate#89 splitTrailer: a draft guard that only an amended, never pushed commit held,
// swept SURVIVED, then deleted; the head's function is otherwise swept and caught.
func TestAnAmendedAwayDraftSurvivorDeletedIsStillRemoved(t *testing.T) {
	const (
		kept  = "\tif with != nil && *with < 0 {\n\t\treturn none\n\t}\n"
		draft = "\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n"
	)
	fn := func(body string) string {
		return "package g\n\nimport \"errors\"\n\nvar none error\n\nfunc One(with *int) error {\n" + body + "\t_ = errors.New\n\treturn nil\n}\n"
	}
	work := ciRepo(t)
	ciCommit(t, work, "n.go", fn(kept+draft))
	dvSweep(t, work, "n.go", fn(kept+draft), survived, 11)
	gitIn(t, work, "reset", "-q", "--hard", "HEAD~1")
	ciCommit(t, work, "n.go", fn(kept))
	dvSweep(t, work, "n.go", fn(kept), caught)
	ciClean(t, "n.go", fn(kept))
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// A caught verdict is a verdict of THOSE bytes: the tree that held the draft differs.
func TestACaughtVerdictOfOtherBytesJudgesNothing(t *testing.T) {
	work := ciRepo(t)
	dvSweep(t, work, "n.go", dvA, caught)
	ciCommit(t, work, "n.go", dvA+"// edited after the sweep\n")
	ciCommit(t, work, "n.go", dvB)
	dvSweep(t, work, "n.go", dvB, caught)
	ciClean(t, "n.go", dvB)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// A head whose guards are not all swept does not replace the draft.
func TestAHeadNoSweepHoldsDoesNotReplaceACaughtDraft(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", dvA)
	dvSweep(t, work, "n.go", dvA, caught)
	ciCommit(t, work, "n.go", dvB)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// A head that no longer has the function replaces nothing.
func TestAHeadWithoutTheFunctionDoesNotReplaceACaughtDraft(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", dvA)
	dvSweep(t, work, "n.go", dvA, caught)
	ciCommit(t, work, "n.go", ciNone)
	ciClean(t, "n.go", ciNone)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// Two identical drafts: a caught verdict of one copy does not excuse a survivor of the other.
func TestOneCaughtCopyDoesNotExcuseASurvivingTwin(t *testing.T) {
	for name, lines := range map[string][]int{"the first survives": {6}, "the second survives": {9}} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", dvTwin)
			dvSweep(t, work, "n.go", dvTwin, survived, lines...)
			ciCommit(t, work, "n.go", dvB)
			dvSweep(t, work, "n.go", dvB, caught)
			ciClean(t, "n.go", dvB)
			if got := removedOf(judged(t, work)); len(got) == 0 {
				t.Fatal("a surviving twin was excused by its caught copy")
			}
		})
	}
	t.Run("both caught", func(t *testing.T) {
		work := ciRepo(t)
		ciCommit(t, work, "n.go", dvTwin)
		dvSweep(t, work, "n.go", dvTwin, caught)
		ciCommit(t, work, "n.go", dvB)
		dvSweep(t, work, "n.go", dvB, caught)
		ciClean(t, "n.go", dvB)
		ciWant(t, judged(t, work))
	})
}

// A later sweep of the same bytes that found the copy surviving overrules an earlier caught one.
func TestALaterSurvivorOverrulesAnEarlierCaughtVerdict(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", dvA)
	dvSweep(t, work, "n.go", dvA, caught)
	dvSweep(t, work, "n.go", dvA, survived)
	ciCommit(t, work, "n.go", dvB)
	dvSweep(t, work, "n.go", dvB, caught)
	ciClean(t, "n.go", dvB)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// A guard of the base is published: caught verdicts never excuse its removal.
func TestAPublishedGuardRemovedIsRefusedWhateverTheVerdicts(t *testing.T) {
	work := removalRepo(t, map[string]string{"o.go": ciBaseDraft}, map[string]string{"h.go": "package g\n"})
	dvSweep(t, work, "o.go", ciBaseDraft, caught)
	ciCommit(t, work, "o.go", ciBase)
	ciClean(t, "o.go", ciBase)
	if got := removedOf(judged(t, work)); len(got) == 0 {
		t.Fatal("a published guard was removed without a word")
	}
	if _, _, why := hookOn(t, work, "gitpush"); !strings.Contains(why, "refusal removed") {
		t.Errorf("the hook says:\n%s", why)
	}
}

func TestSourceSumIgnoresWhiteSpaceAndCountsComments(t *testing.T) {
	const src = "package g\n\nfunc F() int {\n\treturn 1 // one\n}\n"
	sum := sourceSum("f.go", []byte(src))
	if sum == "" {
		t.Fatal("no sum")
	}
	for name, other := range map[string]string{
		"reindented": "package g\nfunc F() int {\nreturn 1 // one\n}",
		"spaced":     "package  g\n\n\nfunc F()  int  {\n\t\treturn   1 // one\n}\n",
	} {
		if got := sourceSum("f.go", []byte(other)); got != sum {
			t.Errorf("%s: the sum moved", name)
		}
	}
	for name, other := range map[string]string{
		"comment":  "package g\n\nfunc F() int {\n\treturn 1 // uno\n}\n",
		"no comm.": "package g\n\nfunc F() int {\n\treturn 1\n}\n",
		"value":    "package g\n\nfunc F() int {\n\treturn 2 // one\n}\n",
		"ident":    "package g\n\nfunc G() int {\n\treturn 1 // one\n}\n",
	} {
		if got := sourceSum("f.go", []byte(other)); got == sum {
			t.Errorf("%s: the sum did not move", name)
		}
	}
	if sourceSum("f.go", []byte("package g\n\nvar s = \"open\n")) != "" {
		t.Error("a file that does not scan has a sum")
	}
}

func TestDraftJudgedReadsTheLastVerdictOfEachCopy(t *testing.T) {
	e := func(v string, line int, sum string) ledgerEntry {
		return ledgerEntry{File: "n.go", Cond: "c", Body: "b", Verdict: v, Line: line, Sum: sum}
	}
	cc, ss := string(caught), string(survived)
	for name, tc := range map[string]struct {
		l    ledger
		sum  string
		want bool
	}{
		"empty":                {ledger{}, "s", false},
		"caught":               {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 3, "s")}}}, "s", true},
		"no sum":               {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 3, "")}}}, "", false},
		"other sum":            {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 3, "t")}}}, "s", false},
		"unjudged":             {ledger{Branches: map[string][]ledgerEntry{"x": {e("", 3, "s")}}}, "s", false},
		"survived":             {ledger{Branches: map[string][]ledgerEntry{"x": {e(ss, 3, "s")}}}, "s", false},
		"survived then caught": {ledger{Branches: map[string][]ledgerEntry{"x": {e(ss, 3, "s"), e(cc, 3, "s")}}}, "s", true},
		"caught then survived": {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 3, "s"), e(ss, 3, "s")}}}, "s", false},
		"twin survived":        {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 3, "s"), e(ss, 5, "s")}}}, "s", false},
		"two branches differ":  {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 3, "s")}, "y": {e(ss, 3, "s")}}}, "s", false},
		"two branches caught":  {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 3, "s")}, "y": {e(cc, 3, "s")}}}, "s", true},
	} {
		if got := draftsCaught(tc.l)[draftKey{"n.go", "c", "b", tc.sum}]; got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	if draftsCaught(ledger{Branches: map[string][]ledgerEntry{"x": {{File: "m.go", Cond: "c", Body: "b", Verdict: "caught", Line: 1, Sum: "s"}}}})[draftKey{"n.go", "c", "b", "s"}] {
		t.Error("a verdict of another file judged")
	}
}
