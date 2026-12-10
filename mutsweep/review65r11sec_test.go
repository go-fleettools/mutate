package main

import (
	"testing"
)

// Round-11 security review, of #65 at 5da2cac4: probes of spare, the copies of
// the base a removal spares in its own function, counted removal by removal.

const (
	// r11Base is a base function with TWO guards, of two conditions and two bodies.
	r11Base = "package g\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n)\n\nfunc O(with *int, n int) error {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\tif n > 100 {\n\t\treturn fmt.Errorf(\"big %d\", n)\n\t}\n\treturn nil\n}\n"
	// r11Tight tightens both, each body kept.
	r11Tight = "package g\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n)\n\nfunc O(with *int, n int) error {\n\tif with == nil || *with < 0 {\n\t\treturn errors.New(\"nil\")\n\t}\n\tif n > 100 || n < -100 {\n\t\treturn fmt.Errorf(\"big %d\", n)\n\t}\n\treturn nil\n}\n"
	// r11One is O with ONE guard: the condition of the second tightened guard and
	// the body of the first. O calls Zed, which holds the base's two guards.
	r11One = "package g\n\nimport \"errors\"\n\nfunc O(with *int, n int) error {\n\tif n > 100 || n < -100 {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn Zed(with, n)\n}\n"
	// r11OneAlone is r11One without the call.
	r11OneAlone = "package g\n\nimport \"errors\"\n\nfunc O(with *int, n int) error {\n\tif n > 100 || n < -100 {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n"
	// r11Zed is the base's two guards, as the base wrote them, in a new function.
	r11Zed = "package g\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n)\n\nfunc Zed(with *int, n int) error {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\tif n > 100 {\n\t\treturn fmt.Errorf(\"big %d\", n)\n\t}\n\treturn nil\n}\n"
	// r11NoCall is O with no guard, calling Zed.
	r11NoCall = "package g\n\nfunc O(with *int, n int) error {\n\treturn Zed(with, n)\n}\n"
)

// r11Start: the branch tightens BOTH guards of the base's O, swept. Both are held.
func r11Start(t *testing.T) string {
	t.Helper()
	work := removalRepo(t, map[string]string{"o.go": r11Base}, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
	ciPut(t, work, "o.go", r11Tight)
	ciSweep(t, work, "o.go", r11Tight)
	ciCommit(t, work, "o.go", r11Tight)
	ciWant(t, judged(t, work))
	return work
}

func r11Judged(t *testing.T, work string) verdictOf {
	t.Helper()
	v := judged(t, work)
	t.Logf("removed %q unread %q failed %q refused %q", removedOf(v), v.unread, v.failed, v.refused)
	return v
}

// F8. The next commit moves the base's two guards, as the base wrote them, to a
// new function Zed that O calls (the base check reads them as kept by a callee),
// and leaves in O ONE guard, swept clean, that shares its condition with one
// tightened guard and its body with the other. Two swept refusals are gone, `*with
// < 0` is asked nowhere, one guard stands for them: one must be refused. The one
// copy of O spares one copy of the base in the count of EACH removal.
func TestR11OneCopySparesTwoBaseGuardsOnePerRemoval(t *testing.T) {
	work := r11Start(t)
	ciPut(t, work, "z.go", r11Zed)
	ciClean(t, "z.go", r11Zed)
	ciClean(t, "o.go", r11One)
	ciCommit(t, work, "o.go", r11One)
	if v := r11Judged(t, work); len(v.removed) == 0 {
		t.Errorf("two tightened guards gone, the base's two moved, one guard written: nothing refused")
	}
}

// Control: the same without the guard left in O. Both are refused.
func TestR11ControlBothTightenedGuardsRevertedIntoACallee(t *testing.T) {
	work := r11Start(t)
	ciPut(t, work, "z.go", r11Zed)
	ciClean(t, "z.go", r11Zed)
	ciClean(t, "o.go", r11NoCall)
	ciCommit(t, work, "o.go", r11NoCall)
	if v := r11Judged(t, work); len(v.removed) != 2 {
		t.Errorf("removed %q, want both", removedOf(v))
	}
}

// Control: the one guard in O and the base's guards nowhere.
func TestR11ControlTheOneGuardAlone(t *testing.T) {
	work := r11Start(t)
	ciClean(t, "o.go", r11OneAlone)
	ciCommit(t, work, "o.go", r11OneAlone)
	if v := r11Judged(t, work); len(v.removed) == 0 {
		t.Errorf("two tightened guards gone, one guard written: nothing refused")
	}
}
