package main

import (
	"slices"
	"strings"
	"testing"
)

// The tenth review, of #65 (F7): two swept guards are taken out (O's tightened
// one, Two's), ONE guard is written (A) and the base's guard of O is moved to a
// new function (Zed). One of the two removals has no answer, wherever the two
// new files sort among those of the push: the verdict is a matter of what the
// head holds, never of the names it holds it under.
func TestR10TheVerdictDoesNotHangOnTheFileNames(t *testing.T) {
	const tightened, two = "o.go:O  if with == nil || *with < 0", "m.go:Two  if x < 0"
	var first []string
	for i, names := range [][2]string{
		{"a.go", "z.go"}, // the gain before o.go and m.go, the base's guard after
		{"z.go", "a.go"}, // the gain after, the base's guard before
		{"a.go", "b.go"}, // both before
		{"y.go", "z.go"}, // both after
		{"b.go", "a.go"}, // both before, the base's guard first
		{"z.go", "y.go"}, // both after, the base's guard first
	} {
		work := r10Start(t)
		ciPut(t, work, names[0], r10A)
		ciClean(t, names[0], r10A)
		ciPut(t, work, names[1], r10Zed)
		ciClean(t, names[1], r10Zed)
		ciPut(t, work, "m.go", gainsNegNone)
		ciCommit(t, work, "o.go", r8Bare)
		got := slices.Sorted(slices.Values(r7Log(t, work)))
		if slices.Contains(got, tightened) == slices.Contains(got, two) {
			t.Errorf("the gain in %s, the base's guard in %s: removed %q, want one of the two swept guards and one only", names[0], names[1], got)
		}
		if i == 0 {
			first = got
		} else if !slices.Equal(got, first) {
			t.Errorf("the gain in %s, the base's guard in %s: removed %q, and %q under the first names", names[0], names[1], got, first)
		}
	}
}

// The same by a rename, which the base check follows, so the ledger alone can
// refuse: the gain before the base's file, then after it.
func TestR10TheVerdictOfARenameDoesNotHangOnTheFileNames(t *testing.T) {
	var first []string
	for i, name := range []string{"a.go", "z.go", "n2.go"} {
		work := r10Start(t)
		ciPut(t, work, name, r10A)
		ciClean(t, name, r10A)
		ciPut(t, work, "m.go", gainsNegNone)
		ciClean(t, "o.go", r6Renamed)
		ciCommit(t, work, "o.go", r6Renamed)
		got := slices.Sorted(slices.Values(r7Log(t, work)))
		if len(got) != 1 {
			t.Errorf("the gain in %s: removed %q, want one of the two swept guards", name, got)
		}
		if i == 0 {
			first = got
		} else if !slices.Equal(got, first) {
			t.Errorf("the gain in %s: removed %q, and %q under the first name", name, got, first)
		}
	}
}

// r10U is a new function whose guard has neither the condition nor the body of
// any guard of these pushes: it answers nothing and pays nothing.
const r10U = "package g\n\nfunc U(y int) int {\n\tif y > 9 {\n\t\treturn 9\n\t}\n\treturn y\n}\n"

// Two swept guards are taken out with the base's guard of O, and two guards of
// their kind are written (A, A2): one pays the base's loss, one answers, one
// removal is named. A swept guard of another kind (U) written beside them is no
// copy of the base's guard: it does not pay its loss, wherever its file sorts.
func TestR10AGuardOfAnotherKindDoesNotPayTheBaseLoss(t *testing.T) {
	const tightened, two = "o.go:O  if with == nil || *with < 0", "m.go:Two  if x < 0"
	a2 := strings.ReplaceAll(r10A, "func A(", "func A2(")
	for _, other := range []string{"", "0.go", "u.go"} {
		work := r10Start(t)
		ciPut(t, work, "a.go", r10A)
		ciClean(t, "a.go", r10A)
		ciPut(t, work, "b.go", a2)
		ciClean(t, "b.go", a2)
		if other != "" {
			ciPut(t, work, other, r10U)
			ciClean(t, other, r10U)
		}
		ciPut(t, work, "m.go", gainsNegNone)
		ciCommit(t, work, "o.go", r8Bare)
		if got := r7Log(t, work); slices.Contains(got, tightened) == slices.Contains(got, two) {
			t.Errorf("a guard of another kind in %q: removed %q, want one of the two swept guards and one only", other, got)
		}
	}
}

// A base guard the head holds MORE copies of is no loss of the base: the
// tightened guard of O is replaced by the base's own, written twice, unswept,
// and its removal is named as it is with one copy.
func TestR10ABaseGuardWrittenTwiceIsNoLoss(t *testing.T) {
	const guard = "\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n"
	twice := strings.Replace(r5Base, guard, guard+guard, 1)
	work := r8Start(t)
	ciCommit(t, work, "o.go", twice)
	if got := r7Log(t, work); !slices.Equal(got, []string{"o.go:O  if with == nil || *with < 0"}) {
		t.Errorf("removed %q, want the tightened guard of O alone", got)
	}
}
