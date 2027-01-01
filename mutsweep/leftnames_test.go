package main

import (
	"path"
	"slices"
	"strings"
	"testing"
)

// The guard a renamed draft function gained replaces the one it lost for its own callers
// only: the removal is excused when the name it left means nothing in the head, and
// refused when that name still reaches a function without the guard.
func TestADraftGuardIsNotReplacedForTheCallersOfANameItsFunctionLeft(t *testing.T) {
	const (
		isNil = "if with == nil {\n\t\treturn errors.New(\"nil\")\n\t}"
		isNeg = "if with != nil && *with < 0 {\n\t\treturn errors.New(\"neg\")\n\t}"
		none  = "_ = errors.New"
		head  = "package g\n\nimport \"errors\"\n"
	)
	fn := func(name, body string) string {
		return "\nfunc " + name + "(with *int) error {\n\t" + body + "\n\treturn nil\n}\n"
	}
	src := func(name, body string) string { return head + fn(name, body) }
	calls := func(name string) string {
		return "package g\n\nfunc Run(with *int) error { return " + name + "(with) }\n"
	}
	types := "\ntype T struct{}\n\ntype U struct{}\n"
	for name, tc := range map[string]struct {
		steps   []map[string]string // the files each commit writes
		excused bool
	}{
		"nothing calls the renamed one": {[]map[string]string{
			{"n.go": src("One", isNil)}, {"n.go": src("Two", isNil), "m.go": src("One", none)}, {"n.go": src("Two", isNeg)},
		}, false},
		"both are called": {[]map[string]string{
			{"n.go": src("One", isNil), "c.go": calls("One")},
			{"n.go": src("Two", isNil), "m.go": src("One", none), "d.go": "package g\n\nfunc Too(with *int) error { return Two(with) }\n"},
			{"n.go": src("Two", isNeg)},
		}, false},
		"the first name comes back last": {[]map[string]string{
			{"n.go": src("One", isNil)}, {"n.go": src("Two", isNil)}, {"n.go": src("Two", isNeg), "m.go": src("One", none)},
		}, false},
		"in one commit": {[]map[string]string{
			{"n.go": src("One", isNil)}, {"n.go": src("Two", isNeg), "m.go": src("One", none)},
		}, false},
		"a name between the first and the last": {[]map[string]string{
			{"n.go": src("One", isNil)}, {"n.go": src("Two", isNil)}, {"n.go": src("Three", isNil), "m.go": src("Two", none)}, {"n.go": src("Three", isNeg)},
		}, false},
		"a method of another receiver": {[]map[string]string{
			{"n.go": head + types + fn("(T) One", isNil)},
			{"n.go": head + types + fn("(U) One", isNil), "m.go": src("(T) One", none)},
			{"n.go": head + types + fn("(U) One", isNeg)},
		}, false},
		"every caller followed": {[]map[string]string{
			{"n.go": src("One", isNil), "c.go": calls("One")}, {"n.go": src("Two", isNil), "c.go": calls("Two")}, {"n.go": src("Two", isNeg)},
		}, true},
		"the file moved and the callers stayed": {[]map[string]string{
			{"n.go": src("One", isNil), "c.go": calls("One")}, {"n.go": "", "m.go": src("One", isNil)}, {"m.go": src("One", isNeg)},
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

// A name is left only when no guard of the head's function stands under it, and a tree
// that could not be read leaves none out.
func TestTheNamesAFunctionLeftAreAskedOfEveryTree(t *testing.T) {
	work := ciRepo(t)
	base := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	ciCommit(t, work, "n.go", "package g\n\nfunc One() int { return 1 }\n")
	rev := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	ciCommit(t, work, "n.go", "package g\n\nfunc Two() int { return 1 }\n")
	moves := [][2]string{{"n.go\x00Two", "n.go\x00One"}} // the later name first
	at := map[string][]place{"id": {{file: "n.go", fn: "Two"}}}
	ask := func(h *headRead, rev string) string {
		return (&trees{root: work}).leftNames(h, []string{rev}, moves, "n.go\x00One", at)
	}
	if why := ask(newHeadRead("HEAD", base), rev); why != "" {
		t.Errorf("nothing names One, yet %q", why)
	}
	if why := ask(newHeadRead("HEAD", base), "nowhere"); why == "" {
		t.Error("a version that could not be read says nothing")
	}
	h := newHeadRead("HEAD", "nowhere")
	h.news[rev] = arrivalsRead{}
	if why := ask(h, rev); why == "" {
		t.Error("a base that could not be read says nothing")
	}
}

func TestAFunctionIsTheSameInItsPackageOnly(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		same bool
	}{
		{"n.go\x00One", "m.go\x00One", true},
		{"n.go\x00One", "n.go\x00Two", false},
		{"n.go\x00One", path.Join("sub", "n.go") + "\x00One", false},
		{"n.go\x00One", "n_test.go\x00One", false},
		{"m_test.go\x00One", "n_test.go\x00One", true},
	} {
		if got := samePackageFunc(tc.a, tc.b); got != tc.same {
			t.Errorf("samePackageFunc(%q, %q) = %v", tc.a, tc.b, got)
		}
	}
}
