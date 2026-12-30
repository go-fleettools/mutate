package main

import (
	"slices"
	"strings"
	"testing"
)

// A new guard replaces a lost one only in the function that lost it, and a function is
// known by its name: a name several functions of a file may have tells of none of them.
func TestADraftGuardIsReplacedOnlyInTheFunctionThatLostIt(t *testing.T) {
	const (
		isNil = "if with == nil {\n\t\treturn errors.New(\"nil\")\n\t}"
		isNeg = "if with != nil && *with < 0 {\n\t\treturn errors.New(\"neg\")\n\t}"
		none  = "_ = errors.New"
		top   = "package g\n\nimport \"errors\"\n"
		calls = "package g\n\nfunc Run(with *int) error { return One(with) }\n"
		types = "package g\n\ntype T struct{}\n\ntype U struct{}\n"
	)
	fn := func(name, body string) string {
		return "\nfunc " + name + "(with *int) error {\n\t" + body + "\n\treturn nil\n}\n"
	}
	// niladic is a function of no parameter that holds body in a function literal.
	niladic := func(name, body string) string {
		return "\nfunc " + name + "() {\n\t_ = func(with *int) error {\n\t" + body + "\n\treturn nil\n\t}\n}\n"
	}
	one := map[string]string{"n.go": top + fn("One", isNil), "c.go": calls}
	const shared = "several functions of that name"
	for name, tc := range map[string]struct {
		steps []map[string]string // the files of each commit
		why   string              // what the refusal says; "" when the guard is excused
	}{
		"another init gains a guard": {[]map[string]string{
			{"n.go": top + niladic("init", isNil) + niladic("init", none)},
			{"n.go": top + niladic("init", none) + niladic("init", isNeg)},
		}, shared},
		"an init that is new gains it": {[]map[string]string{
			{"n.go": top + niladic("init", isNil)},
			{"n.go": top + niladic("init", none) + niladic("init", isNeg)},
		}, shared},
		"the only init": {[]map[string]string{
			{"n.go": top + niladic("init", isNil)}, {"n.go": top + niladic("init", isNeg)},
		}, shared},
		"another function named _": {[]map[string]string{
			{"n.go": top + fn("_", isNil) + fn("_", none)}, {"n.go": top + fn("_", none) + fn("_", isNeg)},
		}, shared},
		"another method named _": {[]map[string]string{
			{"t.go": types, "n.go": top + fn("(T) _", isNil) + fn("(T) _", none)},
			{"n.go": top + fn("(T) _", none) + fn("(T) _", isNeg)},
		}, shared},
		"a method named init": {[]map[string]string{
			{"t.go": types, "n.go": top + fn("(T) init", isNil)}, {"n.go": top + fn("(T) init", isNeg)},
		}, ""},
		"the function that lost it": {[]map[string]string{
			{"n.go": top + fn("One", isNil)}, {"n.go": top + fn("One", isNeg)},
		}, ""},
		"and its caller changed": {[]map[string]string{
			one, {"n.go": top + fn("One", isNeg), "c.go": "package g\n\nfunc Run(with *int) error { _ = with; return One(with) }\n"},
		}, ""},
		"and another function is new": {[]map[string]string{
			one, {"n.go": top + fn("One", isNeg) + fn("Two", none)},
		}, ""},
		"and a test declares a method of that name": {[]map[string]string{
			one, {"n.go": top + fn("One", isNeg), "f_test.go": "package g\n\ntype fake struct{}\n\nfunc (fake) One() {}\n"},
		}, ""},
		"and the builds it is not in have one of that name": {[]map[string]string{
			{"n.go": "//go:build linux\n\n" + top + fn("One", isNil)},
			{"n.go": "//go:build linux\n\n" + top + fn("One", isNeg), "o.go": "//go:build !linux\n\n" + top + fn("One", none)},
		}, ""},
		"another function gains a guard": {[]map[string]string{
			{"n.go": top + fn("One", isNil) + fn("Two", none)}, {"n.go": top + fn("One", none) + fn("Two", isNeg)},
		}, "if with == nil"},
		"a method of that name gains a guard": {[]map[string]string{
			{"t.go": types, "n.go": top + fn("(T) One", isNil) + fn("(U) One", none)},
			{"n.go": top + fn("(T) One", none) + fn("(U) One", isNeg)},
		}, "if with == nil"},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			for _, files := range tc.steps {
				for file, src := range files {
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
			var got []string
			for _, s := range removedOf(judged(t, work)) {
				if strings.Contains(s, "if with == nil") {
					got = append(got, s)
				}
			}
			switch {
			case tc.why == "" && len(got) > 0:
				t.Errorf("not excused: %q", got)
			case tc.why != "" && !slices.ContainsFunc(got, func(s string) bool { return strings.Contains(s, tc.why) }):
				t.Errorf("refused %q, want %q", got, tc.why)
			}
		})
	}
}
