package main

import (
	"slices"
	"strings"
	"testing"
)

// The function literals of a file's package-level declarations share one name in the
// ledger, so a draft guard lost from one of them is excused neither by a guard another
// gained nor by the file being gone. The same steps on a declared function are the
// controls: what is refused there for a reason of its own, and what is excused.
func TestADraftGuardOfAPackageLevelLiteralIsNeverExcused(t *testing.T) {
	const (
		isNil = "if with == nil {\n\t\treturn errors.New(\"nil\")\n\t}"
		isNeg = "if with != nil && *with < 0 {\n\t\treturn errors.New(\"neg\")\n\t}"
		none  = "_ = errors.New"
		top   = "package g\n\nimport \"errors\"\n"
		calls = "package g\n\nfunc Run(with *int) error { return One(with) }\n"
	)
	lit := func(name, body string) string {
		return "\nvar " + name + " = func(with *int) error {\n\t" + body + "\n\treturn nil\n}\n"
	}
	fn := func(name, body string) string {
		return "\nfunc " + name + "(with *int) error {\n\t" + body + "\n\treturn nil\n}\n"
	}
	cmd := func(name, body string) string {
		return "\nvar " + name + " = struct{ run func(with *int) error }{run: func(with *int) error {\n\t" + body + "\n\treturn nil\n}}\n"
	}
	for name, tc := range map[string]struct {
		steps   []map[string]string // the files each commit writes, "" deletes one
		excused bool
	}{
		"another literal gains a guard": {[]map[string]string{
			{"n.go": top + lit("One", isNil) + lit("Two", none), "c.go": calls},
			{"n.go": top + lit("One", none) + lit("Two", isNeg)},
		}, false},
		"a literal that is new gains it": {[]map[string]string{
			{"n.go": top + lit("One", isNil), "c.go": calls},
			{"n.go": top + lit("One", none) + lit("Two", isNeg)},
		}, false},
		"renamed, the first name bare elsewhere": {[]map[string]string{
			{"n.go": top + lit("One", isNil), "c.go": calls},
			{"n.go": top + lit("Two", isNil), "m.go": top + lit("One", none)},
			{"n.go": top + lit("Two", isNeg)},
		}, false},
		"renamed in one commit": {[]map[string]string{
			{"n.go": top + lit("One", isNil), "c.go": calls},
			{"n.go": top + lit("Two", isNeg), "m.go": top + lit("One", none)},
		}, false},
		"a table of commands": {[]map[string]string{
			{"n.go": top + cmd("deploy", isNil) + cmd("status", none)},
			{"n.go": top + cmd("deploy", none) + cmd("status", isNeg)},
		}, false},
		"the file gone, the name given to another function": {[]map[string]string{
			{"n.go": top + lit("One", isNil), "two.go": "package g\n\nfunc two(with *int) error { return nil }\n", "c.go": calls},
			{"n.go": "", "m.go": "package g\n\nvar One = two\n"},
		}, false},
		"a function made a literal": {[]map[string]string{
			{"n.go": top + fn("One", isNil), "c.go": calls},
			{"n.go": "", "m.go": top + lit("One", isNil)},
			{"m.go": top + lit("One", none) + lit("Two", isNeg)},
		}, false},
		"a function made a literal of another name": {[]map[string]string{
			{"n.go": top + fn("One", isNil)},
			{"n.go": top + lit("Two", isNil)},
			{"n.go": top + lit("Two", none) + lit("Three", isNeg)},
		}, false},
		"a function's guard taken by a literal that was there": {[]map[string]string{
			{"n.go": top + lit("Two", none) + lit("Three", none)},
			{"n.go": top + fn("One", isNil) + lit("Two", none) + lit("Three", none)},
			{"n.go": top + lit("Two", isNil) + lit("Three", none)},
			{"n.go": top + lit("Two", none) + lit("Three", isNeg)},
		}, false},
		"a function made a literal of another file and name": {[]map[string]string{
			{"n.go": top + fn("One", isNil)},
			{"n.go": "", "m.go": top + lit("Two", isNil)},
			{"m.go": top + lit("Two", none) + lit("Three", isNeg)},
		}, false},
		"a literal made a function": {[]map[string]string{
			{"n.go": top + lit("One", isNil), "c.go": calls},
			{"n.go": "", "m.go": top + fn("One", isNil)},
			{"m.go": top + fn("One", isNeg)},
		}, false},
		"the literal's own guard replaced": {[]map[string]string{
			{"n.go": top + lit("One", isNil)}, {"n.go": top + lit("One", isNeg)},
		}, false},
		"the literal gone and nothing in its place": {[]map[string]string{
			{"n.go": top + lit("One", isNil)}, {"n.go": "package g\n"},
		}, false},
		"another function gains a guard": {[]map[string]string{
			{"n.go": top + fn("One", isNil) + fn("Two", none), "c.go": calls},
			{"n.go": top + fn("One", none) + fn("Two", isNeg)},
		}, false},
		"the function's own guard replaced": {[]map[string]string{
			{"n.go": top + fn("One", isNil)}, {"n.go": top + fn("One", isNeg)},
		}, true},
		"the function gone and nothing in its place": {[]map[string]string{
			{"n.go": top + fn("One", isNil)}, {"n.go": "package g\n"},
		}, true},
		"a literal inside a function": {[]map[string]string{
			{"n.go": top + fn("One", "f := func() error {\n\t"+isNil+"\n\treturn nil\n\t}\n\t_ = f")},
			{"n.go": top + fn("One", "f := func() error {\n\t"+isNeg+"\n\treturn nil\n\t}\n\t_ = f")},
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			for _, files := range tc.steps {
				for file, src := range files {
					if src == "" {
						gitIn(t, work, "rm", "-q", "--", file)
						continue
					}
					ciPut(t, work, file, src)
				}
				gitIn(t, work, "add", "-A")
				gitIn(t, work, "commit", "-qm", "step")
				for file, src := range files {
					if strings.Contains(src, "\tif ") {
						dvSweep(t, work, file, src, caught)
						ciClean(t, file, src)
					}
				}
			}
			got := removedOf(judged(t, work))
			lost := slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, "if with == nil") })
			if lost == tc.excused {
				t.Errorf("removed %q, excused want %v", got, tc.excused)
			}
		})
	}
}
