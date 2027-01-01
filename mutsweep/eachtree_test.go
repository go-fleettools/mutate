package main

import "testing"

// One refusal that successive trees of a push held in different functions, and that
// the head holds once, in a function all of them call. No tree held two copies, so
// nothing is lost; two copies ONE tree held are two refusals, and one answers one.

func eachTreeSrc(inA, inB, inC, inCheck bool) string {
	guard := func(on bool) string {
		if on {
			return "\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n"
		}
		return ""
	}
	return "package g\n\nimport \"errors\"\n\nvar _ = errors.New\n\n" +
		"func check(x int) error {\n" + guard(inCheck) + "\treturn nil\n}\n\n" +
		"func A(x int) error {\n" + guard(inA) + "\treturn check(x)\n}\n\n" +
		"func B(x int) error {\n" + guard(inB) + "\treturn check(x)\n}\n\n" +
		"func C(x int) error {\n" + guard(inC) + "\treturn nil\n}\n"
}

func TestACopyThatAnswersEachTreeAloneAnswersThemAll(t *testing.T) {
	a := eachTreeSrc(true, false, false, false)
	b := eachTreeSrc(false, true, false, false)
	c := eachTreeSrc(false, false, true, false)
	both := eachTreeSrc(true, true, false, false)
	head := eachTreeSrc(false, false, false, true)
	for _, tc := range []struct {
		name  string
		forms []string // what the trees before the head held, in order
		bare  bool     // the head is not swept
		lost  int
	}{
		{"held by one function then another", []string{a, b}, false, 0},
		{"held by both at once", []string{both}, false, 1},
		{"held by both at once, after one alone", []string{a, both}, false, 1},
		{"held by both at once, before one alone", []string{both, b}, false, 1},
		{"one of them never calls the helper", []string{a, c}, false, 1},
		{"the head is not swept", []string{a, b}, true, 2},
	} {
		for _, amend := range []bool{true, false} {
			name := tc.name + ", committed"
			if amend {
				name = tc.name + ", amended"
			}
			t.Run(name, func(t *testing.T) {
				t.Setenv(recordsEnv, t.TempDir())
				work := removalRepo(t, map[string]string{"n.go": eachTreeSrc(false, false, false, false)}, map[string]string{"h.go": "package g\n"})
				for i, form := range append(tc.forms[:len(tc.forms):len(tc.forms)], head) {
					ciPut(t, work, "n.go", form)
					if form != head || !tc.bare {
						ciSweep(t, work, "n.go", form)
						ciClean(t, "n.go", form)
					}
					gitIn(t, work, "add", "-A")
					if amend && i > 0 {
						gitIn(t, work, "commit", "-q", "--amend", "-m", "edit n.go")
					} else {
						gitIn(t, work, "commit", "-q", "-m", "edit n.go")
					}
				}
				v := judged(t, work)
				if len(v.removed) != tc.lost || len(v.unread) != 0 || len(v.failed) != 0 {
					t.Errorf("removed %q, want %d (unread %q failed %q)", removedOf(v), tc.lost, v.unread, v.failed)
				}
			})
		}
	}
}

// Each condition is judged by itself: one that is gone for good keeps its own refusal
// and gives none to another that every tree finds in the head.
func TestAConditionThatIsGoneRefusesOnlyItself(t *testing.T) {
	const upper = "\nfunc D(x int) error {\n\tif x > 9 {\n\t\treturn errors.New(\"big\")\n\t}\n\treturn nil\n}\n"
	const none = "\nfunc D(x int) error {\n\treturn nil\n}\n"
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"n.go": eachTreeSrc(false, false, false, false) + none}, map[string]string{"h.go": "package g\n"})
	for _, form := range []string{
		eachTreeSrc(true, false, false, false) + upper,
		eachTreeSrc(false, true, false, false) + upper,
		eachTreeSrc(false, false, false, true) + none,
	} {
		ciPut(t, work, "n.go", form)
		ciSweep(t, work, "n.go", form)
		ciClean(t, "n.go", form)
		gitIn(t, work, "add", "-A")
		gitIn(t, work, "commit", "-q", "-m", "edit n.go")
	}
	v := judged(t, work)
	if len(v.removed) != 1 || v.removed[0].cond != "x > 9" || len(v.unread) != 0 || len(v.failed) != 0 {
		t.Errorf("removed %q, want the one of x > 9 (unread %q failed %q)", removedOf(v), v.unread, v.failed)
	}
}
