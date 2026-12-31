package main

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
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

// A constraint that does not parse is left out of the list, never held as a nil
// expression. It stands before the tests that read such a file, so that a list
// holding one fails an assertion and does not only panic further on.
func TestBuiltOnAConstraintThatDoesNotParseIsNotListed(t *testing.T) {
	exprs, read := constraintsOf([]byte("//go:build &&\n//go:build linux\n\npackage g\n"))
	if read || len(exprs) != 1 {
		t.Fatalf("read = %v, %d constraints, want unread and the one that parses", read, len(exprs))
	}
	for i, x := range exprs {
		if x == nil {
			t.Errorf("constraint %d is nil", i)
		}
	}
}

// Three unswept versions are all named, a fourth is counted. It stands before the tests
// that name fewer, which would only panic.
func TestADraftRefusalNamesThreeUnsweptVersions(t *testing.T) {
	if got := someOf([]string{"a", "b", "c"}); got != "a, b, c" {
		t.Errorf("three: %q", got)
	}
	if got := someOf([]string{"a", "b", "c", "d"}); got != "a, b, c and 1 more" {
		t.Errorf("four: %q", got)
	}
}

// A replacement of a draft guard is plainly caught whatever survived in another
// function of its file: only its own line spoils it.
func TestADraftReplacementIsSpoiledBySurvivorsOfItsOwnLineOnly(t *testing.T) {
	file := func(one string) string {
		return "package g\n\nimport \"errors\"\n\nfunc One(with *int) error {\n\t" + one +
			"\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n\nfunc Two(n int) error {\n\tif n < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n\treturn nil\n}\n"
	}
	draft, head := file("if with == nil {"), file("if with == nil || *with < 0 {")
	for name, tc := range map[string]struct {
		line    int // of the head's survivor
		excused bool
	}{
		"nothing survived":                 {999, true},
		"a survivor in the other function": {13, true},
		"a survivor of the replacement":    {6, false},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", draft)
			dvSweep(t, work, "n.go", draft, caught)
			ciCommit(t, work, "n.go", head)
			dvSweep(t, work, "n.go", head, survived, tc.line)
			rec := record{SHA256: contentKey([]byte(head)), File: "n.go", Guards: 2, At: time.Now()}
			if tc.line != 999 {
				rec.Needed = []entry{{Line: tc.line, Verdict: survived}}
			}
			if err := storeRecord(rec); err != nil {
				t.Fatal(err)
			}
			if got := removedOf(judged(t, work)); (len(got) == 0) != tc.excused {
				t.Errorf("removed %q, excused want %v", got, tc.excused)
			}
		})
	}
}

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

// A draft function an earlier commit of the push renamed, or whose file it moved, is
// judged as one that kept its name: its guard replaced is no removal, its guard dropped
// is one. The head is read under the function's first name, and never under a name it
// took from another one, whose guards replace nothing here.
func TestADraftGuardOfARenamedFunctionIsReplacedAsAnyOther(t *testing.T) {
	const (
		isNil = "if with == nil {\n\t\treturn errors.New(\"nil\")\n\t}"
		isNeg = "if with != nil && *with < 0 {\n\t\treturn errors.New(\"neg\")\n\t}"
		isBig = "if with != nil && *with > 9 {\n\t\treturn errors.New(\"big\")\n\t}"
		none  = "_ = errors.New"
	)
	src := func(namesAndBodies ...string) string {
		s := "package g\n\nimport \"errors\"\n"
		for i := 0; i < len(namesAndBodies); i += 2 {
			s += "\nfunc " + namesAndBodies[i] + "(with *int) error {\n\t" + namesAndBodies[i+1] + "\n\treturn nil\n}\n"
		}
		return s
	}
	type commit struct{ file, src string }
	for name, tc := range map[string]struct {
		commits []commit
		said    string // "" for an excused removal
	}{
		"renamed, then replaced":    {[]commit{{"n.go", src("One", isNil)}, {"n.go", src("Two", isNil)}, {"n.go", src("Two", isNeg)}}, ""},
		"renamed, then dropped":     {[]commit{{"n.go", src("One", isNil)}, {"n.go", src("Two", isNil)}, {"n.go", src("Two", none)}}, "n.go:One"},
		"file moved, then replaced": {[]commit{{"n.go", src("One", isNil)}, {"m.go", src("One", isNil)}, {"m.go", src("One", isNeg)}}, ""},
		"file moved, then dropped":  {[]commit{{"n.go", src("One", isNil)}, {"m.go", src("One", isNil)}, {"m.go", src("One", none)}}, "n.go:One"},
		"under a name another left": {[]commit{
			{"n.go", src("One", isNil+"\n\t"+isBig, "Two", isNeg)},
			{"n.go", src("One", isNil+"\n\t"+isBig, "Three", isNeg)},
			{"n.go", src("Two", isNil+"\n\t"+isBig, "Three", isNeg)},
			{"n.go", src("Two", isBig, "Three", isNeg)},
		}, "n.go:One"},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			for i, c := range tc.commits {
				if i > 0 && c.file != tc.commits[i-1].file {
					gitIn(t, work, "rm", "-q", tc.commits[i-1].file)
				}
				ciCommit(t, work, c.file, c.src)
				if strings.Contains(c.src, "\tif ") {
					dvSweep(t, work, c.file, c.src, caught)
					ciClean(t, c.file, c.src)
				}
			}
			got := removedOf(judged(t, work))
			if tc.said == "" {
				if len(got) != 0 {
					t.Errorf("removed %q, want none", got)
				}
				return
			}
			lost := func(s string) bool { return strings.HasPrefix(s, tc.said+"  if with == nil") }
			if !slices.ContainsFunc(got, lost) {
				t.Errorf("removed %q, want the one of %s among them", got, tc.said)
			}
		})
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

// A caught replacement is not enough: EVERY guard of the head's function must be
// held by a sweep, its neighbours included.
func TestACaughtDraftReplacementBesideAnUnheldGuardDoesNotExcuse(t *testing.T) {
	head := ciOne("if with != nil && *with < 0 {\n\t\treturn none\n\t}\n\tif with != nil && *with > 9 {\n\t\treturn none\n\t}")
	const neighbour = 11
	for name, tc := range map[string]struct {
		needed []entry
		want   []string
	}{
		"both held":              {nil, nil},
		"the neighbour survived": {[]entry{{Line: neighbour, Verdict: survived}}, []string{"n.go:One  if with == nil"}},
		"the neighbour hung":     {[]entry{{Line: neighbour, Verdict: hung}}, []string{"n.go:One  if with == nil"}},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", dvA)
			dvSweep(t, work, "n.go", dvA, caught)
			ciCommit(t, work, "n.go", head)
			dvSweep(t, work, "n.go", head, caught)
			if err := storeRecord(record{SHA256: contentKey([]byte(head)), File: "n.go", Guards: 2, At: time.Now(), Needed: tc.needed}); err != nil {
				t.Fatal(err)
			}
			ciWant(t, judged(t, work), tc.want...)
		})
	}
}

// A function the head keeps, now without any guard, replaces nothing.
func TestAFunctionLeftWithoutGuardsDoesNotReplaceACaughtDraft(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", dvA)
	dvSweep(t, work, "n.go", dvA, caught)
	ciCommit(t, work, "n.go", ciNone)
	ciClean(t, "n.go", ciNone)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// A draft guard that goes with its whole function is judged by its sweep alone:
// caught is not a removal, anything else is.
func TestADraftGuardDeletedWithItsFunctionIsJudgedByItsSweep(t *testing.T) {
	const bare = "package g\n"
	heads := map[string]map[string]string{
		"the function deleted":   {"n.go": bare},
		"the function renamed":   {"n.go": "package g\n\nfunc Two() error { return nil }\n"},
		"the file deleted":       {"n.go": "", "o.go": bare},
		"the file unparsable":    {"n.go": "package g\n\nfunc {\n"},
		"a method of that name":  {"n.go": "package g\n\ntype T struct{}\n\nfunc (T) One() {}\n"},
		"the function left bare": {"n.go": ciNone},
	}
	removed := []string{"n.go:One  if with == nil"}
	// A function renamed, or a method of its name, may be the function: not gone.
	gone := map[string]bool{"the function deleted": true, "the file deleted": true}
	for name, files := range heads {
		for sweep, v := range map[string]verdict{"caught": caught, "survived": survived, "hung": hung, "no verdict": ""} {
			t.Run(name+", "+sweep, func(t *testing.T) {
				work := ciRepo(t)
				ciCommit(t, work, "n.go", dvA)
				dvSweep(t, work, "n.go", dvA, v)
				for file, src := range files {
					if src == "" {
						gitIn(t, work, "rm", "-q", file)
						gitIn(t, work, "commit", "-q", "-m", "drop")
						continue
					}
					ciCommit(t, work, file, src)
				}
				var want []string
				if v != caught || !gone[name] {
					want = removed
				}
				ciWant(t, judged(t, work), want...)
			})
		}
	}
}

// A function is gone when the head has it under none of its names, and a file
// that cannot be read is not an absence.
func TestHeadGoneAsksEveryNameAndFailsClosed(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", dvA)
	if err := os.Mkdir(filepath.Join(work, "d.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	moved := [][2]string{{"n.go\x00One", "n.go\x00Was"}}
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	rev := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	for _, c := range []struct {
		name, ref, fn string
		moves         [][2]string
		want          bool
	}{
		{"kept", "", "n.go\x00One", nil, false},
		{"kept under a later name", "", "n.go\x00Was", moved, false},
		{"under no name", "HEAD", "n.go\x00Was", nil, true},
		{"no such file", "HEAD", "zz.go\x00Zed", nil, true},
		{"no such file, its name still used", "HEAD", "zz.go\x00One", nil, false},
		{"an unreadable file", "", "d.go\x00One", nil, false},
		{"the package level of a file", "HEAD", "n.go\x00" + packageLevel, nil, false},
		{"the package level of no file", "", "zz.go\x00" + packageLevel, nil, true},
	} {
		h := newHeadRead(c.ref, base)
		for range 2 {
			got, why := (&trees{root: work}).headGone(h, rev, c.moves, c.fn)
			if got != c.want {
				t.Errorf("%s: gone = %v, want %v", c.name, got, c.want)
			}
			// A function still in place is nowhere else to be looked for.
			if strings.HasPrefix(c.name, "kept") && why != "" {
				t.Errorf("%s: why = %q, want none", c.name, why)
			}
		}
	}
}

// The head goes back to the first shape of a guard after a draft with the same
// condition and another returned value: that draft is judged by its sweep.
func TestAnOtherShapeOfADraftGuardDroppedForTheFirstOneIsJudgedByItsSweep(t *testing.T) {
	other := ciBody(`return fmt.Errorf("with: %w", errors.New("nil"))`)
	for headName, head := range map[string]string{"the same bytes": dvA, "other bytes": dvA + "// rewritten\n"} {
		for name, v := range map[string]verdict{"caught": caught, "survived": survived} {
			t.Run(headName+"/"+name, func(t *testing.T) {
				work := ciRepo(t)
				ciCommit(t, work, "n.go", dvA)
				dvSweep(t, work, "n.go", dvA, caught)
				ciCommit(t, work, "n.go", other)
				dvSweep(t, work, "n.go", other, v)
				ciCommit(t, work, "n.go", head)
				dvSweep(t, work, "n.go", head, caught)
				ciClean(t, "n.go", head)
				got := removedOf(judged(t, work))
				code, _, why := hookOn(t, work, "gitpush")
				if v == caught {
					if len(got) != 0 || code != 0 || strings.Contains(why, "refusal removed") {
						t.Errorf("removed %q, hook exit %d:\n%s", got, code, why)
					}
					return
				}
				if len(got) == 0 || !strings.Contains(why, "refusal removed") {
					t.Errorf("removed %q, hook exit %d:\n%s", got, code, why)
				}
			})
		}
	}
}

// A draft guard deleted with nothing in its place, from a function the head keeps,
// is removed whatever its sweep said: a guard that stood beside it replaces nothing.
// The same guard deleted with its whole function is not, once caught.
func TestADraftGuardDeletedWithoutAReplacementIsRefused(t *testing.T) {
	const (
		kept  = "\tif with != nil && *with < 0 {\n\t\treturn none\n\t}\n"
		draft = "\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n"
		gone  = "n.go:One  if with == nil"
	)
	fn := func(body string) string {
		return "package g\n\nimport \"errors\"\n\nvar none error\n\nfunc One(with *int) error {\n" + body + "\t_ = errors.New\n\treturn nil\n}\n"
	}
	for name, drafts := range map[string][]string{
		"beside a kept guard":                        {fn(kept + draft)},
		"beside a guard added after the draft":       {fn(draft), fn(kept + draft)},
		"beside a guard added after, then left last": {fn(draft), fn(draft + kept), fn(kept + draft)},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			for _, src := range drafts {
				ciCommit(t, work, "n.go", src)
				dvSweep(t, work, "n.go", src, caught)
			}
			ciCommit(t, work, "n.go", fn(kept))
			dvSweep(t, work, "n.go", fn(kept), caught)
			ciClean(t, "n.go", fn(kept))
			ciWant(t, judged(t, work), gone+"  (its sweep does not excuse it: "+noNewGuard+")")
			if _, _, why := hookOn(t, work, "gitpush"); !strings.Contains(why, "refusal removed") {
				t.Errorf("the hook does not refuse:\n%s", why)
			}
		})
	}
	t.Run("with its function", func(t *testing.T) {
		work := ciRepo(t)
		ciCommit(t, work, "n.go", fn(kept+draft))
		dvSweep(t, work, "n.go", fn(kept+draft), caught)
		ciCommit(t, work, "n.go", "package g\n")
		ciWant(t, judged(t, work))
	})
}

// A push judged with the work tree asks the work tree, not HEAD, whether the
// function of a draft guard is gone.
func TestAFunctionDeletedInTheWorkTreeOnlyIsGone(t *testing.T) {
	for name, v := range map[string]verdict{"caught": caught, "survived": survived} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", dvA)
			dvSweep(t, work, "n.go", dvA, v)
			if err := os.WriteFile(filepath.Join(work, "n.go"), []byte("package g\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := judgeRemovals(work, "")
			if err != nil {
				t.Fatal(err)
			}
			if removed := removedOf(got); (len(removed) == 0) != (v == caught) {
				t.Errorf("removed %q", removed)
			}
		})
	}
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

// dvAsk files a partial sweep: only the guards on the lines of asked, in that order,
// each with its verdict.
func dvAsk(t *testing.T, work, src string, asked ...result) {
	t.Helper()
	fns, err := funcsOf(".", "n.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var rs []result
	for _, a := range asked {
		n := len(rs)
		for _, fn := range fns {
			for _, r := range fn.refs {
				if r.line == a.line && len(rs) == n {
					rs = append(rs, result{guard: guard{file: "n.go", line: r.line, cond: r.cond}, verdict: a.verdict})
				}
			}
		}
		if len(rs) == n {
			t.Fatalf("no refusal on line %d", a.line)
		}
	}
	if err := noteBranch(filepath.Join(work, "n.go"), []byte(src), rs); err != nil {
		t.Fatal(err)
	}
}

func dvAt(line int, v verdict) result { return result{guard: guard{line: line}, verdict: v} }

// dvReplaced commits draft, files the sweeps, then commits a head that replaces every
// draft guard and is swept caught, and returns what the gate calls removed.
func dvReplaced(t *testing.T, draft, head string, sweeps func(work string)) []string {
	t.Helper()
	work := ciRepo(t)
	ciCommit(t, work, "n.go", draft)
	sweeps(work)
	ciCommit(t, work, "n.go", head)
	dvSweep(t, work, "n.go", head, caught)
	ciClean(t, "n.go", head)
	return removedOf(judged(t, work))
}

// Every copy a tree holds needs its own caught verdict: one never asked about is
// removed, whatever was found of another copy of the same text.
func TestAnUnaskedTwinDoesNotShareItsSiblingsCaughtVerdict(t *testing.T) {
	const gone = "n.go:One  if with == nil"
	const unswept = "  (its sweep does not excuse it: a sweep is missing or does not plainly catch it as committed in "
	const guardText = "\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n"
	const edited = "\tif with != nil && *with < 0 {\n\t\treturn none\n\t}\n"
	// The same text in two functions of one file.
	twoFns := "package g\n\nimport \"errors\"\n\nfunc One(with *int) error {\n" + guardText + "\treturn nil\n}\n\nfunc Two(with *int) error {\n" + guardText + "\treturn nil\n}\n"
	twoHeads := "package g\n\nimport \"errors\"\n\nvar none error\n\nvar _ = errors.New\n\nfunc One(with *int) error {\n" + edited + "\treturn nil\n}\n\nfunc Two(with *int) error {\n" + edited + "\treturn nil\n}\n"
	// Two copies on one line.
	oneLine := "package g\n\nimport \"errors\"\n\nfunc One(with *int) error {\n\tif with == nil { return errors.New(\"nil\") }; if with == nil { return errors.New(\"nil\") }\n\treturn nil\n}\n"

	for name, tc := range map[string]struct {
		draft, head string
		asked       []result
		want        []string
	}{
		// The report names a function's lost text once, however many copies went, and
		// tells a guard no sweep was asked about from one a sweep did not catch.
		"only the first twin asked":    {dvTwin, dvB, []result{dvAt(6, caught)}, []string{gone + unswept}},
		"only the second twin asked":   {dvTwin, dvB, []result{dvAt(9, caught)}, []string{gone + unswept}},
		"the other function not asked": {twoFns, twoHeads, []result{dvAt(6, caught)}, []string{"n.go:Two  if with == nil" + huNotJudged}},
		"each function asked":          {twoFns, twoHeads, []result{dvAt(6, caught), dvAt(13, caught)}, nil},
		"one line, a survivor before a caught": {oneLine, dvB,
			[]result{dvAt(6, survived), dvAt(6, caught)}, []string{gone + huNotCaught}},
	} {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, line := range dvReplaced(t, tc.draft, tc.head, func(work string) { dvAsk(t, work, tc.draft, tc.asked...) }) {
				// The commit's name changes from run to run.
				lost, _, found := strings.Cut(line, unswept)
				if found {
					lost += unswept
				}
				got = append(got, lost)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("removed %q, want %q", got, tc.want)
			}
		})
	}
}

// What the last sweep said holds, also when it repeats what an earlier one said.
func TestALaterSurvivorIsNotDroppedAsARepeat(t *testing.T) {
	got := dvReplaced(t, dvA, dvB, func(work string) {
		for _, v := range []verdict{survived, caught, survived} {
			dvSweep(t, work, "n.go", dvA, v)
		}
	})
	if want := []string{"n.go:One  if with == nil" + huNotCaught}; !slices.Equal(got, want) {
		t.Errorf("removed %q, want %q", got, want)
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
	e := func(v string, nth int, sum string) ledgerEntry {
		return ledgerEntry{File: "n.go", Fn: "F", Cond: "c", Body: "b", Verdict: v, Line: 3, Sum: sum, Nth: nth}
	}
	cc, ss := string(caught), string(survived)
	for name, tc := range map[string]struct {
		l    ledger
		sum  string
		want bool
	}{
		"empty":                {ledger{}, "s", false},
		"caught":               {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 1, "s")}}}, "s", true},
		"no sum":               {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 1, "")}}}, "", false},
		"no position":          {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 0, "s")}}}, "s", false},
		"other sum":            {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 1, "t")}}}, "s", false},
		"unjudged":             {ledger{Branches: map[string][]ledgerEntry{"x": {e("", 1, "s")}}}, "s", false},
		"survived":             {ledger{Branches: map[string][]ledgerEntry{"x": {e(ss, 1, "s")}}}, "s", false},
		"survived then caught": {ledger{Branches: map[string][]ledgerEntry{"x": {e(ss, 1, "s"), e(cc, 1, "s")}}}, "s", true},
		"caught then survived": {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 1, "s"), e(ss, 1, "s")}}}, "s", false},
		"only the twin caught": {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 2, "s")}}}, "s", false},
		"two branches differ":  {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 1, "s")}, "y": {e(ss, 1, "s")}}}, "s", false},
		"two branches caught":  {ledger{Branches: map[string][]ledgerEntry{"x": {e(cc, 1, "s")}, "y": {e(cc, 1, "s")}}}, "s", true},
	} {
		if got := draftsCaught(tc.l)[draftCopy{"n.go", "F", "c", "b", tc.sum, 1}]; got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	if draftsCaught(ledger{Branches: map[string][]ledgerEntry{"x": {{File: "m.go", Fn: "F", Cond: "c", Body: "b", Verdict: "caught", Line: 1, Sum: "s", Nth: 1}}}})[draftCopy{"n.go", "F", "c", "b", "s", 1}] {
		t.Error("a verdict of another file judged")
	}
}

// The draft guard is judged by a sweep of the draft commit's own bytes: a sweep of
// the head does not answer for it. That sweep may be made from any working tree of
// the clone, on a branch or on none, since the ledger is the clone's.
func TestADraftIsJudgedByASweepOfItsOwnCommit(t *testing.T) {
	for name, add := range map[string][]string{
		"detached":          {"--detach"},
		"on another branch": {"-b", "side"},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			// The guard was swept once, in bytes no commit holds.
			dvSweep(t, work, "n.go", dvA+"// edited before the commit\n", caught)
			ciCommit(t, work, "n.go", dvA)
			draft := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
			ciCommit(t, work, "n.go", dvB)
			dvSweep(t, work, "n.go", dvB, caught)
			ciClean(t, "n.go", dvB)
			ciWant(t, judged(t, work), "n.go:One  if with == nil")
			wt := filepath.Join(t.TempDir(), "wt")
			gitIn(t, work, append(append([]string{"worktree", "add", "-q"}, add...), wt, draft)...)
			dvSweep(t, wt, "n.go", dvA, caught)
			ciWant(t, judged(t, work))
		})
	}
}

// A published guard whose condition a draft commit changed, then restored: the
// head's guard replaces the draft's, since the draft's tree held none of it and
// the head holds it, plainly caught. An earlier commit of the push that still
// held it does not count against it.
func TestARestoredPublishedGuardReplacesTheDraftOfItsCondition(t *testing.T) {
	const base = "package g\n\nfunc F(a, b, w int) int {\n\ts := 0\n\tif a <= w {\n\t\treturn s\n\t}\n\tif w < 0 {\n\t\treturn -1\n\t}\n\ts++\n\treturn s + b\n}\n"
	draft := strings.Replace(base, "if a <= w", "if b <= w", 1)
	earlier := strings.Replace(base, "s++", "s += 2", 1)
	lost := []string{"n.go:F  if b <= w"}
	for name, tc := range map[string]struct {
		earlier, unswept, panicked bool
		want                       []string
	}{
		"restored":                                {},
		"after an earlier commit that held it":    {earlier: true},
		"the draft commit not swept":              {unswept: true, want: lost},
		"the restored guard caught by PANIC only": {panicked: true, want: lost},
	} {
		t.Run(name, func(t *testing.T) {
			work := removalRepo(t, map[string]string{"n.go": base}, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
			if tc.earlier {
				ciCommit(t, work, "n.go", earlier)
				dvSweep(t, work, "n.go", earlier, caught)
			}
			if tc.unswept {
				// Asked once, in bytes no commit holds.
				dvSweep(t, work, "n.go", draft+"// edited before the commit\n", caught)
			}
			ciCommit(t, work, "n.go", draft)
			if !tc.unswept {
				dvSweep(t, work, "n.go", draft, caught)
			}
			ciCommit(t, work, "n.go", base)
			dvSweep(t, work, "n.go", base, caught)
			ciClean(t, "n.go", base)
			// After ciClean, which writes the record of the same bytes.
			if tc.panicked {
				hrRecord(t, base, func(r *record, at guard) {
					r.Needed = []entry{{Line: at.line, Cond: at.cond, Verdict: caughtByPanic}}
				})
			}
			v, err := judgeRemovals(work, "")
			if err != nil {
				t.Fatal(err)
			}
			got := removedOf(v)
			if len(got) != len(tc.want) || len(got) == 1 && !strings.HasPrefix(got[0], tc.want[0]) {
				t.Errorf("removed %q, want %q", got, tc.want)
			}
		})
	}
}
