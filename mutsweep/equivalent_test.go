package main

import (
	"errors"
	"strings"
	"testing"
)

func TestParseEquivalentsReadsOneDeclarationPerLine(t *testing.T) {
	q := parseEquivalents(strings.Join([]string{
		"g.go:Check: n > 100: the caller clamps, see g.go:40-44",
		"",
		"no colons at all",
		"g.go:Check",                // no mutation
		"g.go:Check:   ",            // a blank one
		":Check: n > 1: x",          // no file
		"g.go: : n > 1: x",          // no function
		"  h.go : T.M :  a:  b  c ", // spaces around the parts, white space folded
	}, "\n"))
	if len(q.decls) != 2 {
		t.Fatalf("got %d declarations, want 2: %+v", len(q.decls), q.decls)
	}
	if d := q.decls[0]; d.file != "g.go" || d.fn != "Check" || d.rest != "n > 100: the caller clamps, see g.go:40-44" {
		t.Errorf("first = %+v", d)
	}
	if d := q.decls[1]; d.file != "h.go" || d.fn != "T.M" || d.rest != "a: b c" {
		t.Errorf("second = %+v", d)
	}
}

func TestHasCitation(t *testing.T) {
	for proof, want := range map[string]bool{
		"see g.go:40":                    true,
		"see g.go:40-44":                 true,
		"(g.go:40)":                      true,
		"see a/b/c.go:7, and more":       true,
		"see a/b.go:7.":                  true,
		"[pkg/x.go:3-3]":                 true,
		"g.go:40":                        true,
		"see g.go:44-40":                 false, // a descending range
		"see g.go:0":                     false, // lines start at 1
		"no citation at all":             false,
		"":                               false,
		"see x:12":                       false, // a bare word is not a path
		"see 12:34":                      false,
		"see http://e.org/a.go:3":        false, // the tail of a URL
		"g.go:40x":                       false,
		"g.go: 40":                       false,
		"see a.go:b.go:3":                false, // not preceded by a separator
		"first nothing, then a.go:9-12!": false, // '!' does not end a citation
	} {
		if got := hasCitation(proof); got != want {
			t.Errorf("hasCitation(%q) = %v, want %v", proof, got, want)
		}
	}
	// A bad range does not hide a later good citation.
	if !hasCitation("a.go:9-3 but b.go:4") {
		t.Error("a descending range hid a valid citation")
	}
}

func TestClaimMatchesExactlyAndOnce(t *testing.T) {
	q := parseEquivalents("g.go:Check: n > 100: proof g.go:1\ng.go:Check: n > 100: proof g.go:2\ng.go:Check: m: {k: v} x g.go:3")
	if _, ok := q.claim("g.go", "Other", "n > 100"); ok {
		t.Error("another function matched")
	}
	if _, ok := q.claim("h.go", "Check", "n > 100"); ok {
		t.Error("another file matched")
	}
	if _, ok := q.claim("g.go", "Check", "n >= 101"); ok {
		t.Error("another mutation matched")
	}
	if _, ok := q.claim("g.go", "Check", "n > 10"); ok {
		t.Error("a mutation that is only a prefix of the declared one matched")
	}
	if p, ok := q.claim("g.go", "Check", "n  >  100"); !ok || p != "proof g.go:1" {
		t.Errorf("first claim = %q, %v", p, ok)
	}
	// One declaration exempts ONE survivor: the twin takes the second.
	if p, ok := q.claim("g.go", "Check", "n > 100"); !ok || p != "proof g.go:2" {
		t.Errorf("second claim = %q, %v", p, ok)
	}
	if _, ok := q.claim("g.go", "Check", "n > 100"); ok {
		t.Error("a third survivor was exempted by two declarations")
	}
	// A mutation that holds ": " still matches, the proof is what follows it.
	if p, ok := q.claim("g.go", "Check", "m"); !ok || p != "{k: v} x g.go:3" {
		t.Errorf("claim of a colon-holding rest = %q, %v", p, ok)
	}
	if got := q.stale(); len(got) != 0 {
		t.Errorf("stale = %q, want none", got)
	}
}

func TestStaleListsTheUnusedDeclarations(t *testing.T) {
	q := parseEquivalents("g.go:Check: a: p g.go:1\ng.go:Check: b: p g.go:2")
	q.claim("g.go", "Check", "a")
	got := q.stale()
	if len(got) != 1 || got[0] != "Mutant-Equivalent: g.go:Check: b: p g.go:2" {
		t.Errorf("stale = %q", got)
	}
}

func TestEquivalentOnlyAnswersASurvivorOfAFunction(t *testing.T) {
	src := []byte(guardedTwo)
	v := &verdictOf{equivRead: true, equiv: parseEquivalents("g.go:Check: n > 100: proof g.go:1")}
	if v.equivalent("g.go", ".", "g.go", src, entry{Line: 10, Verdict: hung, Cond: "n > 100"}) {
		t.Error("a HUNG mutant was exempted")
	}
	if v.equivalent("g.go", ".", "g.go", src, entry{Line: 10, Verdict: caughtByPanic, Cond: "n > 100"}) {
		t.Error("a caught-by-PANIC mutant was exempted")
	}
	if v.equivalent("g.go", ".", "g.go", src, entry{Line: 3, Verdict: survived, Cond: "n > 100"}) {
		t.Error("a line with no refusal was exempted")
	}
	if v.equivNote != nil {
		t.Errorf("a line with no refusal got the hint %q: no function to declare", v.equivNote)
	}
	if v.equivalent("g.go", ".", "g.go", []byte("package g\nfunc ("), entry{Line: 10, Verdict: survived, Cond: "n > 100"}) {
		t.Error("an unparsable file was exempted")
	}
	if v.equivNote != nil {
		t.Errorf("an unparsable file got the hint %q: no function to declare", v.equivNote)
	}
	if len(v.allowed) != 0 {
		t.Errorf("printed %q though nothing was exempted", v.allowed)
	}
	if !v.equivalent("g.go", ".", "g.go", src, entry{Line: 10, Verdict: survived, Cond: "n > 100"}) {
		t.Fatal("the declared survivor was not exempted")
	}
	if len(v.allowed) != 1 || !strings.Contains(v.allowed[0], "mutant EQUIVALENT, allowed by Mutant-Equivalent") ||
		!strings.Contains(v.allowed[0], "g.go:10 in Check  if n > 100  -- proof g.go:1") || !strings.Contains(v.allowed[0], "stays in the code") {
		t.Errorf("printed %q", v.allowed)
	}
	if len(v.equivNote) != 0 {
		t.Errorf("an exempted survivor left a note: %q", v.equivNote)
	}
}

func TestEquivalentNotes(t *testing.T) {
	src := []byte(guardedTwo)
	v := &verdictOf{equivRead: true, equiv: parseEquivalents("g.go:Check: n > 100: it just works")}
	if v.equivalent("g.go", ".", "g.go", src, entry{Line: 10, Verdict: survived, Cond: "n > 100"}) {
		t.Fatal("a proof without a citation exempted")
	}
	if len(v.equivNote) != 1 || !strings.Contains(v.equivNote[0], "cites no path:line") || len(v.allowed) != 0 {
		t.Errorf("note = %q, allowed = %q", v.equivNote, v.allowed)
	}
	w := &verdictOf{}
	if w.equivalent("g.go", ".", "g.go", src, entry{Line: 10, Verdict: survived, Cond: "n > 100"}) {
		t.Fatal("no declaration exempted")
	}
	if len(w.equivNote) != 1 || !strings.Contains(w.equivNote[0], "Mutant-Equivalent: g.go:Check@10: n > 100: <proof citing path:line>") {
		t.Errorf("the hint does not give the trailer to write: %q", w.equivNote)
	}
	if got := w.equivalentStale(); got != nil {
		t.Errorf("stale of nothing = %q", got)
	}
}

// ⭐ End to end, against a real repository: the declared survivor is allowed and
// PRINTED, the guard stays; the same push with the guard's text changed, a proof
// without a citation, or a declaration that matches nothing, is refused.
func TestMutantEquivalentTrailerAtTheGate(t *testing.T) {
	survivor := []entry{{Line: 7, Verdict: caughtByPanic, Cond: "n < 0"}, {Line: 10, Verdict: survived, Cond: "n > 100"}}
	tests := []struct {
		name    string
		trailer string
		code    int
		want    []string
		notWant []string
	}{
		{"declared with a citation", "Mutant-Equivalent: g.go:Check: n > 100: the caller clamps, see g.go:5-8", 0,
			[]string{"mutant EQUIVALENT, allowed by Mutant-Equivalent", "g.go:10 in Check  if n ", "the caller clamps"}, nil},
		{"no declaration", "Reviewed-By: someone", 2,
			[]string{"SURVIVED g.go:10", "Mutant-Equivalent: g.go:Check@10: n > 100: <proof citing path:line>"}, nil},
		{"no citation", "Mutant-Equivalent: g.go:Check: n > 100: it is obviously dead", 2,
			[]string{"SURVIVED g.go:10", "cites no path:line"}, []string{"matches no surviving mutant"}},
		{"the guard text changed", "Mutant-Equivalent: g.go:Check: n >= 101: see g.go:1", 2,
			[]string{"SURVIVED g.go:10", "matches no surviving mutant", "Mutant-Equivalent: g.go:Check: n >= 101"}, []string{"allowed by Mutant-Equivalent"}},
		{"another function", "Mutant-Equivalent: g.go:Other: n > 100: see g.go:1", 2,
			[]string{"SURVIVED g.go:10", "matches no surviving mutant"}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(recordsEnv, t.TempDir())
			work := newPushRepo(t)
			panicRecord(t, work, survivor)
			gitIn(t, work, "commit", "--allow-empty", "-m", "declare", "-m", tc.trailer)
			code, msg, why := hookOn(t, work, "gitpush")
			if code != tc.code {
				t.Fatalf("exit %d, want %d:\n%s\n%s", code, tc.code, msg, why)
			}
			all := msg + why
			for _, w := range tc.want {
				if !strings.Contains(all, w) {
					t.Errorf("output lacks %q:\n%s", w, all)
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(all, w) {
					t.Errorf("output holds %q:\n%s", w, all)
				}
			}
		})
	}
}

// A stale declaration beside a used one is refused, and the MUTSWEEP_SKIP waiver
// does not reach it. (Declarations are read when a survivor asks for one.)
func TestAStaleMutantEquivalentIsRefusedWhateverTheWaiver(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, []entry{{Line: 10, Verdict: survived, Cond: "n > 100"}})
	gitIn(t, work, "commit", "--allow-empty", "-m", "declare", "-m",
		"Mutant-Equivalent: g.go:Check: n > 100: see g.go:1\nMutant-Equivalent: g.go:Check: n > 7: see g.go:1")
	for _, cmd := range []string{"gitpush", "MUTSWEEP_SKIP=1 gitpush"} {
		code, _, why := hookOn(t, work, cmd)
		if code != 2 || !strings.Contains(why, "matches no surviving mutant") {
			t.Errorf("%s: exit %d, want a refusal for the stale declaration:\n%s", cmd, code, why)
		}
	}
}

func TestJudgeReadsTheDeclarationsOrRefuses(t *testing.T) {
	if _, err := loadEquivalents(t.TempDir(), "main"); err == nil {
		t.Error("loadEquivalents of a directory that is no repository did not fail")
	}
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, []entry{{Line: 10, Verdict: survived, Cond: "n > 100"}})
	withGit(t, func(args []string) ([]byte, error, bool) {
		for _, a := range args {
			if strings.HasPrefix(a, "--format=%(trailers:key="+equivalentKey) {
				return nil, errors.New("git exploded"), true
			}
		}
		return nil, nil, false
	})
	v, err := judge(work, "")
	if err != nil || len(v.unjudged) != 1 || !strings.Contains(v.unjudged[0], "git exploded") {
		t.Errorf("err = %v, unjudged = %q: an unreadable trailer log is said, not silent", err, v.unjudged)
	}
	if len(v.refused["g.go"]) == 0 {
		t.Error("the survivor was not refused when its declarations could not be read")
	}
}

// FuzzParseEquivalents: whatever a commit message holds, the parser never panics,
// and what it returns is well formed.
func FuzzParseEquivalents(f *testing.F) {
	for _, s := range []string{
		"g.go:Check: n > 100: see g.go:40-44",
		"g.go:T.M: a: b: c",
		"::", ":::", "a:b:c", " : : ", "g.go:Check:\x00:x", "g.go:(package level): x != nil: p.go:1",
		"g.go:Check: n > 100: see g.go:40-44\n\nh.go:F: y: h.go:2",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		q := parseEquivalents(s)
		for _, d := range q.decls {
			if d.file == "" || d.fn == "" || d.rest == "" || d.rest != fields(d.rest) {
				t.Fatalf("malformed declaration %+v from %q", d, s)
			}
			if strings.ContainsAny(d.file, "\n") || strings.ContainsAny(d.fn, "\n") {
				t.Fatalf("a newline leaked into %+v", d)
			}
			hasCitation(d.rest)
			q.claim(d.file, d.fn, d.rest)
		}
		q.stale()
	})
}
