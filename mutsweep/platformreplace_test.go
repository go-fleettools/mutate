package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// A draft guard built everywhere is not replaced by a guard some platforms do not
// build: there the function runs with neither.
func TestADraftGuardIsNotReplacedOnFewerPlatforms(t *testing.T) {
	const (
		linux = "//go:build linux\n\n"
		other = "//go:build !linux\n\n"
		noFoo = "//go:build !foo\n\n"
		foo   = "//go:build foo\n\n"
		noV1  = "//go:build !amd64.v1\n\n"
		v1    = "//go:build amd64.v1\n\n"
	)
	beside := ciOne("if with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\tif with != nil && *with < 0 {\n\t\treturn none\n\t}")
	withC := strings.Replace(dvB, "import \"errors\"", "import \"C\"\n\nimport \"errors\"", 1)
	for name, tc := range map[string]struct {
		draft string            // n.go, swept caught
		head  map[string]string // the files it changes
		swept string            // the file of the head swept caught
		said  string            // "" for an excused removal
	}{
		"itself, narrowed":       {dvA, map[string]string{"n.go": linux + dvA, "n_other.go": other + ciNone}, "n.go", noNewGuard},
		"a neighbour, narrowed":  {beside, map[string]string{"n.go": linux + beside, "n_other.go": other + ciNone}, "n.go", noNewGuard},
		"a new guard, on fewer":  {dvA, map[string]string{"n.go": linux + dvB, "n_other.go": other + ciNone}, "n.go", newGuardNarrower},
		"a new guard, as widely": {dvA, map[string]string{"n.go": dvB}, "n.go", ""},
		"both, on fewer":         {linux + dvA, map[string]string{"n.go": linux + dvB}, "n.go", ""},
		"a new guard, on more":   {linux + dvA, map[string]string{"n.go": dvB}, "n.go", ""},
		// What a tag that a build may be given leaves out is on no list of platforms.
		"a new guard, without a tag":           {dvA, map[string]string{"n.go": noFoo + dvB, "n_foo.go": foo + ciNone}, "n.go", newGuardNarrower},
		"a new guard, without a level":         {dvA, map[string]string{"n.go": noV1 + dvB, "n_v1.go": v1 + ciNone}, "n.go", newGuardNarrower},
		"both, without a tag":                  {noFoo + dvA, map[string]string{"n.go": noFoo + dvB, "n_foo.go": foo + ciNone}, "n.go", ""},
		"a new guard, no longer under a tag":   {noFoo + dvA, map[string]string{"n.go": dvB}, "n.go", ""},
		"a new guard, a system for a tag":      {"//go:build linux || !foo\n\n" + dvA, map[string]string{"n.go": linux + dvB, "n_other.go": other + ciNone}, "n.go", newGuardNarrower},
		"a new guard, without what a tag adds": {"//go:build linux || foo\n\n" + dvA, map[string]string{"n.go": linux + dvB, "n_other.go": other + ciNone}, "n.go", newGuardNarrower},
		// Where a file is built is what go/build makes of its text.
		"a new guard, with cgo only":           {dvA, map[string]string{"n.go": withC, "n_nocgo.go": "//go:build !cgo\n\n" + ciNone}, "n.go", newGuardNarrower},
		"a draft whose block comment names it": {"/*\n//go:build linux\n*/\n\n" + dvA, map[string]string{"n.go": linux + dvB, "n_other.go": other + ciNone}, "n.go", newGuardNarrower},
		"a draft whose old line is stuck":      {"// +build linux\n" + dvA, map[string]string{"n.go": linux + dvB, "n_other.go": other + ciNone}, "n.go", newGuardNarrower},
		"a draft whose old line is overruled":  {"//go:build !windows\n// +build linux\n\n" + dvA, map[string]string{"n.go": linux + dvB, "n_other.go": other + ciNone}, "n.go", newGuardNarrower},
		"a new guard, behind a byte order":     {dvA, map[string]string{"n.go": "\ufeff" + linux + dvB, "n_other.go": other + ciNone}, "n.go", newGuardNarrower},
		"a new guard, under a package comment": {dvA, map[string]string{"n.go": "/*\npackage g is described here.\n*/\n\n" + linux + dvB, "n_other.go": other + ciNone}, "n.go", newGuardNarrower},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", tc.draft)
			dvSweep(t, work, "n.go", tc.draft, caught)
			ciClean(t, "n.go", tc.draft)
			for file, src := range tc.head {
				ciPut(t, work, file, src)
			}
			gitIn(t, work, "add", "-A")
			gitIn(t, work, "commit", "-qm", "head")
			dvSweep(t, work, tc.swept, tc.head[tc.swept], caught)
			ciClean(t, tc.swept, tc.head[tc.swept])
			got := removedOf(judged(t, work))
			if tc.said == "" {
				if len(got) != 0 {
					t.Errorf("removed %q, want none", got)
				}
				return
			}
			lost := func(s string) bool { return strings.HasPrefix(s, hrLost) && strings.Contains(s, tc.said) }
			if !slices.ContainsFunc(got, lost) {
				t.Errorf("removed %q, want %q saying %q", got, hrLost, tc.said)
			}
		})
	}
}

// A package-level name that holds no code still stands where the function stood:
// its callers go through it.
func TestHeadGoneItsNameDeclaredAnewIsNotExcused(t *testing.T) {
	const two = "package g\n\nfunc two(with *int) error { return nil }\n"
	for name, tc := range map[string]struct{ decl, said string }{
		"an alias":          {"var One = two", "may live on as n.go:One"},
		"one of several":    {"var other, One = 1, two", "may live on as n.go:One"},
		"with no value":     {"var One func(*int) error", "may live on as n.go:One"},
		"a type":            {"type One func(*int) error", "may live on as n.go:One"},
		"a constant":        {"const One = 1", "may live on as n.go:One"},
		"other plain names": {"var a = two\n\nconst b = 1\n\ntype c int", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := hrJudged(t, map[string]string{"m.go": two}, map[string]string{"n.go": "package g\n\n" + tc.decl + "\n"})
			if tc.said == "" {
				if len(got) != 0 {
					t.Errorf("removed %q, want none", got)
				}
				return
			}
			if len(got) != 1 || !strings.HasPrefix(got[0], hrLost) || !strings.Contains(got[0], tc.said) {
				t.Errorf("removed %q, want %q saying %q", got, hrLost, tc.said)
			}
		})
	}
}

// What the excuse reads is counted against maxWork as every other read is, and a
// blob several drafts share is read once.
func TestTheDraftExcuseCountsItsReads(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "m.go", "package g\n")
	rev := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	ciCommit(t, work, "m.go", "package g\n\nfunc Two() {}\n")
	real, asked := gitBlobs, 0
	t.Cleanup(func() { gitBlobs = real })
	gitBlobs = func(dir string, ids []string) ([][]byte, error) {
		asked += len(ids)
		return real(dir, ids)
	}
	tr := &trees{root: work}
	want := []arrival{{file: "m.go", name: "Two"}}
	for range 2 {
		if got, err := tr.arrivals(rev, "HEAD", rev); err != nil || !slices.Equal(got, want) {
			t.Fatalf("arrivals %+v (%v), want %+v", got, err, want)
		}
	}
	// The draft's blob, which the base holds too, and the head's.
	if asked != 2 {
		t.Errorf("%d blobs read, want 2", asked)
	}
	// A diff, a listing of the base and a batch of blobs; then the first two again.
	if tr.work != 5 {
		t.Errorf("counted %d git reads, want 5", tr.work)
	}

	over := func() *trees { return &trees{root: work, work: maxWork} }
	if h := over().headFile(newHeadRead("HEAD", rev), "m.go"); !h.unread {
		t.Errorf("a head file over the bound: %+v, want unread", h)
	}
	if h := (&trees{root: work, work: maxWork - 1}).headFile(newHeadRead("HEAD", rev), "none.go"); !h.unread {
		t.Errorf("an absence asked over the bound: %+v, want unread", h)
	}
	tr = &trees{root: work, work: maxWork - 2}
	if got, err := tr.arrivals(rev, "HEAD", rev); err == nil || !strings.Contains(err.Error(), "git reads") {
		t.Errorf("blobs over the bound: %+v (%v), want an error", got, err)
	}
	gitBlobs = func(string, []string) ([][]byte, error) { return nil, errors.New("asked") }
	if got, err := (&trees{root: work}).arrivals("HEAD", "HEAD", rev); err != nil || len(got) != 0 {
		t.Errorf("nothing changed: %+v (%v), want no blob asked", got, err)
	}
}
