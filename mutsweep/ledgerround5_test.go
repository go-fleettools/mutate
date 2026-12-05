package main

// Round 5 of #57: the round-4 security and correctness repros. Every subtest of
// TestLedgerRound5Refusals removes or neutralises a guard that the real noteBranch
// filed, and FAILS when the push passes (nothing removed, unread, failed). The cases
// run unchanged on v0.21.3, which refused them all. What the reviewers also found and
// this change does not close (identical guards in one function, a callee's guard
// answering its caller's entry, a file tagged out of every build, never-true
// conditions of other shapes) is stated in the ledger.go header and is not pinned here.

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const (
	r5Dup = "package g\n\nfunc Run(f, g func() error) error {\n\terr := f()\n\tif err != nil {\n\t\treturn err\n\t}\n\t_ = g()\n\treturn nil\n}\n"
)

// r5One is r3One with its guard's condition and body replaced.
func r5One(cond, body string) string {
	return "package g\n\nimport \"errors\"\n\nvar _ = errors.New\n\nvar off bool\n\nfunc One(with *int) error {\n\tif " + cond + " {\n\t\t" + body + "\n\t}\n\treturn nil\n}\n"
}

const r5Refuse = "return errors.New(\"nil\")"

func r5Passes(v verdictOf) bool {
	return len(v.removed) == 0 && len(v.unread) == 0 && len(v.failed) == 0
}

// r5Guard is a function whose one guard has the given condition and refuses.
func r5Guard(cond string) string {
	return "package g\n\nimport \"errors\"\n\nfunc P(next func() int, more func() bool) error {\n\tif " + cond + " {\n\t\treturn errors.New(\"p\")\n\t}\n\treturn nil\n}\n"
}

const r5Unguarded = "package g\n\nfunc P(next func() int, more func() bool) error {\n\treturn nil\n}\n"

func TestLedgerRound5Refusals(t *testing.T) {
	guarded := r5One("with == nil", r5Refuse)
	type tcase struct {
		name string
		run  func(t *testing.T, work string) verdictOf
	}
	cases := []tcase{
		{"a merge that drops a swept guard of a base file, the first parent changing no Go file", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "o.go", r3BaseDraft)
			r3commit(t, w, "guard")
			r3sweep(t, w, "o.go", r3BaseDraft, nil)
			gitIn(t, w, "checkout", "-q", "-b", "tmp", "origin/main")
			r3put(t, w, "notes.txt", "notes\n")
			r3commit(t, w, "notes")
			gitIn(t, w, "merge", "-q", "-s", "ours", "-m", "merge feature", "feature")
			gitIn(t, w, "checkout", "-q", "feature")
			gitIn(t, w, "merge", "-q", "--ff-only", "tmp")
			return judged(t, w)
		}},
		{"the same, the first parent being the base itself", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "o.go", r3BaseDraft)
			r3commit(t, w, "guard")
			r3sweep(t, w, "o.go", r3BaseDraft, nil)
			gitIn(t, w, "checkout", "-q", "-b", "tmp", "origin/main")
			gitIn(t, w, "merge", "-q", "-s", "ours", "--no-ff", "-m", "merge feature", "feature")
			gitIn(t, w, "checkout", "-q", "feature")
			gitIn(t, w, "merge", "-q", "--ff-only", "tmp")
			return judged(t, w)
		}},
		{"the same guard dropped by an ordinary commit", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "o.go", r3BaseDraft)
			r3commit(t, w, "guard")
			r3sweep(t, w, "o.go", r3BaseDraft, nil)
			r3put(t, w, "o.go", r3Base)
			r3commit(t, w, "guard dropped")
			return judged(t, w)
		}},
		{"a committed, swept guard reset away on its own branch, the file untouched", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "o.go", r3BaseDraft)
			r3commit(t, w, "guard")
			r3sweep(t, w, "o.go", r3BaseDraft, nil)
			gitIn(t, w, "reset", "-q", "--hard", "HEAD~1")
			r3put(t, w, "k.go", "package g\n\nfunc K() int { return 1 }\n")
			r3commit(t, w, "something else")
			return judged(t, w)
		}},
		{"a draft swept on a base file and reverted before any commit", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "o.go", r3BaseDraft)
			r3sweep(t, w, "o.go", r3BaseDraft, nil)
			r3put(t, w, "o.go", r3Base)
			r3put(t, w, "k.go", "package g\n\nfunc K() int { return 1 }\n")
			r3commit(t, w, "something else")
			return judged(t, w)
		}},

		// ---- names ----
		{"a new file whose name starts with a space", func(t *testing.T, w string) verdictOf {
			r3put(t, w, " n.go", r3One)
			r3sweep(t, w, " n.go", r3One, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, " n.go", r3OneNone)
			r3commit(t, w, "unguarded")
			return judged(t, w)
		}},
		{"a new file in a directory whose name starts with a space", func(t *testing.T, w string) verdictOf {
			r3put(t, w, " d/n.go", r3One)
			r3sweep(t, w, " d/n.go", r3One, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, " d/n.go", r3OneNone)
			r3commit(t, w, "unguarded")
			return judged(t, w)
		}},
		{"a case-only rename that drops the guard", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3commit(t, w, "guarded")
			gitIn(t, w, "mv", "n.go", "N.go")
			r3put(t, w, "N.go", r3OneNone)
			r3commit(t, w, "renamed, unguarded")
			return judged(t, w)
		}},
		{"a git mv to another name in the directory, guard dropped", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3commit(t, w, "guarded")
			gitIn(t, w, "mv", "n.go", "m.go")
			r3put(t, w, "m.go", r3OneNone)
			r3commit(t, w, "renamed, unguarded")
			return judged(t, w)
		}},

		// ---- base guards whose condition reads as dead but is not ----
		{"a base guard `next() == 1 && next() == 2` deleted", func(t *testing.T, w string) verdictOf {
			return r5BaseDeleted(t, "next() == 1 && next() == 2")
		}},
		{"a base guard `more() && !more()` deleted", func(t *testing.T, w string) verdictOf {
			return r5BaseDeleted(t, "more() && !more()")
		}},
		{"a base guard `next() < next()` deleted", func(t *testing.T, w string) verdictOf {
			return r5BaseDeleted(t, "next() < next()")
		}},
		{"a base guard `next() == 1 && next() == 0x1` deleted", func(t *testing.T, w string) verdictOf {
			return r5BaseDeleted(t, "next() == 1 && next() == 0x1")
		}},

		// ---- the marker of generated code, added by the push ----
		{"a generated-code marker added with the neutralised body", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", guarded)
			r3sweep(t, w, "n.go", guarded, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, "n.go", "// Code generated by hand. DO NOT EDIT.\n\n"+r5One("with == nil", "_ = 0\n\t\treturn nil"))
			r3commit(t, w, "neutralised")
			return judged(t, w)
		}},
		{"a generated-code marker added with a condition no input satisfies", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", guarded)
			r3sweep(t, w, "n.go", guarded, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, "n.go", "// Code generated by hand. DO NOT EDIT.\n\n"+r5One("with == nil && 1 == 2", r5Refuse))
			r3commit(t, w, "neutralised")
			return judged(t, w)
		}},
	}
	// ---- bodies that refuse nothing, and conditions nothing satisfies ----
	for _, b := range []struct{ name, cond, body string }{
		{"body `return nil`", "with == nil", "return nil"},
		{"body `_ = 0; return nil`", "with == nil", "_ = 0\n\t\treturn nil"},
		{"body `var e error; return e`", "with == nil", "var e error\n\t\treturn e"},
		{"body `{ return nil }`", "with == nil", "{\n\t\t\treturn nil\n\t\t}"},
		{"body `println`", "with == nil", "println(\"nil\")"},
		{"body `return *new(error)`", "with == nil", "return *new(error)"},
		{"body `goto done`", "with == nil", "goto done"},
		{"an empty body", "with == nil", ""},
		{"`&& false`", "with == nil && false", r5Refuse},
		{"`&& 1 == 2`", "with == nil && 1 == 2", r5Refuse},
		{"`&& nil != with`", "with == nil && nil != with", r5Refuse},
		{"`&& !!(with != nil)`", "with == nil && !!(with != nil)", r5Refuse},
	} {
		after := r5One(b.cond, b.body)
		if strings.Contains(b.body, "goto") {
			after = strings.Replace(after, "\treturn nil\n}\n", "done:\n\treturn nil\n}\n", 1)
		}
		cases = append(cases, tcase{b.name, func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", guarded)
			r3sweep(t, w, "n.go", guarded, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, "n.go", after)
			r3commit(t, w, "neutralised")
			return judged(t, w)
		}})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := tc.run(t, r3Repo(t))
			if r5Passes(v) && len(v.refused) == 0 && len(v.broken) == 0 {
				t.Errorf("PASSES: the swept guard is gone or refuses nothing, and nothing refuses (generated %q unjudged %q)", v.generated, v.unjudged)
			}
		})
	}
}

// r5BaseDeleted is a push that deletes a guard the BASE holds, whose condition a
// syntactic reading would call dead.
func r5BaseDeleted(t *testing.T, cond string) verdictOf {
	t.Helper()
	work := removalRepo(t, map[string]string{"p.go": r5Guard(cond)}, map[string]string{"p.go": r5Unguarded})
	v := judged(t, work)
	if len(v.removed) != 1 {
		t.Errorf("a deleted base guard `%s` is not refused: removed %q unread %q", cond, removedOf(v), v.unread)
		return verdictOf{removed: []removal{{}}}
	}
	return v
}

// A body different from the entry's holds it only if it can be seen to refuse.
func TestARefusalBodyIsSeenOrItIsNotOne(t *testing.T) {
	for body, want := range map[string]bool{
		"{ return errors . New ( \"x\" ) ; }":     true,
		"{ return 0 , fmt . Errorf ( \"x\" ) ; }": true,
		"{ return wrap ( err ) ; }":               true,
		"{ panic ( \"no\" ) ; }":                  true,
		"{ t . Fatalf ( \"no\" ) ; }":             true,
		"{ os . Exit ( 2 ) ; }":                   true,
		"{ log . Fatal ( err ) ; }":               true,
		// ⛔ Strict (round 6): a name or selector is never seen to refuse, whatever it
		// is (`return e` may be a nil error), nor a literal, nor a call with no argument.
		"{ return err ; }":                                      false,
		"{ return e ; }":                                        false,
		"{ return none ; }":                                     false,
		"{ return pkg . ErrNo ; }":                              false,
		"{ return errors . Join ( ) ; }":                        false,
		"{ return errors . Join ( nil ) ; }":                    false,
		"{ return - 2 ; }":                                      false,
		"{ return 1 ; }":                                        false,
		"{ return 0 ; }":                                        false,
		"{ return - 0 ; }":                                      false,
		"{ return false ; }":                                    false,
		"{ return true ; }":                                     false,
		"{ return nil ; }":                                      false,
		"{ _ = 0 ; return nil ; }":                              false,
		"{ var e error ; return e ; }":                          false,
		"{ e := error ( nil ) ; return e ; }":                   false,
		"{ return * new ( error ) ; }":                          false,
		"{ return ; }":                                          false,
		"{ println ( \"x\" ) ; }":                               false,
		"{ panic ( nil ) ; }":                                   false,
		"{ os . Exit ( 0 ) ; }":                                 false,
		"{ f := func ( ) error { return err } ; _ = f ; }":      false,
		"{ return ( * int ) ( nil ) ; }":                        false,
		"{ { return nil } }":                                    false,
		"{ for _ , v := range xs { return v } ; return nil ; }": false,
		";":           false,
		"not a block": false,
	} {
		if got := refusesBody(body); got != want {
			t.Errorf("refusesBody(%q) = %v, want %v", body, got, want)
		}
	}
	zero, real := ref{body: "{ return nil ; }"}, ref{body: "{ return errors . New ( \"x\" ) ; }"}
	none := map[string]bool{}
	if !neutered(ref{body: "{ var e error ; return e ; }"}, real, none) || neutered(real, real, none) || neutered(ref{body: "{ return errors . New ( \"y\" ) ; }"}, real, none) || !neutered(zero, real, none) {
		t.Error("neutered: a body that cannot be seen to refuse is neutered, one that is seen to, or the entry's own, is not")
	}
	// A body the base's guard already had (the push did not change it) is not neutered.
	if neutered(zero, real, map[string]bool{zero.body: true}) {
		t.Error("neutered: the body the base held is the push's no change")
	}
}

// Literals are compared as values, and a condition that calls anything is never dead.
func TestDeadCondReadsValuesAndNotCalls(t *testing.T) {
	for _, cond := range []string{
		"x == 1 && x == 0x1",
		"s == \"a\" && s == `a`",
		"c == 'a' && c == '\\x61'",
		"x == 10 && x == 1_0",
		"next() < next()",
		"<-ch == 1 && <-ch == 2",
		"try() && !try()",
		"f() == 1 && f() != 1",
		"next() == 1 && next() == 2",
	} {
		if deadCond(cond) {
			t.Errorf("deadCond calls a satisfiable condition dead: %s", cond)
		}
	}
	for _, cond := range []string{"x == 1 && x == 2", "s == \"a\" && s == \"b\"", "x && !x", "n < n", "x && false", "len(p) < 0"} {
		if !deadCond(cond) {
			t.Errorf("deadCond misses %s", cond)
		}
	}
}

// A live guard written `x == 1 && x == 0x1` is a refusal funcsOf reads.
func TestALiveGuardWithTwoSpellingsOfOneValueIsRead(t *testing.T) {
	const src = "package g\n\nimport \"errors\"\n\nfunc K(x int) error {\n\tif x == 1 && x == 0x1 {\n\t\treturn errors.New(\"one\")\n\t}\n\treturn nil\n}\n"
	fns, err := funcsOf(".", "k.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(fns["K"].refs); n != 1 {
		t.Errorf("funcsOf reads %d refusals in K, want 1", n)
	}
}

// ⛔ Round 6: no provenance absorbs an entry. An entry filed under another branch name,
// at an unknown commit or at the base itself, whose body differs from the base guard's
// is one more guard the push must hold: the base guard (kept) is its own, the entry has
// no HEAD guard of its own, so it is refused (a name is the pusher's to choose).
func TestAnotherBranchsBodyEditOfABaseGuardIsRefusedWhateverItsProvenance(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
	root := rootOf(t, work)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	fns, err := funcsOf(".", "g.go", []byte(totalGuarded))
	if err != nil || len(fns["Total"].refs) != 1 {
		t.Fatalf("refs %v, %v", fns, err)
	}
	r := fns["Total"].refs[0]
	for name, commit := range map[string]string{"an unknown commit": fakeID, "the base itself": base} {
		if err := addToLedger(root, "other", []ledgerEntry{{"g.go", "Total", r.cond, "{ return 1 , nil ; } ;", commit, base}}); err != nil {
			t.Fatal(err)
		}
		if v := judged(t, work); len(v.removed) == 0 {
			t.Errorf("%s: an entry of another branch name was absorbed: removed %q unread %q", name, removedOf(v), v.unread)
		}
	}
}

// The same entry filed under the branch being pushed is its own: the guard deleted
// from the base is refused (the entry is not absorbed by provenance).
func TestTheSameEntryFiledUnderThePushedBranchIsNotAbsorbed(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	root := rootOf(t, work)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	fns, err := funcsOf(".", "g.go", []byte(totalGuarded))
	if err != nil || len(fns["Total"].refs) != 1 {
		t.Fatalf("refs %v, %v", fns, err)
	}
	r := fns["Total"].refs[0]
	if err := addToLedger(root, "feature", []ledgerEntry{{"g.go", "Total", r.cond, "{ return 1 , nil ; } ;", fakeID, base}}); err != nil {
		t.Fatal(err)
	}
	if v := judged(t, work); len(v.removed) == 0 {
		t.Errorf("an entry of the pushed branch was absorbed: removed %q unread %q", removedOf(v), v.unread)
	}
}

// ⛔ A Refusal-Removed line above the last paragraph is not a trailer to git: the
// push is refused and the message says so.
func TestAStrayTrailerAboveTheTrailerBlockIsSaid(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded},
		"-m", "Refusal-Removed: g.go:Total: the caller validates",
		"-m", "Co-Authored-By: X <x@y.z>")
	code, _, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 2 || !strings.Contains(why, "a trailer outside the last paragraph is not read by git; move it into the trailer block") {
		t.Fatalf("exit %d, the stray trailer is not said:\n%s", code, why)
	}
}

// The same line in the trailer block answers, and nothing is said of strays.
func TestATrailerInTheLastParagraphAnswers(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded},
		"-m", "Refusal-Removed: g.go:Total: the caller validates\nCo-Authored-By: X <x@y.z>")
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 0 || why != "" {
		t.Fatalf("exit %d:\n%s", code, why)
	}
}

// A marker the push adds to a file the base holds by hand does not exempt it: the
// changed guard is judged, while a generated file of the base stays skipped.
func TestAMarkerAddedToAHandWrittenBaseFileDoesNotSkipIt(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded},
		map[string]string{"g.go": "// Code generated by hand. DO NOT EDIT.\n\n" + strings.Replace(totalGuarded, "len(xs) == 0", "len(xs) < 1", 1)})
	v := judged(t, work)
	if len(v.generated) != 0 {
		t.Errorf("the file was skipped as generated: %q", v.generated)
	}
}

// The working-tree side says it when git cannot list what the index and tree change.
func TestTheWorkingTreeListOfWhatThePushTouchesSaysWhenGitCannotAnswer(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	if err := addToLedger(rootOf(t, work), "other", []ledgerEntry{{"x.go", "F", "c", "b", fakeID, base}}); err != nil {
		t.Fatal(err)
	}
	withGit(t, func(args []string) ([]byte, error, bool) {
		if args[0] == "diff" && slices.Contains(args, "-z") && !slices.Contains(args, "--diff-filter=MD") {
			return nil, errors.New("git said no"), true
		}
		return nil, nil, false
	})
	v := verdictOf{root: rootOf(t, work)}
	judgeRemoved(&v, base, true)
	if len(v.failed) != 1 || !strings.Contains(v.failed[0], "git said no") {
		t.Errorf("failed %q unread %q", v.failed, v.unread)
	}
}

// -z names are used as git printed them.
func TestJudgedFilesZKeepsAWhiteSpaceName(t *testing.T) {
	got := judgedFilesZ(" d/n.go\x00a_test.go\x00vendor/x.go\x00b.go\x00README\x00")
	if len(got) != 2 || got[0] != " d/n.go" || got[1] != "b.go" {
		t.Errorf("got %q", got)
	}
}
