package main

import (
	"slices"
	"strings"
	"testing"
)

// The function K that holds the guard now is new: it is F renamed only where the head
// declares F nowhere else, or every such declaration calls K.
func TestAFunctionTheHeadStillDeclaresWasNotRenamed(t *testing.T) {
	const (
		refuses = "\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n"
		head    = "package g\n\nimport \"errors\"\n\nvar _ = errors.New\n\ntype T struct{}\ntype U struct{}\n\n"
		guarded = "package g\n\nimport \"errors\"\n\n"
		plain   = "package g\n\n"
		prints  = "\tprintln(x)\n"
		callsK  = "\tif err := K(x); err != nil {\n\t\treturn err\n\t}\n"
	)
	fn := func(name, body string) string {
		return "func " + name + "(x int) error {\n" + body + "\treturn nil\n}\n\n"
	}
	use := func(call string) string { return plain + "func Use(x int) error { return " + call + "(x) }\n" }
	type files = map[string]string
	held := files{"n.go": head + fn("F", refuses+prints), "u.go": use("F")}
	for _, tc := range []struct {
		name    string
		steps   []files
		amend   bool // the second step replaces the first
		refused bool
	}{
		{"in another file, called", []files{held,
			{"n.go": head + fn("K", refuses), "m.go": plain + fn("F", prints)}}, false, true},
		{"in another file, called by nothing", []files{{"n.go": head + fn("F", refuses+prints)},
			{"n.go": head + fn("K", refuses), "m.go": plain + fn("F", prints)}}, false, true},
		{"under another receiver", []files{{"n.go": head + fn("(T) F", refuses+prints), "u.go": use("T{}.F")},
			{"n.go": head + fn("K", refuses) + fn("(U) F", prints), "u.go": use("U{}.F")}}, false, true},
		{"its guard goes to a method of its name", []files{{"n.go": head + fn("(T) F", refuses+prints), "u.go": use("T{}.F")},
			{"n.go": head + fn("(U) F", refuses), "m.go": plain + fn("(T) F", prints)}}, false, true},
		{"after a rename of its own", []files{held,
			{"n.go": head + fn("G", refuses+prints), "u.go": use("G")},
			{"n.go": head + fn("K", refuses), "m.go": plain + fn("G", prints)}}, false, true},
		{"declared by a commit the push dropped", []files{held,
			{"n.go": head + fn("F", refuses), "m.go": plain + fn("(U) F", prints)},
			{"n.go": head + fn("K", refuses), "u.go": use("K")}}, true, true},
		{"in another file, and it calls", []files{held,
			{"n.go": head + fn("K", refuses), "m.go": plain + fn("F", callsK+prints)}}, false, false},
		{"nowhere", []files{held,
			{"n.go": head + fn("K", refuses+prints), "u.go": use("K")}}, false, false},
		// F itself, wherever it went and whatever new method took its name.
		{"moved and edited with its guard, beside a new method", []files{held,
			{"n.go": head, "m.go": guarded + fn("F", refuses), "o.go": plain + fn("(U) F", prints)}}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := removalRepo(t, files{"n.go": head}, files{"h.go": "package g\n"})
			for i, step := range tc.steps {
				for name, src := range step {
					ciPut(t, work, name, src)
					if strings.Contains(src, "\tif ") {
						ciSweep(t, work, name, src)
					}
					ciClean(t, name, src)
				}
				gitIn(t, work, "add", "-A")
				if tc.amend && i == 1 {
					gitIn(t, work, "commit", "-q", "--amend", "-m", "edit")
				} else {
					gitIn(t, work, "commit", "-q", "-m", "edit")
				}
			}
			v := judged(t, work)
			if len(v.unread) != 0 || len(v.failed) != 0 {
				t.Fatalf("unread %q, failed %q", v.unread, v.failed)
			}
			if got := len(v.removed) > 0; got != tc.refused {
				t.Errorf("refused %v, want %v: %q", got, tc.refused, removedOf(v))
			}
		})
	}
}

// The same of a guard the base holds: a new function answers for one that is gone, not
// for one the head defines in another file, unless that one calls it.
func TestAPublishedGuardOfAFunctionThatOnlyChangedFile(t *testing.T) {
	const (
		refuses = "\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n"
		second  = "\tif x > 9 {\n\t\treturn errors.New(\"big\")\n\t}\n"
		head    = "package g\n\nimport \"errors\"\n\nvar _ = errors.New\n\ntype T struct{}\n\n"
		guarded = "package g\n\nimport \"errors\"\n\n"
		plain   = "package g\n\n"
	)
	fn := func(name, body string) string {
		return "func " + name + "(x int) error {\n" + body + "\treturn nil\n}\n\n"
	}
	calls := func(name string) string { return "\tif err := " + name + "(x); err != nil {\n\t\treturn err\n\t}\n" }
	type files = map[string]string
	const lost = "n.go:F  if x < 0"
	for _, tc := range []struct {
		name       string
		base, push files
		want       []string
	}{
		{"without it, a new function has it", files{"n.go": head + fn("F", refuses)},
			files{"n.go": head + fn("K", refuses), "m.go": plain + fn("F", "")}, []string{lost}},
		{"a method", files{"n.go": head + fn("(T) F", refuses)},
			files{"n.go": head + fn("K", refuses), "m.go": plain + fn("(T) F", "")}, []string{"n.go:T.F  if x < 0"}},
		{"with one of its two", files{"n.go": head + fn("F", refuses+second)},
			files{"n.go": head + fn("K", refuses+second), "m.go": guarded + fn("F", second)}, []string{lost}},
		{"with one copy of its two", files{"n.go": head + fn("F", refuses+refuses)},
			files{"n.go": head + fn("K", refuses+refuses), "m.go": guarded + fn("F", refuses)}, []string{lost}},
		{"one platform without it", files{"n.go": head + fn("F", refuses)},
			files{"n.go": head + fn("K", ""), "m_linux.go": guarded + fn("F", refuses), "m_windows.go": plain + fn("F", "")}, []string{lost}},
		{"it calls a function that always had it", files{"n.go": head + fn("F", refuses), "e.go": guarded + fn("E", refuses)},
			files{"n.go": head + fn("K", refuses), "m.go": plain + fn("F", calls("E"))}, []string{lost}},
		{"it calls what one platform has it in", files{"n.go": head + fn("F", refuses)},
			files{"n.go": head, "m.go": plain + fn("F", calls("K")), "k_linux.go": guarded + fn("K", refuses), "k_windows.go": plain + fn("K", "")}, []string{lost}},
		{"with it", files{"n.go": head + fn("F", refuses)},
			files{"n.go": head + fn("K", refuses), "m.go": guarded + fn("F", refuses)}, nil},
		{"it calls the new function", files{"n.go": head + fn("F", refuses)},
			files{"n.go": head + fn("K", refuses), "m.go": plain + fn("F", calls("K"))}, nil},
		{"it calls it through another, and in a circle", files{"n.go": head + fn("F", refuses)},
			files{"n.go": head + fn("K", refuses), "m.go": plain + fn("F", calls("G")) + fn("G", calls("F")+calls("K"))}, nil},
		{"renamed", files{"n.go": head + fn("F", refuses)},
			files{"n.go": head + fn("K", refuses)}, nil},
		{"init is no one function", files{"n.go": head + "func init() {\n\tif len(\"a\") > x {\n\t\treturn\n\t}\n\tprintln()\n}\n\nvar x int\n", "o.go": plain + "func init() { println() }\n"},
			files{"n.go": head + "var x int\n", "m.go": plain + "func init() {\n\tif len(\"a\") > x {\n\t\treturn\n\t}\n\tprintln()\n}\n"}, nil},
		{"nor is _", files{"n.go": head + fn("_", refuses), "o.go": plain + fn("_", "")},
			files{"n.go": head, "m.go": guarded + fn("_", refuses)}, nil},
		{"nor is the package level", files{"n.go": head, "p.go": guarded + "var P = func(x int) error {\n" + refuses + "\treturn nil\n}\n"},
			files{"p.go": "", "q.go": guarded + "var P = func(x int) error {\n" + refuses + "\treturn nil\n}\n"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := removalRepo(t, tc.base, files{"h.go": "package g\n"})
			for name, src := range tc.push {
				if src == "" {
					gitIn(t, work, "rm", "-q", name)
					continue
				}
				ciPut(t, work, name, src)
			}
			gitIn(t, work, "add", "-A")
			gitIn(t, work, "commit", "-q", "-m", "edit")
			v := judged(t, work)
			if len(v.unread) != 0 || len(v.failed) != 0 || len(v.broken) != 0 {
				t.Fatalf("unread %q, failed %q, broken %q", v.unread, v.failed, v.broken)
			}
			if got := removedOf(v); !slices.Equal(got, tc.want) {
				t.Errorf("removed %q, want %q", got, tc.want)
			}
		})
	}
}
