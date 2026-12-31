package main

import (
	"slices"
	"strings"
	"testing"
)

// A new guard replaces a lost one only in the function that lost it: a name several
// functions may have, or one given again to a new function, does not tell which that is.
func TestADraftGuardIsReplacedOnlyInTheFunctionThatLostIt(t *testing.T) {
	const (
		isNil = "if with == nil {\n\t\treturn errors.New(\"nil\")\n\t}"
		isNeg = "if with != nil && *with < 0 {\n\t\treturn errors.New(\"neg\")\n\t}"
		none  = "_ = errors.New"
		top   = "package g\n\nimport \"errors\"\n"
		calls = "package g\n\nfunc Run(with *int) error { return One(with) }\n"
		live  = "package g\n\nfunc Run(with *int) error { return Live(with) }\n"
		types = "package g\n\ntype T struct{}\n\ntype U struct{}\n"
		test  = "package g\n\nimport \"testing\"\n\nfunc TestRun(t *testing.T) { _ = One(nil) }\n"
	)
	fn := func(name, body string) string {
		return "\nfunc " + name + "(with *int) error {\n\t" + body + "\n\treturn nil\n}\n"
	}
	// niladic is a function of no parameter that holds body in a function literal.
	niladic := func(name, body string) string {
		return "\nfunc " + name + "() {\n\t_ = func(with *int) error {\n\t" + body + "\n\treturn nil\n\t}\n}\n"
	}
	one := map[string]string{"n.go": top + fn("One", isNil), "c.go": calls}
	reused := top + fn("Live", none) + fn("One", isNeg)
	const shared, moved, changed = "several functions of that name", "may live on as ", " is not in the head as it was"
	for name, tc := range map[string]struct {
		steps []map[string]string // the files of each commit, "" for one that is gone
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
		"its name given again, its caller gone with it": {[]map[string]string{
			one, {"n.go": reused, "c.go": live},
		}, changed},
		"one commit later": {[]map[string]string{
			one, {"n.go": top + fn("Live", none), "c.go": live}, {"n.go": reused},
		}, moved},
		"in two steps, the caller first": {[]map[string]string{
			one, {"n.go": top + fn("Live", none) + fn("One", isNil), "c.go": live}, {"n.go": reused},
		}, changed},
		"to a method, under another receiver": {[]map[string]string{
			{"t.go": types, "n.go": top + fn("(T) One", isNil), "c.go": "package g\n\nfunc Run(with *int) error { return T{}.One(with) }\n"},
			{"n.go": top + fn("(U) One", none) + fn("(T) One", isNeg)},
		}, moved + "n.go:U.One"},
		"to a method, known by another name": {[]map[string]string{
			{"t.go": types, "n.go": top + fn("(T) One", isNil), "c.go": "package g\n\nfunc Run(with *int) error { return T{}.One(with) }\n"},
			{"n.go": top + fn("(T) Live", none) + fn("(T) One", isNeg), "c.go": "package g\n\nfunc Run(with *int) error { return T{}.Live(with) }\n"},
		}, changed},
		"no caller": {[]map[string]string{
			{"n.go": top + fn("One", isNil)}, {"n.go": reused},
		}, moved + "n.go:Live" + callersChanged + noCaller},
		"no caller but itself": {[]map[string]string{
			{"n.go": top + fn("One", "_ = One\n\t"+isNil)}, {"n.go": top + fn("Live", none) + fn("One", "_ = One\n\t"+isNeg)},
		}, noCaller},
		"itself, and the callers as they were": {[]map[string]string{
			{"n.go": top + fn("One", "_ = One\n\t"+isNil), "c.go": calls}, {"n.go": top + fn("Live", none) + fn("One", "_ = One\n\t"+isNeg)},
		}, ""},
		"no caller but a test": {[]map[string]string{
			{"n.go": top + fn("One", isNil), "n_test.go": test}, {"n.go": reused},
		}, noCaller},
		"no caller, and another method of that name": {[]map[string]string{
			{"n.go": top + fn("One", isNil), "u.go": "package g\n\ntype U struct{}\n\nfunc (U) One() {}\n"}, {"n.go": reused},
		}, noCaller},
		"one of two callers changed": {[]map[string]string{
			{"n.go": top + fn("One", isNil), "c.go": calls, "d.go": "package g\n\nvar Also = One\n"},
			{"n.go": reused, "c.go": live},
		}, moved + "n.go:Live" + callersChanged + "c.go:Run" + changed},
		"two callers changed, the first is named": {[]map[string]string{
			{"n.go": top + fn("One", isNil), "c.go": calls, "b.go": "package g\n\nvar Also = One\n"},
			{"n.go": reused, "c.go": live, "b.go": "package g\n\nvar Also = Live\n"},
		}, callersChanged + "b.go" + changed},
		"one of two callers of the same text changed": {[]map[string]string{
			{"n.go": top + fn("One", isNil), "b.go": "package g\n\nvar _ = One\n", "c.go": "package g\n\nvar _ = One\n"},
			{"n.go": reused, "b.go": "package g\n\n// Said.\nvar _ = One\n", "c.go": "package g\n\nvar _ = Live\n"},
		}, callersChanged + "c.go" + changed},
		"one of two callers of the same text in one file gone": {[]map[string]string{
			{"n.go": top + fn("One", isNil), "c.go": "package g\n\nvar _ = One\nvar _ = One\n"},
			{"n.go": reused, "c.go": "package g\n\nvar _ = One\n"},
		}, callersChanged + "c.go" + changed},
		"the caller left in another directory": {[]map[string]string{
			one, {"n.go": reused, "c.go": live, "p/c.go": "package g\n\nimport . \"example.com/q\"\n\nfunc Run(with *int) error { return One(with) }\n"},
		}, callersChanged + "c.go:Run" + changed},
		"the caller left under another package name": {[]map[string]string{
			one, {"n.go": "package h" + strings.TrimPrefix(reused, "package g"), "c.go": "package h" + strings.TrimPrefix(calls, "package g")},
		}, callersChanged + "c.go:Run" + changed},
		"one of two calls in one file changed": {[]map[string]string{
			{"n.go": top + fn("One", isNil), "c.go": calls + "\nvar Also = One\n"},
			{"n.go": reused, "c.go": live + "\nvar Also = One\n"},
		}, changed},
		"the caller left in a file no build has": {[]map[string]string{
			one, {"n.go": reused, "c.go": "//go:build ignore\n\n" + calls, "d.go": live},
		}, changed},
		"the caller left on fewer platforms": {[]map[string]string{
			one, {"n.go": reused, "c.go": "//go:build linux\n\n" + calls, "d.go": "//go:build !linux\n\n" + live},
		}, changed},
		"the caller left in another package": {[]map[string]string{
			one, {"n.go": reused, "c.go": live, "p/c.go": calls + fn("One", "_ = with")},
		}, moved},
		"a new function, and the callers as they were": {[]map[string]string{
			one, {"n.go": reused},
		}, ""},
		"a new function, and the callers in the file that changed": {[]map[string]string{
			{"n.go": top + fn("One", isNil) + "\nfunc Run(with *int) error { return One(with) }\n"},
			{"n.go": "// Package g is.\n" + reused + "\n// Run runs.\nfunc Run(with *int) error { return One(with) }\n"},
		}, ""},
		"a new function, and the caller in another file": {[]map[string]string{
			one, {"n.go": reused, "c.go": "", "d.go": calls},
		}, ""},
		"a new function, and one declaration in a group": {[]map[string]string{
			{"n.go": top + fn("One", isNil), "c.go": "package g\n\nvar (\n\tAs = One\n\tN  = 1\n)\n"},
			{"n.go": reused, "c.go": "package g\n\nvar (\n\tAs = One\n\tN  = 2\n)\n"},
		}, ""},
		"no new function, and no caller": {[]map[string]string{
			{"n.go": top + fn("One", isNil)}, {"n.go": top + fn("One", isNeg)},
		}, ""},
		"no new function, and the caller changed": {[]map[string]string{
			one, {"n.go": top + fn("One", isNeg), "c.go": "package g\n\nfunc Run(with *int) error { _ = with; return One(with) }\n"},
		}, ""},
		"a test declares a method of that name": {[]map[string]string{
			one, {"n.go": top + fn("One", isNeg), "f_test.go": "package g\n\ntype fake struct{}\n\nfunc (fake) One() {}\n"},
		}, ""},
		"its name given in the builds it is not in": {[]map[string]string{
			{"n.go": "//go:build linux\n\n" + top + fn("One", isNil)},
			{"n.go": "//go:build linux\n\n" + top + fn("One", isNeg), "o.go": "//go:build !linux\n\n" + top + fn("One", none)},
		}, ""},
		"its name given in another directory": {[]map[string]string{
			one, {"n.go": top + fn("One", isNeg), "p/n.go": top + fn("One", none)},
		}, moved + "p/n.go:One"},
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

// What it cannot read of the callers, or of what is new, is said, and is no caller left
// as it was.
func TestAnotherTookSaysWhatItCannotRead(t *testing.T) {
	const top = "package g\n\nfunc One() {}\n"
	setUp := func(t *testing.T, more map[string]string) (string, string, string) {
		work := ciRepo(t)
		ciPut(t, work, "c.go", "package g\n\nfunc Run() { One() }\n")
		ciCommit(t, work, "n.go", top)
		rev := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
		for file, src := range more {
			ciPut(t, work, file, src)
		}
		gitIn(t, work, "add", "-A")
		ciCommit(t, work, "n.go", top+"\nfunc Live() { println() }\n")
		_, base, err := baseOf(work)
		if err != nil {
			t.Fatal(err)
		}
		return work, rev, base
	}
	ask := func(work, rev, base string) (string, int) {
		tr := &trees{root: work}
		why := tr.anotherTook(newHeadRead("HEAD", base), []string{rev}, nil, "n.go\x00One")
		return why, tr.work
	}
	t.Run("budget", func(t *testing.T) {
		work, rev, base := setUp(t, nil)
		why, reads := ask(work, rev, base)
		if why != "" || reads == 0 {
			t.Fatalf("whole, in %d reads: %q", reads, why)
		}
		t.Cleanup(func(old int) func() { return func() { maxWork = old } }(maxWork))
		for budget := range reads {
			maxWork = budget
			if why, _ := ask(work, rev, base); !strings.Contains(why, "git reads") && !strings.Contains(why, "could not be read") {
				t.Errorf("%d reads of %d: %q", budget, reads, why)
			}
		}
	})
	t.Run("syntax", func(t *testing.T) {
		work, rev, base := setUp(t, map[string]string{"bad.go": "package g\n\nfunc {\n"})
		if why, _ := ask(work, rev, base); !strings.Contains(why, "bad.go") {
			t.Errorf("says %q", why)
		}
	})
}
