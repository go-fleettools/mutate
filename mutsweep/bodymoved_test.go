package main

import "testing"

// A kept guard whose body the head rewrote while another refusal took the base's
// body: a condition of the base's text may sit in the kept guard with a body the base
// never had, and the counts of conditions by text tie. The gate must still be held
// by an assertion (keptGuardHeld compares whole statements, not conditions alone).
const (
	mvIfBase = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\tb++\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	// The base's statement went to the other refusal; the kept guard holds a gate of the same text.
	mvIfMoved = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\ta = 1\n\t\t}\n\t}\n\tif 0 > a {\n\t\tif b > 0 {\n\t\t\tb++\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	// The same, with another text for the gate.
	mvIfMovedNew = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 1 {\n\t\t\ta = 1\n\t\t}\n\t}\n\tif 0 > a {\n\t\tif b > 0 {\n\t\t\tb++\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	// The kept guard still holds the base's statement, as it was.
	mvIfStays = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tif b > 0 {\n\t\t\tb++\n\t\t}\n\t}\n\tif 0 > a {\n\t\tif b > 0 {\n\t\t\tb++\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"

	mvClauseBase  = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\treturn 2\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	mvClauseMoved = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\ta = 1\n\t\t}\n\t}\n\tif 0 > a {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\treturn 2\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
	mvClauseStays = "package g\n\nfunc F(a, b int) int {\n\tif a < 0 {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\treturn 2\n\t\t}\n\t}\n\tif 0 > a {\n\t\tswitch {\n\t\tcase b > 0:\n\t\t\treturn 2\n\t\t}\n\t\treturn b\n\t}\n\treturn 0\n}\n"
)

func TestAGateOfTheBasesTextInAKeptGuardIsHeldWhenTheBasesStatementMovedAway(t *testing.T) {
	for _, tc := range []struct {
		name, base, head string
		panicLine        int // the gate line left caught by PANIC; 0: none
		lines            []int
		dropped          bool
	}{
		{"if form, gate unheld", mvIfBase, mvIfMoved, 5, []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13}, false},
		{"if form, gate never asked about", mvIfBase, mvIfMoved, 0, []int{4, 9, 10}, false},
		{"if form, gate held", mvIfBase, mvIfMoved, 0, []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13}, true},
		{"clause form, gate unheld", mvClauseBase, mvClauseMoved, 6, []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14}, false},
		{"clause form, gate never asked about", mvClauseBase, mvClauseMoved, 0, []int{4, 10}, false},
		{"if form, another text, unheld", mvIfBase, mvIfMovedNew, 5, []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13}, false},
		{"if form, base statement stays", mvIfBase, mvIfStays, 5, []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13}, true},
		{"clause form, base statement stays", mvClauseBase, mvClauseStays, 6, []int{4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			var needed []entry
			if tc.panicLine != 0 {
				needed = append(needed, entry{Line: tc.panicLine, Verdict: caughtByPanic})
			}
			beSweep(t, tc.head, tc.lines, needed...)
			v := judged(t, work)
			if got := len(v.removed) == 0; got != tc.dropped {
				t.Errorf("removal dropped = %v, want %v: %+v", got, tc.dropped, v)
			}
		})
	}
}
