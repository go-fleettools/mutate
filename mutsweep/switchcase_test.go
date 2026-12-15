package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// #90: a `case` or `default` clause that returns a refusal is a guard, keyed like the
// `if` it can be rewritten from, swept like it, and moved to without a removal.

const switchBase = `package g

import "errors"

var errBad = errors.New("bad")
var errOther = errors.New("other")

func Check(c byte) error {
	if c < 'a' {
		return errBad
	}
	return nil
}
`

func switchHead(clause string) string {
	return `package g

import "errors"

var errBad = errors.New("bad")
var errOther = errors.New("other")

func Check(c byte) error {
	switch {
` + clause + `	}
	return nil
}
`
}

func TestAnIfMovedIntoACaseWithTheSameRefusalIsNotRemoved(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": switchBase},
		map[string]string{"g.go": switchHead("\tcase c < 'a':\n\t\treturn errBad\n")})
	if got := removedOf(judged(t, work)); len(got) != 0 {
		t.Fatalf("a refusal moved from an if to a case was reported: %v", got)
	}
}

func TestAnIfMovedIntoACaseWhoseRefusalChangedIsStillReported(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": switchBase},
		map[string]string{"g.go": switchHead("\tcase c < 'a':\n\t\treturn errOther\n")})
	got := removedOf(judged(t, work))
	if len(got) != 1 || !strings.Contains(got[0], "if c < 'a'") || !strings.Contains(got[0], "returned value or error changed") {
		t.Fatalf("a case that returns another value was not reported as changed: %v", got)
	}
}

func TestADeletedCaseClauseThatRefusedIsReportedAsRemoved(t *testing.T) {
	const withCase = `package g

import "errors"

var errBad = errors.New("bad")

func Check(c byte) error {
	switch {
	case c < 'a':
		return errBad
	}
	return nil
}
`
	const without = `package g

func Check(c byte) error {
	return nil
}
`
	work := removalRepo(t, map[string]string{"g.go": withCase}, map[string]string{"g.go": without})
	got := removedOf(judged(t, work))
	if len(got) != 1 || !strings.Contains(got[0], "g.go:Check  if c < 'a'") {
		t.Fatalf("a deleted refusing case was not reported: %v", got)
	}
}

func TestTwoIfsMergedIntoOneCaseOfTwoValuesAreNotRemoved(t *testing.T) {
	const two = `package g

import "errors"

var errBad = errors.New("bad")

func Check(c byte) error {
	if c < 'a' {
		return errBad
	}
	if c > 'z' {
		return errBad
	}
	return nil
}
`
	const merged = `package g

import "errors"

var errBad = errors.New("bad")

func Check(c byte) error {
	switch {
	case c < 'a', c > 'z':
		return errBad
	}
	return nil
}
`
	work := removalRepo(t, map[string]string{"g.go": two}, map[string]string{"g.go": merged})
	if got := removedOf(judged(t, work)); len(got) != 0 {
		t.Fatalf("two ifs merged into one case were reported: %v", got)
	}
}

const switchShapes = `package x

import "errors"

var errBad = errors.New("bad")

func F(c byte, n int) error {
	switch {
	case c < 'a':
		return errBad
	case c > 'z', c == '_':
		return errBad
	case c == '0':
		n++
	case c == '1':
	case c == '2':
		n++
		n++
		n++
		return nil
	}
	switch n {
	case 1:
		return errBad
	default:
		return errBad
	}
}

func G(n int) error {
	switch {
	default:
		return errBad
	}
}

func H(v any) error {
	switch v.(type) {
	case int:
		return errBad
	}
	return nil
}
`

func TestTheRefusingClausesOfASwitchAreGuardsKeyedLikeTheirIf(t *testing.T) {
	gs, err := guardsIn("x", "x.go", []byte(switchShapes), false)
	if err != nil {
		t.Fatal(err)
	}
	var conds []string
	for _, g := range gs {
		conds = append(conds, g.cond)
	}
	want := []string{"c < 'a'", "c > 'z' || c == '_'", "n == 1", "!(n == 1)", "true"}
	if !slices.Equal(conds, want) {
		t.Fatalf("conditions %q, want %q", conds, want)
	}
	if !strings.Contains(gs[0].altTo, "!(c < 'a')") || gs[0].altFrom == "" {
		t.Errorf("a tagless clause of one value has no negation: %q -> %q", gs[0].altFrom, gs[0].altTo)
	}
	for _, i := range []int{1, 2, 3, 4} {
		if gs[i].altFrom != "" {
			t.Errorf("guard %q has a negation (%q); only a tagless clause of one value can", gs[i].cond, gs[i].altTo)
		}
	}
	if !strings.Contains(gs[0].from, "case c < 'a':") || !strings.HasPrefix(gs[0].to, gs[0].from[:strings.Index(gs[0].from, "case")]) {
		t.Errorf("the mutation does not delete the clause: %q", gs[0].from)
	}
}

func TestTheComparisonsOfACaseAreMovedInBoundaryMode(t *testing.T) {
	gs, err := guardsIn("x", "x.go", []byte(switchShapes), true)
	if err != nil {
		t.Fatal(err)
	}
	var lt, def bool
	for _, g := range gs {
		lt = lt || strings.HasPrefix(g.cond, "c < 'a'  [")
		def = def || strings.HasPrefix(g.cond, "true") || strings.HasPrefix(g.cond, "!(")
	}
	if !lt || def {
		t.Fatalf("boundary guards of a case: comparison found %v, default mutated %v", lt, def)
	}
}

func TestACaseGuardAndADefaultGuardAreSweptAndCaught(t *testing.T) {
	mutateBin := buildMutate(t)
	for _, tt := range []struct{ name, source, test string }{
		{"a case", `package x

import "errors"

var errNegative = errors.New("negative")

func Check(n int) error {
	switch {
	case n < 0:
		return errNegative
	}
	return nil
}
`, `package x

import "testing"

func TestRefuses(t *testing.T) {
	if Check(-1) == nil {
		t.Fatal("a negative was accepted")
	}
}
`},
		{"a default", `package x

import "errors"

var errUnknown = errors.New("unknown")

func Kind(s string) (int, error) {
	n := 0
	switch s {
	case "a":
		n = 1
	default:
		return 0, errUnknown
	}
	return n, nil
}
`, `package x

import "testing"

func TestRefuses(t *testing.T) {
	if _, err := Kind("zz"); err == nil {
		t.Fatal("an unknown kind was accepted")
	}
}
`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
			write(t, dir, "x.go", tt.source)
			write(t, dir, "x_test.go", tt.test)
			guards, _, err := collect(config{dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			if len(guards) != 1 {
				t.Fatalf("expected one guard, found %d", len(guards))
			}
			got := one(config{dir: dir, timeout: 2 * time.Minute, mutate: mutateBin}, guards[0],
				[]string{"go", "test", "-count", "1", "./..."})
			if got.verdict != caught {
				t.Fatalf("verdict %q (%s), want %q", got.verdict, got.note, caught)
			}
		})
	}
}
