package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Review probes for PR #69 (Mutant-Equivalent).

const twoSameGuards = `package g

func Check(n int) int {
	if n > 100 {
		return 1
	}
	n++
	if n > 100 {
		return 2
	}
	return 0
}
`

// One declaration answers one survivor, even when two share file, function and text.
func TestReview69OneDeclarationOneSurvivor(t *testing.T) {
	src := []byte(twoSameGuards)
	v := &verdictOf{equivRead: true, equiv: parseEquivalents("g.go:Check: n > 100: see g.go:4")}
	first := v.equivalent("g.go", ".", "g.go", src, entry{Line: 4, Verdict: survived, Cond: "n > 100"})
	second := v.equivalent("g.go", ".", "g.go", src, entry{Line: 8, Verdict: survived, Cond: "n > 100"})
	if !first || second {
		t.Errorf("first=%v second=%v: one declaration must exempt exactly one", first, second)
	}
	if s := v.equivalentStale(); s != nil {
		t.Errorf("stale = %q", s)
	}
}

// Observation (by design, not a failure): a declaration whose proof cites line 4
// exempts the guard at line 8 when line 4 is caught; the printed line names no line.
func TestReview69DeclarationIsNotBoundToALine(t *testing.T) {
	src := []byte(twoSameGuards)
	v := &verdictOf{equivRead: true, equiv: parseEquivalents("g.go:Check: n > 100: line 4 is dead, see g.go:4")}
	if !v.equivalent("g.go", ".", "g.go", src, entry{Line: 8, Verdict: survived, Cond: "n > 100"}) {
		t.Fatal("expected the line-8 survivor to be exempted (matching ignores the line)")
	}
	if strings.Contains(v.allowed[0], ":8") {
		t.Logf("printed line names the survivor's line: %q", v.allowed[0])
	} else {
		t.Logf("printed line does NOT name the survivor's line: %q", v.allowed[0])
	}
}

func TestReview69NoReuseAcrossVerdicts(t *testing.T) {
	src := []byte(guardedTwo)
	v := &verdictOf{equivRead: true, equiv: parseEquivalents("g.go:Check: n > 100: see g.go:1")}
	for _, vd := range []verdict{hung, unread, caughtByPanic, verdict("SURVIVED ")} {
		if v.equivalent("g.go", ".", "g.go", src, entry{Line: 10, Verdict: vd, Cond: "n > 100"}) {
			t.Errorf("verdict %q exempted", vd)
		}
	}
	if s := v.equivalentStale(); len(s) == 0 {
		t.Error("an unclaimed declaration was consumed by a non-survivor")
	}
	if v.equivalent("h.go", ".", "g.go", src, entry{Line: 10, Verdict: survived, Cond: "n > 100"}) {
		t.Error("another file exempted")
	}
}

// git-interpret-trailers semantics end to end.
func TestReview69TrailerParsing(t *testing.T) {
	survivor := []entry{{Line: 10, Verdict: survived, Cond: "n > 100"}}
	tests := []struct {
		name string
		msg  []string
		code int
	}{
		{"lower-case key", []string{"declare", "mutant-equivalent: g.go:Check: n > 100: see g.go:1"}, 0},
		{"folded proof", []string{"declare", "Mutant-Equivalent: g.go:Check: n > 100: the caller clamps,\n see g.go:40-44"}, 0},
		{"not the last paragraph", []string{"declare", "Mutant-Equivalent: g.go:Check: n > 100: see g.go:1", "closing words here."}, 2},
		{"descending range only", []string{"declare", "Mutant-Equivalent: g.go:Check: n > 100: see g.go:44-40"}, 2},
		{"bare number only", []string{"declare", "Mutant-Equivalent: g.go:Check: n > 100: see line 40"}, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(recordsEnv, t.TempDir())
			work := newPushRepo(t)
			panicRecord(t, work, survivor)
			args := []string{"commit", "--allow-empty"}
			for _, m := range tc.msg {
				args = append(args, "-m", m)
			}
			gitIn(t, work, args...)
			code, msg, why := hookOn(t, work, "gitpush")
			if code != tc.code {
				t.Errorf("exit %d, want %d:\n%s\n%s", code, tc.code, msg, why)
			}
		})
	}
}

// A declaration when the push has no survivor is not read (spec: lazy).
func TestReview69NoSurvivorNoRead(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, []entry{{Line: 10, Verdict: caughtByPanic, Cond: "n > 100"}})
	gitIn(t, work, "commit", "--allow-empty", "-m", "x", "-m", "Mutant-Equivalent: g.go:Check: n > 7: see g.go:1")
	if code, msg, why := hookOn(t, work, "gitpush"); code != 0 {
		t.Errorf("exit %d:\n%s\n%s", code, msg, why)
	}
}

// Package-level guard (in a func literal of a var) is declarable as "(package level)".
func TestReview69PackageLevel(t *testing.T) {
	src := "package g\n\nvar F = func(n int) int {\n\tif n > 100 {\n\t\treturn 1\n\t}\n\treturn 0\n}\n"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "g.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	v := &verdictOf{equivRead: true, equiv: parseEquivalents("g.go:" + packageLevel + ": n > 100: see g.go:4")}
	if !v.equivalent("g.go", dir, "g.go", []byte(src), entry{Line: 4, Verdict: survived, Cond: "n > 100"}) {
		t.Errorf("package-level survivor not exempted; note=%q", v.equivNote)
	}
}
