package main

import (
	"slices"
	"testing"
)

// The round-3 correctness probes of #57, asserted.

// A re-sweep after a deletion replaces nothing: the deleted guard is refused
// whichever of the two `err != nil` guards it was.
func TestAReSweepAfterADeletionExcusesNothing(t *testing.T) {
	const runKeepFirst = "package g\n\nimport \"errors\"\n\nfunc Run(f, g func() error) error {\n\terr := f()\n\tif err != nil {\n\t\treturn errors.New(\"f failed\")\n\t}\n\t_ = g()\n\treturn nil\n}\n"
	for name, after := range map[string]string{"first": rdRunLess, "second": runKeepFirst} {
		work := rdRepo(t)
		putFile(t, work, "n.go", rdRun)
		sweepFile(t, work, "n.go", rdRun)
		commitAllFiles(t, work, "guarded")
		putFile(t, work, "n.go", after)
		commitAllFiles(t, work, "one guard deleted")
		if got := removedOf(judged(t, work)); len(got) != 1 {
			t.Fatalf("%s: control: removed %q, want one", name, got)
		}
		sweepFile(t, work, "n.go", after)
		if got := removedOf(judged(t, work)); len(got) != 1 {
			t.Errorf("%s: LAUNDERED: after a re-sweep the deleted guard is excused: removed %q", name, got)
		}
	}
}

// Strengthenings that neuter the guard are refused; a real one passes.
func TestStrengtheningsThatNeuterTheGuardAreRefused(t *testing.T) {
	head := func(cond string) string {
		return "package g\n\nimport \"errors\"\n\nfunc One(with *int, p []byte) error {\n\tif " + cond + " {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n\nvar ok = true\n"
	}
	for cond, want := range map[string]int{
		"with == nil && with != nil":    1,
		"with == nil && !(with == nil)": 1,
		"with == nil && false":          1,
		"with == nil && len(p) < 0":     1,
		"(with == nil) && (ok)":         0,
		"with == nil && ok":             0,
	} {
		if got := removedOf(guardsRemoved(t, head("with == nil"), head(cond))); len(got) != want {
			t.Errorf("%s: removed %q, want %d", cond, got, want)
		}
	}
}

// Entries `a` and `a && b`; HEAD holds `a && b && c` before `a && c`. A greedy match
// gives `a` the first guard and strands `a && b`; the maximum matching keeps both.
func TestAMaximumMatchingKeepsEveryEntryThatAnAssignmentKeeps(t *testing.T) {
	before := "package g\n\nfunc G(a, b, c bool, e1, e2 error) error {\n\tif a {\n\t\treturn e1\n\t}\n\tif a && b {\n\t\treturn e2\n\t}\n\treturn nil\n}\n"
	after := "package g\n\nfunc G(a, b, c bool, e1, e2 error) error {\n\tif a && b && c {\n\t\treturn e2\n\t}\n\tif a && c {\n\t\treturn e1\n\t}\n\treturn nil\n}\n"
	if got := removedOf(guardsRemoved(t, before, after)); len(got) != 0 {
		t.Errorf("a valid assignment was refused: %q", got)
	}
}

func TestHoldSweptMatchesMaximally(t *testing.T) {
	r := func(c string) ref { return ref{cond: c, body: "{ return e ; }", swept: true} }
	held, left := holdSwept([]ref{r("a"), r("a && b")}, []ref{r("a && b && c"), r("a && c")}, nil)
	if !slices.Equal(held, []bool{true, true}) || len(left) != 0 {
		t.Errorf("held %v left %v", held, left)
	}
	// Three entries, two guards that hold: one entry is left, and the guard no entry
	// wants stays.
	held, left = holdSwept([]ref{r("a"), r("a"), r("a")}, []ref{r("a"), r("z"), r("a")}, nil)
	if !slices.Equal(held, []bool{true, true, false}) || len(left) != 1 || left[0].cond != "z" {
		t.Errorf("held %v left %v", held, left)
	}
	// A base refusal is never held by the ledger rule.
	if held, _ := holdSwept([]ref{{cond: "a"}}, []ref{r("a")}, nil); held[0] {
		t.Error("a base refusal was held by the ledger rule")
	}
}

func TestBareZeroReturnReadsEveryZeroSpelling(t *testing.T) {
	for body, want := range map[string]bool{
		"{ return error ( nil ) ; }":              true,
		"{ return nil , nil ; }":                  true,
		"{ return T { } ; }":                      true,
		"{ return [ ] int { } , 0.0 ; }":          true,
		"{ return ( nil ) ; }":                    true,
		"{ return int ( 0 ) ; }":                  true,
		"{ return ( * T ) ( nil ) ; }":            true,
		"{ return 0x0 , 0i , '\\x00' ; }":         true,
		"{ return \"\" , \"\" ; }":                true,
		"{ return ; }":                            true,
		"{ return struct { } { } ; }":             true,
		"{ return interface { } ( nil ) ; }":      true,
		"{ return map [ string ] int ( nil ) ; }": true,
		"{ return ( chan int ) ( nil ) ; }":       true,
		"{ return T { 1 } ; }":                    false,
		"{ return wrap ( nil ) ; }":               false,
		"{ return error ( err ) ; }":              false,
		"{ return & T { } ; }":                    false,
		"{ return 1 ; }":                          false,
		"{ return \"x\" ; }":                      false,
		"{ return 1 2 ; }":                        false,
		"{ return nil ; } junk":                   false,
		"{ return nil ; return nil ; }":           false,
		"{ return func ( ) { } ( nil ) ; }":       false,
		"{ return 1e999 ; }":                      false,
	} {
		if got := bareZeroReturn(body); got != want {
			t.Errorf("bareZeroReturn(%q) = %v, want %v", body, got, want)
		}
	}
}

func TestDeadCondReadsWhatNoInputSatisfies(t *testing.T) {
	for cond, want := range map[string]bool{
		"x && false":               true,
		"x && !x":                  true,
		"!x && x":                  true,
		"x && !(x)":                true,
		"a == b && a != b":         true,
		"a < b && a >= b":          true,
		"a > b && a <= b":          true,
		"a == 1 && a == 2":         true,
		"a == \"x\" && a == \"y\"": true,
		"x < x":                    true,
		"x > x":                    true,
		"len(p) < 0":               true,
		"cap(p) < 0":               true,
		"a == 1 && a == 1":         false,
		"a == 1 && a == \"y\"":     false,
		"a == b && a == c":         false,
		"a == b && c != b":         false,
		"a == b && a != c":         false,
		"x <= x":                   false,
		"len(p) < 1":               false,
		"len(p) > 0":               false,
		"f(p) < 0":                 false,
		"p.n < 0":                  false,
		"x && y":                   false,
		"x ||":                     false,
		"x && !x &&":               false,
		"(x) && (!y)":              false,
		"x || !x":                  false,
	} {
		if got := deadCond(cond); got != want {
			t.Errorf("deadCond(%q) = %v, want %v", cond, got, want)
		}
	}
}

// A guard that stays a bare zero return is not neutered by staying so.
func TestNeuteredNeedsTheEntryToHaveRefused(t *testing.T) {
	zero := ref{cond: "a", body: "{ return nil ; }"}
	real := ref{cond: "a", body: "{ return err ; }"}
	none := map[string]bool{}
	if !neutered(zero, real, none) || neutered(zero, zero, none) || neutered(real, real, none) {
		t.Error("the zero-return rule")
	}
}
