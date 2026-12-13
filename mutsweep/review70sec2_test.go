package main

import (
	"strings"
	"testing"
	"time"
)

// Security re-review (round 2) of #70 at 516bda0: witnesses, ported.

// A call spelled x.get() is a call of a METHOD named get: a function get nothing
// calls, holding the guard, does not answer for the function that lost it.
func TestReview70R2ADeadFunctionNamedAsAMethodCalledDoesNotAnswer(t *testing.T) {
	head := "package g\n\nconst rndrRetries = 10\n\ntype src struct{}\n\nfunc (src) get() (uint64, bool) { return 0, true }\n\n" +
		"func rndrWord() uint64 {\n\tv, _ := src{}.get()\n\treturn v\n}\n\n" +
		"func get(read func() (uint64, bool)) uint64 {\n\tfor i := 0; i < rndrRetries; i++ {\n\t\tif val, ok := read(); ok {\n\t\t\treturn val\n\t\t}\n\t}\n\tpanic(\"halting\")\n}\n"
	fns, err := funcsOf(".", "rng.go", []byte(head))
	if err != nil || len(fns["get"].refs) != 1 {
		t.Fatalf("funcsOf: %v", err)
	}
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": rngInline})
	ciSweep(t, work, "rng.go", rngInline)
	ciClean(t, "rng.go", rngInline)
	ciCommit(t, work, "rng.go", head)
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 2 || !strings.Contains(why, "refusal removed  rng.go:rndrWord  if ok") {
		t.Fatalf("before any sweep: exit %d:\n%s", code, why)
	}
	if err := storeRecord(record{SHA256: contentKey([]byte(head)), File: "rng.go", Lines: []int{fns["get"].refs[0].line}, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	code, _, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 2 || !strings.Contains(why, "refusal removed") {
		t.Errorf("a sweep of a function nothing calls let the push through (exit %d):\n%s", code, why)
	}
}

// The words shq leaves bare: a leading - is an option of cd, a leading = is zsh's
// command-path expansion.
func TestReview70R2ShqLeavesNoWordAShellReads(t *testing.T) {
	for _, s := range []string{"-P", "=ls", "a b", "a;b", "$(x)", "it's", "", "~root", "a\nb"} {
		if q := shq(s); q == s {
			t.Errorf("shq(%q) is left bare", s)
		}
	}
}

// headNames: the first name, and the names follow gave it up for, where the head
// holds them; none for a function the head lost.
func TestHeadNamesTranslatesAFunctionToTheNamesTheHeadHolds(t *testing.T) {
	g := &callGraph{fns: map[string]*fnRefusals{"f.go\x00B": {}, "f.go\x00C": {}, "f.go\x00A": {}}}
	moves := [][2]string{{"f.go\x00B", "f.go\x00A"}, {"f.go\x00C", "f.go\x00A"}, {"f.go\x00Z", "f.go\x00Y"}}
	if got := headNames(g, moves, "f.go\x00A"); len(got) != 3 || got[0] != "f.go\x00A" || got[1] != "f.go\x00B" || got[2] != "f.go\x00C" {
		t.Errorf("headNames(A) = %q", got)
	}
	if got := headNames(g, moves, "f.go\x00Y"); len(got) != 0 {
		t.Errorf("headNames(Y) = %q, the head holds no Z and no Y", got)
	}
}
