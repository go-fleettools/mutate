package main

import (
	"slices"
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
