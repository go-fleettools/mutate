package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Round 3 of #57: what the ledger's "does HEAD still hold it" rule must not clear,
// and what "the push touches" must name. Each case files its entries with the real
// noteBranch (sweepFile), so the ledger holds what a sweep writes.

// sweepFile files every refusal of src (the working-tree text of file) as swept.
func sweepFile(t *testing.T, work, file, src string) {
	t.Helper()
	fns, err := funcsOf(".", filepath.Base(file), []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var rs []result
	for _, fn := range fns {
		for _, r := range fn.refs {
			rs = append(rs, result{guard: guard{dir: filepath.Dir(filepath.Join(work, file)), file: filepath.Base(file), line: r.line, cond: r.cond}, verdict: survived})
		}
	}
	if len(rs) == 0 {
		t.Fatalf("no refusal in %s", file)
	}
	if err := noteBranch(filepath.Join(work, filepath.FromSlash(file)), []byte(src), rs); err != nil {
		t.Fatal(err)
	}
}

func putFile(t *testing.T, work, file, src string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(work, filepath.FromSlash(file)), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commitAllFiles(t *testing.T, work, msg string) {
	t.Helper()
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", msg)
}

const (
	rdBase = "package g\n\nfunc O(x int) (int, error) {\n\treturn x, nil\n}\n"
	// rdBaseDraft is rdBase with a guard no commit ever holds.
	rdBaseDraft = "package g\n\nimport \"errors\"\n\nfunc O(x int) (int, error) {\n\tif x < 0 {\n\t\treturn 0, errors.New(\"neg\")\n\t}\n\treturn x, nil\n}\n"

	rdTwo     = "package g\n\nimport \"errors\"\n\nfunc Two(err, cerr error) error {\n\tif err != nil {\n\t\treturn errors.New(\"first\")\n\t}\n\tif cerr != nil {\n\t\treturn cerr\n\t}\n\treturn nil\n}\n"
	rdTwoLess = "package g\n\nfunc Two(err, cerr error) error {\n\tif cerr != nil {\n\t\treturn cerr\n\t}\n\treturn nil\n}\n"

	rdRun     = "package g\n\nimport \"errors\"\n\nfunc Run(f, g func() error) error {\n\terr := f()\n\tif err != nil {\n\t\treturn errors.New(\"f failed\")\n\t}\n\terr = g()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	rdRunLess = "package g\n\nfunc Run(f, g func() error) error {\n\t_ = f()\n\terr := g()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"

	rdCalls     = "package g\n\nimport \"errors\"\n\nfunc P(a, b func() error) error {\n\tif err := a(); err != nil {\n\t\treturn err\n\t}\n\tif err := b(); err != nil {\n\t\treturn errors.New(\"b\")\n\t}\n\treturn nil\n}\n"
	rdCallsLess = "package g\n\nimport \"errors\"\n\nfunc P(a, b func() error) error {\n\tif err := a(); err != nil {\n\t\treturn err\n\t}\n\t_ = b()\n\t_ = errors.New\n\treturn nil\n}\n"

	rdOne        = "package g\n\nimport \"errors\"\n\nfunc One(with *int) error {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n"
	rdOneNone    = "package g\n\nfunc One(with *int) error {\n\treturn nil\n}\n"
	rdOneSuccess = "package g\n\nfunc One(with *int) error {\n\tif with == nil {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
	rdOneStrong  = "package g\n\nimport \"errors\"\n\nfunc One(with *int) error {\n\tif with == nil && ok {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n\nvar ok = true\n"
	rdOneWeak    = "package g\n\nimport \"errors\"\n\nfunc One(with *int) error {\n\tif with == nil || ok {\n\t\treturn errOther\n\t}\n\treturn nil\n}\n\nvar ok = true\nvar errOther = errors.New(\"other\")\n"
)

// rdRepo is a clone on `feature` (one commit, h.go) over a base holding o.go.
func rdRepo(t *testing.T) string {
	t.Helper()
	return removalRepo(t, map[string]string{"o.go": rdBase}, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
}

// guardsRemoved runs the committed history of one new file through the check:
// the file is committed, swept, and then replaced.
func guardsRemoved(t *testing.T, before, after string) verdictOf {
	t.Helper()
	work := rdRepo(t)
	putFile(t, work, "n.go", before)
	sweepFile(t, work, "n.go", before)
	commitAllFiles(t, work, "guarded")
	putFile(t, work, "n.go", after)
	commitAllFiles(t, work, "changed")
	return judged(t, work)
}

func TestADeletedGuardIsNotAnsweredByAnotherGuardWhoseTextContainsIt(t *testing.T) {
	// err != nil / cerr != nil: the survivor is another check.
	v := guardsRemoved(t, rdTwo, rdTwoLess)
	if got := removedOf(v); len(got) != 1 || got[0] != "n.go:Two  if err != nil" {
		t.Errorf("removed %q unread %q failed %q", got, v.unread, v.failed)
	}
}

func TestOneOfTwoSweptChecksOfTheSameConditionIsStillCounted(t *testing.T) {
	// Two `err != nil` with different bodies; the first one is deleted.
	v := guardsRemoved(t, rdRun, rdRunLess)
	if got := removedOf(v); len(got) != 1 || got[0] != "n.go:Run  if err != nil" {
		t.Errorf("removed %q unread %q failed %q", got, v.unread, v.failed)
	}
	// The same, with the checks written as `if err := f(); err != nil`.
	v = guardsRemoved(t, rdCalls, rdCallsLess)
	if got := removedOf(v); len(got) != 1 {
		t.Errorf("calls: removed %q unread %q failed %q", got, v.unread, v.failed)
	}
}

func TestAGuardStrengthenedByAnAndIsHeldButAWeakeningIsNot(t *testing.T) {
	v := guardsRemoved(t, rdOne, rdOneStrong)
	if got := removedOf(v); len(got) != 0 || len(v.unread) != 0 {
		t.Errorf("a strengthening was refused: %q unread %q", got, v.unread)
	}
	// `with == nil || ok` is no longer `with == nil`, and its body is another one
	// (a condition edited in place WITH its body is the sweep's of the edited
	// line to judge): the ledger's answer must not be "held".
	work := rdRepo(t)
	putFile(t, work, "n.go", rdOne)
	sweepFile(t, work, "n.go", rdOne)
	commitAllFiles(t, work, "guarded")
	putFile(t, work, "n.go", rdOneWeak)
	commitAllFiles(t, work, "weakened")
	v = judged(t, work)
	if got := removedOf(v); len(got) != 1 {
		t.Errorf("a weakening was held: removed %q unread %q", got, v.unread)
	}
}

func TestHoldsIsStructuralNotATextSearch(t *testing.T) {
	for _, tc := range []struct {
		head, entry string
		want        bool
	}{
		{"err != nil", "err != nil", true},
		{"(err != nil)", "err != nil", true},
		{"got == 0 && err == nil", "got == 0", true},
		{"a && b && c", "a && c", true},
		{"cerr != nil", "err != nil", false},
		{"rerr != nil", "err != nil", false},
		{"!ok", "ok", false},
		{"len(p) < 0", "n < 0", false},
		{"x || y", "x", false},
		{"x || true", "x", false},
		{"x", "x && y", false},
		{"x &&", "x", false}, // does not parse: the text, whole
		{"x &&", "x &&", true},
	} {
		if got := holds(tc.head, tc.entry); got != tc.want {
			t.Errorf("holds(%q, %q) = %v, want %v", tc.head, tc.entry, got, tc.want)
		}
	}
}

func TestABodyMadeABareReturnOfZeroValuesIsNotTheSameGuard(t *testing.T) {
	// Round 7: the base never held this guard and the head still holds its
	// condition, so it is an addition and its body is not compared.
	v := guardsRemoved(t, rdOne, rdOneSuccess)
	if got := removedOf(v); len(got) != 0 || len(v.unread) != 0 {
		t.Errorf("an added guard the head still holds was refused: removed %q unread %q", got, v.unread)
	}
	for body, want := range map[string]bool{
		"{ return nil ; }":               true,
		"{ return 0 , nil ; }":           true,
		`{ return "" , false ; }`:        true,
		"{ return ; }":                   true,
		"{ return err ; }":               false,
		"{ return - 1 ; }":               false,
		"{ x = 1 ; return nil ; }":       false,
		`{ return errors.New ( "" ) ; }`: false,
		"{ }":                            false,
	} {
		if got := bareZeroReturn(body); got != want {
			t.Errorf("bareZeroReturn(%q) = %v, want %v", body, got, want)
		}
	}
}

func TestAnEntryFiledTwiceIsOneGuardAndABaseGuardAnswersOneEntry(t *testing.T) {
	e := ledgerEntry{"f.go", "F", "err != nil", "{ return err ; }", fakeID, fakeID}
	pkg := pkgFuncs{}
	overlay(pkg, "f.go", []ledgerEntry{e, e})
	if n := len(pkg["f.go"]["F"].refs); n != 1 {
		t.Errorf("a duplicate sweep record counted twice: %d refs", n)
	}
	// The base holds one `err != nil`; the ledger has that one and another.
	own := ref{cond: "err != nil", body: "{ return err ; }"}
	pkg = pkgFuncs{"f.go": {"F": &fnRefusals{bare: "F", refs: []ref{own}}}}
	other := e
	other.Body = "{ return errors . New ( \"\" ) ; }"
	overlay(pkg, "f.go", []ledgerEntry{e, other})
	refs := pkg["f.go"]["F"].refs
	if len(refs) != 2 || refs[1].body != other.Body || !refs[1].swept {
		t.Errorf("the second guard was lost: %+v", refs)
	}
}

// A draft whose function the push committed in ANOTHER file of the package, without
// the guard, is a removal although no commit names the draft's file.
func TestADraftMovedToAnotherFileWithoutItsGuardIsRefused(t *testing.T) {
	work := rdRepo(t)
	putFile(t, work, "n.go", rdOne)
	commitAllFiles(t, work, "guarded")
	sweepFile(t, work, "n.go", rdOne)
	if err := os.Remove(filepath.Join(work, "n.go")); err != nil {
		t.Fatal(err)
	}
	putFile(t, work, "m.go", rdOneNone)
	commitAllFiles(t, work, "the function, elsewhere")
	if got := removedOf(judged(t, work)); len(got) != 1 || got[0] != "n.go:One  if with == nil" {
		t.Errorf("removed %q", got)
	}
	// A draft no commit of the push held, whose function the push does not define
	// anywhere, stays unjudged.
	other := rdRepo(t)
	putFile(t, other, "n.go", rdOne)
	sweepFile(t, other, "n.go", rdOne)
	if err := os.Remove(filepath.Join(other, "n.go")); err != nil {
		t.Fatal(err)
	}
	putFile(t, other, "m.go", "package g\n\nfunc Other() int { return 1 }\n")
	commitAllFiles(t, other, "another function")
	if got := removedOf(judged(t, other)); len(got) != 0 {
		t.Errorf("an unrelated push was refused: %q", got)
	}
}

// A draft guard added to a function of an existing file, swept on this branch, and
// reverted before any commit leaves the file as the base has it and no commit names
// it. Round 7 (flipped from "IsRefused"): the guard is in none of base, head or the
// range, so the push never held it and removes nothing (the harden#8 shape).
func TestADraftRevertedInAFileNoCommitNamesIsNotARemoval(t *testing.T) {
	work := rdRepo(t)
	putFile(t, work, "o.go", rdBaseDraft)
	sweepFile(t, work, "o.go", rdBaseDraft)
	putFile(t, work, "o.go", rdBase)
	putFile(t, work, "h.go", "package g\n\nfunc H() int { return 2 }\n")
	commitAllFiles(t, work, "something else")
	v := judged(t, work)
	if got := removedOf(v); len(got) != 0 || len(v.unread) != 0 || len(v.failed) != 0 {
		t.Errorf("removed %q unread %q failed %q", got, v.unread, v.failed)
	}
}

func TestANonASCIIFileNameIsNamedByTheCommitsThatTouchedIt(t *testing.T) {
	work := rdRepo(t)
	putFile(t, work, "é.go", rdOne)
	commitAllFiles(t, work, "guarded")
	sweepFile(t, work, "é.go", rdOne)
	putFile(t, work, "é.go", rdOneNone)
	commitAllFiles(t, work, "unguarded")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("removed %q", got)
	}
}

func TestAFileOnlyAMergeCommitChangedIsNamed(t *testing.T) {
	work := rdRepo(t)
	putFile(t, work, "n.go", rdOne)
	commitAllFiles(t, work, "guarded")
	sweepFile(t, work, "n.go", rdOne)
	gitIn(t, work, "checkout", "-q", "-b", "side", "feature")
	putFile(t, work, "s.go", "package g\n\nfunc S() int { return 1 }\n")
	commitAllFiles(t, work, "side")
	gitIn(t, work, "checkout", "-q", "feature")
	gitIn(t, work, "merge", "-q", "--no-ff", "--no-commit", "side")
	putFile(t, work, "n.go", rdOneNone)
	commitAllFiles(t, work, "merge side")
	if got := removedOf(judged(t, work)); len(got) != 1 {
		t.Errorf("removed %q", got)
	}
}

// Working-tree mode (the commit and the push in one command): a new file staged
// without its guard is judged although no commit names it yet.
func TestAStagedNewFileIsJudgedInWorkingTreeMode(t *testing.T) {
	work := rdRepo(t)
	putFile(t, work, "n.go", rdOne)
	commitAllFiles(t, work, "guarded")
	sweepFile(t, work, "n.go", rdOne)
	putFile(t, work, "n.go", rdOneNone)
	gitIn(t, work, "add", "-A")
	v, err := judgeRemovals(work)
	if err != nil {
		t.Fatal(err)
	}
	if got := removedOf(v); len(got) != 1 {
		t.Errorf("removed %q unread %q failed %q", got, v.unread, v.failed)
	}
	if !slices.Equal(v.failed, nil) {
		t.Errorf("failed %q", v.failed)
	}
}

// Working-tree mode when git cannot name the index's files: said, and nothing is
// reported removed on a guess.
func TestAWorkingTreeDiffGitCannotAnswerIsSaidNotGuessed(t *testing.T) {
	work := rdRepo(t)
	putFile(t, work, "n.go", rdOne)
	sweepFile(t, work, "n.go", rdOne)
	putFile(t, work, "n.go", rdOneNone)
	gitIn(t, work, "add", "-A")
	withGit(t, func(args []string) ([]byte, error, bool) {
		if args[0] == "diff" && slices.Contains(args, "-z") {
			return nil, errors.New("git said no"), true
		}
		return nil, nil, false
	})
	v, err := judgeRemovals(work)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.failed) != 1 || !strings.Contains(v.failed[0], "git said no") || len(removedOf(v)) != 0 {
		t.Errorf("failed %q removed %q", v.failed, removedOf(v))
	}
}

// A package that cannot be listed while looking for a moved function is judged, not
// skipped: the draft's file is read and its guard still answers for itself.
func TestAPackageThatCannotBeReadWhereADraftMayHaveMovedIsJudgedAnyway(t *testing.T) {
	work := rdRepo(t)
	putFile(t, work, "n.go", rdOne)
	commitAllFiles(t, work, "guarded")
	sweepFile(t, work, "n.go", rdOne)
	if err := os.Remove(filepath.Join(work, "n.go")); err != nil {
		t.Fatal(err)
	}
	putFile(t, work, "m.go", rdOneNone)
	commitAllFiles(t, work, "the function, elsewhere")
	listed := 0
	withGit(t, func(args []string) ([]byte, error, bool) {
		if args[0] == "ls-tree" {
			listed++
			return nil, errors.New("git said no"), true
		}
		return nil, nil, false
	})
	v := judged(t, work)
	if listed == 0 || len(removedOf(v)) != 0 {
		t.Errorf("listed %d removed %q: an unreadable package must not pass as a removal", listed, removedOf(v))
	}
	said := false
	for _, f := range v.failed {
		said = said || (strings.HasPrefix(f, "n.go: ") && strings.Contains(f, "git said no"))
	}
	if !said {
		t.Errorf("failed %q: the draft's file was not judged, so the unreadable package went unsaid", v.failed)
	}
}

// A push that touches no file of the entry's directory reads no package at all.
func TestAPushElsewhereInTheTreeReadsNoPackageForADraft(t *testing.T) {
	work := rdRepo(t)
	if err := os.MkdirAll(filepath.Join(work, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	putFile(t, work, "pkg/n.go", rdOne) // an uncommitted draft; the push touches h.go only
	sweepFile(t, work, "pkg/n.go", rdOne)
	listed := 0
	withGit(t, func(args []string) ([]byte, error, bool) {
		if args[0] == "ls-tree" {
			listed++
			return nil, errors.New("git said no"), true
		}
		return nil, nil, false
	})
	v := judged(t, work)
	if listed != 0 || len(v.failed) != 0 || len(removedOf(v)) != 0 {
		t.Errorf("listed %d failed %q removed %q: nothing near the draft was touched", listed, v.failed, removedOf(v))
	}
}

func TestBareZeroReturnReadsTheBodyTokens(t *testing.T) {
	for body, want := range map[string]bool{
		"":                         false,
		"{ } ;":                    false,
		"{ nil ; }":                false,
		"{ return ; }":             true,
		"{ return nil , 0 ; }":     true,
		"{ return err ; }":         false,
		"{ x ( ) ; return nil ; }": false,
	} {
		if got := bareZeroReturn(body); got != want {
			t.Errorf("bareZeroReturn(%q) = %v, want %v", body, got, want)
		}
	}
}

// A draft guard edited between two sweeps is TWO entries (round 4: a re-sweep never
// removes or replaces an entry). A reworded message is the same entry (strings are
// blanked); a strengthened condition is another one, so the one guard HEAD holds
// answers one of them and the other is refused, until a trailer says why.
func TestAGuardStrengthenedBetweenSweepsLeavesTwoEntries(t *testing.T) {
	work := rdRepo(t)
	rewritten := "package g\n\nimport \"errors\"\n\nfunc One(with *int) error {\n\tif with == nil {\n\t\treturn errors.New(\"other text\")\n\t}\n\treturn nil\n}\n"
	for _, src := range []string{rdOne, rewritten} {
		putFile(t, work, "n.go", src)
		sweepFile(t, work, "n.go", src)
		commitAllFiles(t, work, "edit")
	}
	if got := removedOf(judged(t, work)); len(got) != 0 {
		t.Errorf("a reworded message was a second guard: %q", got)
	}
	putFile(t, work, "n.go", rdOneStrong)
	sweepFile(t, work, "n.go", rdOneStrong)
	commitAllFiles(t, work, "strengthened")
	// Round 7: the base never held the guard and the head holds its strengthened form,
	// so an addition, not a removal (it was a second refused entry before).
	if got := removedOf(judged(t, work)); len(got) != 0 {
		t.Errorf("an added guard the head holds in a stronger form was refused: removed %q", got)
	}
}
