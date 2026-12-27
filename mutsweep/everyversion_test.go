package main

import (
	"errors"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

// evCommit commits files at once; an empty text removes the file.
func evCommit(t *testing.T, work string, files map[string]string) {
	t.Helper()
	for file, src := range files {
		if src == "" {
			gitIn(t, work, "rm", "-q", "--", file)
			continue
		}
		ciPut(t, work, file, src)
	}
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", "c")
}

// evWant fails unless the gate calls lost removed saying said, or nothing when said
// is "".
func evWant(t *testing.T, work, said string) {
	t.Helper()
	got := removedOf(judged(t, work))
	if said == "" {
		if len(got) != 0 {
			t.Errorf("removed %q, want none", got)
		}
		return
	}
	if len(got) == 0 || !slices.ContainsFunc(got, func(r string) bool {
		return strings.HasPrefix(r, hrLost) && strings.Contains(r, said)
	}) {
		t.Errorf("removed %q, want %q saying %q", got, hrLost, said)
	}
}

const (
	evLinux = "//go:build linux\n\n"
	evOther = "//go:build !linux\n\n"
)

// A replacement answers for the platforms of every version of the guard, whichever
// commit came first.
func TestDraftReplacementCoversThePlatformsOfEveryVersion(t *testing.T) {
	narrow := map[string]string{"n.go": evLinux + dvA, "n_other.go": evOther + ciNone}
	widened := map[string]string{"n.go": dvA, "n_other.go": ""}
	wide := map[string]string{"n.go": dvA}
	split := map[string]string{"n.go": evLinux + dvB, "n_other.go": evOther + ciNone}
	for name, tc := range map[string]struct {
		drafts []map[string]string
		head   map[string]string
		said   string
	}{
		"narrow, then wide": {[]map[string]string{narrow, widened}, split, " "},
		"wide, then narrow": {[]map[string]string{wide, narrow}, split, " "},
		"wide":              {[]map[string]string{wide}, split, " "},
		"narrow":            {[]map[string]string{narrow}, map[string]string{"n.go": evLinux + dvB}, ""},
		"replaced as wide":  {[]map[string]string{narrow, widened}, map[string]string{"n.go": dvB}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			for _, files := range append(slices.Clone(tc.drafts), tc.head) {
				evCommit(t, work, files)
				dvSweep(t, work, "n.go", files["n.go"], caught)
				ciClean(t, "n.go", files["n.go"])
			}
			evWant(t, work, tc.said)
		})
	}
}

// Every version of the file that held the guard answers for it, not the first alone.
func TestDraftEveryVersionOfTheFileIsAskedForItsVerdict(t *testing.T) {
	later := dvA + "\nfunc extra() int { return 3 }\n"
	for name, v := range map[string]verdict{"survived": survived, "hung": hung, "unswept": "", "caught": caught} {
		for headName, head := range map[string]string{"replaced": dvB, "gone": hrEmpty} {
			for _, laterFirst := range []bool{false, true} {
				at := name + ", " + headName
				if laterFirst {
					at += ", the other commit first"
				}
				t.Run(at, func(t *testing.T) {
					work := ciRepo(t)
					order := []string{dvA, later}
					if laterFirst {
						slices.Reverse(order)
					}
					for _, src := range order {
						ciCommit(t, work, "n.go", src)
						switch {
						case src == dvA:
							dvSweep(t, work, "n.go", src, caught)
						case v != "":
							dvSweep(t, work, "n.go", src, v)
						}
					}
					ciCommit(t, work, "n.go", head)
					if head == dvB {
						dvSweep(t, work, "n.go", dvB, caught)
						ciClean(t, "n.go", dvB)
					}
					said := "no sweep plainly caught it as committed in "
					if v == caught {
						said = ""
					}
					evWant(t, work, said)
				})
			}
		}
	}
}

// A version of the guard that a later commit of the push reworded is asked too: the
// chain of rewordings does not answer for a version no sweep caught.
func TestDraftAChainDoesNotHideAVersionThatSurvived(t *testing.T) {
	// The same value returned: a chain links nothing else.
	worded := strings.Replace(dvA, `return errors.New("nil")`, "println(\"nil\")\n\t\treturn errors.New(\"nil\")", 1)
	if worded == dvA {
		t.Fatal("the fixture has no body to reword")
	}
	for name, tc := range map[string]struct {
		first verdict
		said  string
	}{
		"survived": {survived, " "},
		"caught":   {caught, ""},
	} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", dvA)
			dvSweep(t, work, "n.go", dvA, tc.first)
			ciCommit(t, work, "n.go", worded)
			dvSweep(t, work, "n.go", worded, caught)
			ciCommit(t, work, "n.go", dvB)
			dvSweep(t, work, "n.go", dvB, caught)
			ciClean(t, "n.go", dvB)
			evWant(t, work, tc.said)
		})
	}
}

// The name of a deleted function may still reach another without the head declaring
// one anew.
func TestHeadGoneTheNameStillReachesAnother(t *testing.T) {
	const (
		u     = "package g\n\ntype U struct{}\n\nfunc (U) One(with *int) error { return nil }\n"
		sub   = "package sub\n\nfunc One(with *int) error { return nil }\n"
		plain = "package g\n\ntype T struct{}\n"
		calls = "package g\n\nvar _ = One(nil)\n"
	)
	method := strings.Replace(dvA, "func One(", "func (T) One(", 1)
	for name, tc := range map[string]struct {
		base, draft map[string]string
		head        map[string]string
		refused     bool
	}{
		"T embeds U":              {nil, map[string]string{"u.go": u, "t.go": plain, "n.go": method}, map[string]string{"n.go": hrEmpty, "t.go": "package g\n\ntype T struct{ U }\n"}, true},
		"T becomes U":             {nil, map[string]string{"u.go": u, "t.go": plain, "n.go": method}, map[string]string{"n.go": hrEmpty, "t.go": "package g\n\ntype T = U\n"}, true},
		"T embedded U all along":  {nil, map[string]string{"u.go": u, "t.go": "package g\n\ntype T struct{ *U }\n", "n.go": method}, map[string]string{"n.go": hrEmpty}, true},
		"T has no other":          {nil, map[string]string{"t.go": plain, "n.go": method}, map[string]string{"n.go": hrEmpty}, false},
		"a dot import":            {map[string]string{"sub/s.go": sub}, map[string]string{"n.go": dvA}, map[string]string{"n.go": "package g\n\nimport . \"g/sub\"\n\nvar _ = One(nil)\n"}, true},
		"a call left":             {nil, map[string]string{"n.go": dvA}, map[string]string{"n.go": hrEmpty, "m.go": calls}, true},
		"a call it is not beside": {nil, map[string]string{"n.go": evLinux + dvA}, map[string]string{"n.go": hrEmpty, "m.go": evOther + calls}, false},
		"a call a tag may add":    {nil, map[string]string{"n.go": evLinux + dvA}, map[string]string{"n.go": hrEmpty, "m.go": "//go:build !linux || extra\n\n" + calls}, true},
		"as the base has it":      {map[string]string{"sub/s.go": sub}, map[string]string{"n.go": dvA}, map[string]string{"n.go": hrEmpty}, false},
		"in a comment":            {nil, map[string]string{"n.go": dvA}, map[string]string{"n.go": "package g\n\n// One is gone.\n"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			var work string
			if tc.base != nil {
				work = removalRepo(t, tc.base, tc.draft)
			} else {
				work = ciRepo(t)
				evCommit(t, work, tc.draft)
			}
			dvSweep(t, work, "n.go", tc.draft["n.go"], caught)
			evCommit(t, work, tc.head)
			got := removedOf(judged(t, work))
			if (len(got) != 0) != tc.refused {
				t.Errorf("removed %q, want refused %v", got, tc.refused)
			}
		})
	}
}

func TestPromotesReadsWhereATypeTakesItsMethodsFrom(t *testing.T) {
	for _, c := range []struct {
		decl, name string
		want       bool
	}{
		{"type T struct{}", "One", false},
		{"type T struct{ u U }", "One", false},
		{"type T struct{ U }", "One", true},
		{"type T struct{ *U }", "One", true},
		{"type T struct{ U[int] }", "One", true},
		{"type T struct{ U[int, string] }", "One", true},
		{"type T struct{ p.U }", "One", true},
		{"type T struct{ p.U }", "one", false},
		{"type T struct{ error }", "One", false},
		{"type T = U", "One", true},
		{"type T U", "One", true},
		{"type T (U)", "One", true},
		{"type T int", "One", false},
		{"type T []U", "One", false},
		{"type T interface{ U }", "One", true},
		{"type T interface{ Two() }", "One", false},
		{"type V struct{ U }", "One", false},
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "t.go", "package g\n\n"+c.decl+"\n", 0)
		if err != nil {
			t.Fatalf("%s: %v", c.decl, err)
		}
		if got := promotes(f, "T", c.name); got != c.want {
			t.Errorf("%s for %s: %v, want %v", c.decl, c.name, got, c.want)
		}
	}
}

func TestPlatformsAreKnownOnlyWhenNoTagIsLeftOpen(t *testing.T) {
	linux := platformsOf("n.go", []byte("//go:build linux\n\npackage g\n"))
	for _, c := range []struct {
		file, line   string
		known, apart bool
	}{
		{"m.go", "", true, false},
		{"m.go", "//go:build linux && !cgo", true, false},
		{"m.go", "//go:build !linux", true, true},
		{"m_windows.go", "", true, true},
		{"m.go", "//go:build !unix || plan9", true, true},
		{"m.go", "//go:build !(linux || extra)", false, false},
		{"m.go", "//go:build windows && extra", false, false},
		{"m.go", "//go:build &&", false, false},
		{"m.go", "//go:build linux && windows", false, false},
	} {
		on := platformsOf(c.file, []byte(c.line+"\n\npackage g\n"))
		if (on != nil) != c.known {
			t.Errorf("%s %q: known = %v, want %v", c.file, c.line, on != nil, c.known)
		}
		if apart(linux, on) != c.apart || apart(on, linux) != c.apart {
			t.Errorf("%s %q: apart = %v, want %v", c.file, c.line, !c.apart, c.apart)
		}
	}
}

// What the name scan cannot read or has no budget for is no absence.
func TestHeadGoneANameScanCutShortIsNotAnAbsence(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", dvA)
	rev := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	ciCommit(t, work, "n.go", hrEmpty)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	tr := &trees{root: work}
	if s := tr.funcGone(newHeadRead("HEAD", base), rev, nil, "n.go\x00One"); !s.gone() {
		t.Fatalf("whole: %+v", s)
	}
	used := tr.work
	t.Cleanup(func(old int) func() { return func() { maxWork = old } }(maxWork))
	for budget := range used {
		maxWork = budget
		if s := (&trees{root: work}).funcGone(newHeadRead("HEAD", base), rev, nil, "n.go\x00One"); s.gone() || s.unread == "" {
			t.Errorf("%d reads of %d: %+v", budget, used, s)
		}
	}
}

// Each step of the name scan says itself what stopped it, or what it found: no later
// step answers for it.
func TestHeadGoneEveryStepOfTheNameScanAnswers(t *testing.T) {
	for name, tc := range map[string]struct {
		file, src, ref, lost string
		why, err             string
	}{
		"nothing":                   {"t.go", "package g\n\ntype T struct{}\n", "HEAD", "T.One", "", ""},
		"the base does not parse":   {"bad.go", "package g\n\nfunc One(\n", "HEAD", "One", "", "bad.go could not be parsed"},
		"the type does not parse":   {"bad.go", "package g\n\ntype T struct {\n", "HEAD", "T.One", "", "bad.go could not be parsed"},
		"the head is not there":     {"t.go", "package g\n\ntype T struct{}\n", "absent", "T.One", "", "the head could not be read: "},
		"the type embeds another":   {"t.go", "package g\n\nimport \"sync\"\n\ntype T struct{ sync.Mutex }\n", "HEAD", "T.Lock", "T of t.go may take Lock", ""},
		"the type embeds, not this": {"t.go", "package g\n\nimport \"sync\"\n\ntype V struct{ sync.Mutex }\n\ntype T struct{}\n", "HEAD", "T.Lock", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			work := removalRepo(t, map[string]string{tc.file: tc.src}, map[string]string{"n.go": hrEmpty})
			_, base, err := baseOf(work)
			if err != nil {
				t.Fatal(err)
			}
			why, err := (&trees{root: work}).stillNamed(newHeadRead(tc.ref, base), []string{"n.go\x00" + tc.lost}, nil)
			if (why == "") != (tc.why == "") || !strings.Contains(why, tc.why) {
				t.Errorf("says %q, want %q", why, tc.why)
			}
			if (err == nil) != (tc.err == "") || err != nil && !strings.Contains(err.Error(), tc.err) {
				t.Errorf("error %v, want %q", err, tc.err)
			}
		})
	}
}

// A file the scan has no budget to read, or cannot read, stops it, whatever bytes came
// with the error.
func TestHeadGoneAFileTheNameScanCannotReadStopsIt(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", dvA)
	scan := func(tr *trees) (string, error) {
		return tr.fileNaming("", "One", nil, func(string) bool { return true })
	}
	tr := &trees{root: work}
	if at, err := scan(tr); err != nil || at != "n.go" || tr.work != 2 {
		t.Fatalf("whole, in %d reads: %q, %v", tr.work, at, err)
	}
	t.Run("budget", func(t *testing.T) {
		t.Cleanup(func(old int) func() { return func() { maxWork = old } }(maxWork))
		maxWork = 1
		if at, err := scan(&trees{root: work}); err == nil || at != "" {
			t.Errorf("found %q, %v", at, err)
		}
	})
	t.Run("read", func(t *testing.T) {
		t.Cleanup(func(old func(string) ([]byte, error)) func() { return func() { readSource = old } }(readSource))
		readSource = func(string) ([]byte, error) { return []byte(dvA), errors.New("half") }
		if at, err := scan(&trees{root: work}); err == nil || at != "" || !strings.Contains(err.Error(), "n.go could not be read: half") {
			t.Errorf("found %q, %v", at, err)
		}
	})
}

// The calls of a head that does not type-check cannot be read. No later read says so
// for them: the judgment stops there, and lists no removal it did not finish judging.
func TestDraftLostFromAHeadWhoseCallsCannotBeReadIsUnread(t *testing.T) {
	const unchecked = "\nfunc bombG[T comparable](x T) map[T]T { return nil }\n\nfunc bomb1() { bombG(1) }\n\nfunc bomb2() { bombG(2) }\n"
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciNone+unchecked)
	v := judged(t, work)
	if len(v.unread) != 1 || !strings.Contains(v.unread[0], ".: ") || len(v.removed) != 0 {
		t.Errorf("unread %q removed %q failed %q", v.unread, removedOf(v), v.failed)
	}
}

// A file the tree does not hold has no known platforms: an empty file would be built
// everywhere.
func TestPlatformsOfAFileNotInTheTreeAreNotKnown(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", dvA)
	tr := &trees{root: work}
	if on, err := tr.platformsAt("HEAD", "n.go\x00One"); err != nil || on == nil {
		t.Fatalf("n.go: %v, %v", on, err)
	}
	if on, err := tr.platformsAt("HEAD", "absent.go\x00One"); err != nil || on != nil {
		t.Errorf("absent.go: %v, %v", on, err)
	}
}

// Nor when what follows was already answered for an earlier version: the platforms of
// this one were not read, and platforms not known are not those of another version.
func TestHeadGonePlatformsNotReadIsNotAnAbsence(t *testing.T) {
	const tagged = "//go:build mine\n\n"
	work := ciRepo(t)
	ciCommit(t, work, "n.go", tagged+dvA)
	rev := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	ciCommit(t, work, "n.go", tagged+hrEmpty)
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	h := newHeadRead("HEAD", base)
	if s := (&trees{root: work}).funcGone(h, rev, nil, "n.go\x00One"); !s.gone() {
		t.Fatalf("first: %+v", s)
	}
	tr := &trees{root: work}
	if s := tr.funcGone(h, rev, nil, "n.go\x00One"); !s.gone() || tr.work == 0 {
		t.Fatalf("again, in %d reads: %+v", tr.work, s)
	}
	t.Cleanup(func(old int) func() { return func() { maxWork = old } }(maxWork))
	for budget := range tr.work {
		maxWork = budget
		if s := (&trees{root: work}).funcGone(h, rev, nil, "n.go\x00One"); s.gone() || s.unread == "" {
			t.Errorf("%d reads of %d: %+v", budget, tr.work, s)
		}
	}
}
