package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// go-fleettools/mutate#119 (review of 3554c83, R1 and R3): a base refusal is
// answered by a head guard of ANOTHER condition only when old => new is proven
// mechanically (implication.go). Anything else is a removal, whatever the body.

func TestImpliesProvesOnlyWhatItCanProve(t *testing.T) {
	for _, tc := range []struct {
		old, new string
		want     bool
	}{
		// Identical text.
		{"err != nil", "err != nil", true},
		{"f(x) > 0", "f(x) > 0", true},
		// Interval inclusion on the same operand.
		{"n < 0", "n < 1", true},
		{"n < 1", "n < 0", false},
		{"a < 0", "a <= 0", true},
		{"a <= 0", "a < 0", false},
		{"x == 3", "x >= 0", true},
		{"x == 3", "x != 4", true},
		{"x == 3", "x != 3", false},
		{"x != 3", "x != 3", true},
		{"x != 3", "x != 4", false},
		{"x > 5", "x != 3", true},
		{"x > 5", "x != 7", false},
		{"x != 3", "x >= 0", false},
		{"0 > x", "x < 1", true},
		// The constant on the left flips every operator, not only >.
		{"0 < x", "x > -1", true},
		{"0 <= x", "x > -1", true},
		{"0 >= x", "x < 1", true},
		{"0 < x", "x < 1", false},
		{"x < -1", "x < 0", true},
		{"s.n < 0", "s.n <= 0", true},
		{"(x < 0)", "x <= 0", true},
		// Another operand, a call, another type of comparison: unproven.
		{"err != nil", "x < 0", false},
		{"x < 0", "y < 0", false},
		{"x < 0", "x < y", false},
		{"f() < 0", "f() <= 0", false},
		{"x < 1.5", "x < 2.5", false},
		{"x < -9223372036854775808", "x < 0", false},
		// True on the reals, but a constant past 2^24 is rounded on a float
		// operand (review of c45d8e8, N1): proves nothing.
		{"x > 9223372036854775807", "x > 0", false},
		{"r <= 16777215", "r < 16777216", true},
		{"r <= 16777216", "r < 16777217", false}, // float32(16777217) == 16777216
		{"r <= 16777217", "r < 16777218", false},
		{"r == 16777217", "r != 16777218", false},
		{"r <= 9007199254740992", "r < 9007199254740993", false},
		{"r >= -16777215", "r > -16777216", true},
		{"r >= -16777216", "r > -16777217", false},
		{"r >= -16777217", "r > -16777218", false},
		// ExprString drops struct field tags (N2).
		{"v.(struct{ A int `json:\"a\"` }) == w", "v.(struct{ A int `json:\"b\"` }) == w", false},
		// Only what holds on every ordered type (review of b95f2e5, F2): the
		// operand may be a float64, where 0 < r < 1 exists.
		{"r > 0", "r >= 1", false},
		{"r < 1", "r <= 0", false},
		{"r > 5", "r >= 5", true},
		{"r >= 5", "r > 5", false},
		{"r <= 4", "r < 5", true},
		{"r == 0", "r >= 0", true},
		{"r != 0", "r < 0 || r > 0", false},
		// A node ExprString abbreviates proves nothing but byte equality (F1).
		{"x == T{1}", "x == T{2}", false},
		{"x == T{1}", "x == T{1}", true},
		{"ok(func() bool { return a })", "ok(func() bool { return b })", false},
		{"ok(func() bool { return a }) && y", "ok(func() bool { return b })", false},
		{"y && x == T{1}", "y", false},
		{"x <", "x < 1", false},
		{"x < 0", "x <", false},
		// ParseExpr returns the tree it read along with the error: here a whole
		// `x < 1` with no BadExpr in it, so only the parse error refuses these.
		{"x < 1 )", "x < 2", false},
		{"x < 1", "x < 2 )", false},
		// Neither side a constant: no atom, not `b > 0` read off the left side.
		{"a < b", "b > -1", false},
		// A side that is no comparison gives no atom, never a zero one: a zero
		// atom is [0, 0], within x < 1, and two zero atoms have equal operands.
		{"ok", "x < 1", false},
		{"a + 1", "b + 1", false},
		// An operator that is no comparison gives no atom, not the point [3, 3].
		{"x + 3", "x >= 0", false},
		// Decomposition.
		{"a", "a || b", true},
		{"b", "a || b", true},
		{"c", "a || b", false},
		{"a", "a && b", false},
		{"a && b", "a", true},
		{"a && b", "b", true},
		{"a && b", "a && b", true},
		{"a || b", "a", false},
		{"a || b", "a || b || c", true},
		{"a && b", "b && a", true},
		{"x < 0 && y < 0", "x <= 0", true},
		{"x < 0", "x <= 0 || y < 0", true},
		{"x < 0 || y < 0", "x <= 0 || y <= 0", true},
		{"x < 0 || y < 0", "x <= 0", false},
	} {
		if got := implies(tc.old, tc.new); got != tc.want {
			t.Errorf("implies(%q, %q) = %v, want %v", tc.old, tc.new, got, tc.want)
		}
	}
	// A side of more than maxTerms logical nodes is not walked: unproven, though
	// true (fail closed), on either side.
	if implies(strings.Repeat("b || ", 40)+"b", "b") {
		t.Error("an old condition past the bound was proven")
	}
	if implies("b", strings.Repeat("b || ", 40)+"b") {
		t.Error("a new condition past the bound was proven")
	}
}

// Review of b76ae8b: the recursion split both sides at every level, 4× per
// level, so a || chain against a && chain of 12 terms took 3.4 s and 40 never
// ended. Each pair of terms is now decided once: 32 terms a side (63 nodes,
// exactly maxTerms, so the cap's boundary is held too) is 63² cells.
func TestImpliesIsPolynomialInTheTerms(t *testing.T) {
	var and, or []string
	for i := range 32 {
		and = append(and, fmt.Sprintf("a%d", i))
		or = append(or, fmt.Sprintf("z%d", i))
	}
	or[31] = "a31"
	if !implies(strings.Join(and, " && "), strings.Join(or, " || ")) {
		t.Error("a conjunct of old named in new's disjunction was not proven")
	}
	if implies(strings.Join(or, " || "), strings.Join(and, " && ")) {
		t.Error("a disjunction proved a conjunction")
	}
}

const (
	imLt = "package g\n\nfunc Run(x int) error {\n\tif x < 0 {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
	imLe = "package g\n\nfunc Run(x int) error {\n\tif x <= 0 {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
)

// R1, base path: the base's `err != nil` is replaced by `x < 0` of the same body.
// Not implied: reported, however the new guard is swept.
func TestABaseGuardReplacedByAnUnimpliedConditionOfTheSameBodyIsReported(t *testing.T) {
	work := removalRepo(t, map[string]string{"n.go": sbOne}, map[string]string{"n.go": sbOther})
	ciSweep(t, work, "n.go", sbOther)
	ciClean(t, "n.go", sbOther)
	v := judged(t, work)
	ciWant(t, v, "n.go:Run  if err != nil")
	if code, _, _ := hookOn(t, work, "gitpush"); code != 2 {
		t.Errorf("hook exit %d, want 2", code)
	}
}

// The twin, a STRENGTHENING: old => new is proven (x < 0 => x <= 0), so the head
// refuses wherever the base did and nothing is lost. A WEAKENING is reported.
func TestABaseGuardMadeWiderIsAnsweredAndMadeNarrowerIsReported(t *testing.T) {
	work := removalRepo(t, map[string]string{"n.go": imLt}, map[string]string{"n.go": imLe})
	ciSweep(t, work, "n.go", imLe)
	ciClean(t, "n.go", imLe)
	ciWant(t, judged(t, work))

	work = removalRepo(t, map[string]string{"n.go": imLe}, map[string]string{"n.go": imLt})
	ciSweep(t, work, "n.go", imLt)
	ciClean(t, "n.go", imLt)
	ciWant(t, judged(t, work), "n.go:Run  if x <= 0")
}

// R1: the guard stays but its body is emptied (a `println`), and an unrelated
// `if c < 0` returns the base's message. Nothing proves c < 0 follows a < 0.
func TestAKeptGuardEmptiedBesideAnUnrelatedRefusalOfTheSameMessageIsReported(t *testing.T) {
	head := "package g\n\nimport \"errors\"\n\nfunc F(a, c int, verbose bool) error {\n\tif a < 0 {\n\t\tprintln(\"a\")\n\t}\n\tif c < 0 {\n\t\treturn errors.New(\"a\")\n\t}\n\treturn nil\n}\n"
	work := beRepo(t, r119imBase, head)
	beSweep(t, head, nil)
	v := judged(t, work)
	if got := removedOf(v); !slices.Contains(got, "f.go:F  if a < 0") {
		t.Errorf("removed %q, want `if a < 0` reported", got)
	}
}

// R3: the kept guard holds an ALLOW (`if verbose { return nil }`) and an
// assertion-swept line; the unrelated `if c < 0` carries the same message.
func TestAKeptGuardHoldingAnAllowBesideASameMessageRefusalIsReported(t *testing.T) {
	head := "package g\n\nimport \"errors\"\n\nfunc F(a, c int, verbose bool) error {\n\tif a < 0 {\n\t\tif verbose {\n\t\t\treturn nil\n\t\t}\n\t}\n\tif c < 0 {\n\t\treturn errors.New(\"a\")\n\t}\n\treturn nil\n}\n"
	for name, lines := range map[string][]int{"all lines": {6, 7, 11}, "no inner": {6, 11}} {
		work := beRepo(t, r119imBase, head)
		beSweep(t, head, lines)
		if got := removedOf(judged(t, work)); !slices.Contains(got, "f.go:F  if a < 0") {
			t.Errorf("%s: removed %q, want `if a < 0` reported", name, got)
		}
	}
}

const r119imBase = "package g\n\nimport \"errors\"\n\nfunc F(a, c int, verbose bool) error {\n\tif a < 0 {\n\t\treturn errors.New(\"a\")\n\t}\n\treturn nil\n}\n"
