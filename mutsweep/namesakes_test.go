package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"io/fs"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// A guard the function K gained answers for the one F lost only where F calls K. F is
// asked wherever the package still defines it: in its own file, in another one, under
// another receiver, and every function of that name has to make the call.
func TestAFunctionThePackageStillDefinesIsAskedWhereverItIs(t *testing.T) {
	const (
		refuses = "\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n"
		head    = "package g\n\nimport \"errors\"\n\nvar _ = errors.New\n\ntype T struct{}\ntype U struct{}\n\n"
		plain   = "package g\n\n"
		ofK     = "package g\n\nimport \"errors\"\n\nvar _ = errors.New\n\n"
		prints  = "\tprintln(x)\n"
		edited  = "\ty := x * 2\n\tfor y > 10 {\n\t\ty -= 3\n\t}\n\tprintln(\"done\", y)\n"
		callsK  = "\tif err := K(x); err != nil {\n\t\treturn err\n\t}\n"
		other   = "func Other() {}\n\n"
	)
	fn := func(name, body string) string {
		return "func " + name + "(x int) error {\n" + body + "\treturn nil\n}\n\n"
	}
	use := func(call string) string { return plain + "func Use(x int) error { return " + call + "(x) }\n" }
	for _, tc := range []struct {
		name    string
		draft   map[string]string
		after   map[string]string
		refused bool
	}{
		{"in another file, called",
			map[string]string{"n.go": head + fn("F", refuses+prints) + fn("K", ""), "u.go": use("F")},
			map[string]string{"n.go": head + fn("K", refuses), "m.go": plain + fn("F", prints)}, true},
		{"in another file, called by nothing",
			map[string]string{"n.go": head + fn("F", refuses+prints) + fn("K", "")},
			map[string]string{"n.go": head + fn("K", refuses), "m.go": plain + fn("F", prints)}, true},
		{"in another file, edited",
			map[string]string{"n.go": head + fn("F", refuses+prints) + fn("K", ""), "u.go": use("F")},
			map[string]string{"n.go": head + fn("K", refuses), "m.go": plain + fn("F", edited)}, true},
		{"under another receiver, called",
			map[string]string{"n.go": head + fn("(T) F", refuses+prints) + fn("K", ""), "u.go": use("T{}.F")},
			map[string]string{"n.go": head + fn("(U) F", prints) + fn("K", refuses), "u.go": use("U{}.F")}, true},
		{"in its own file, which holds no refusal any more",
			map[string]string{"n.go": head + fn("F", refuses+prints), "k.go": ofK + fn("K", ""), "u.go": use("F")},
			map[string]string{"n.go": head + fn("F", prints), "k.go": ofK + fn("K", refuses)}, true},
		{"twice, and only one calls",
			map[string]string{"n.go": head + fn("F", refuses+prints) + fn("K", ""), "u.go": use("F")},
			map[string]string{"n.go": head + fn("K", refuses), "m.go": plain + fn("F", callsK+prints) + fn("(U) F", prints)}, true},
		{"twice, and both call",
			map[string]string{"n.go": head + fn("F", refuses+prints) + fn("K", ""), "u.go": use("F")},
			map[string]string{"n.go": head + fn("K", refuses), "m.go": plain + fn("F", callsK+prints) + fn("(U) F", callsK)}, false},
		{"in another file, and it calls",
			map[string]string{"n.go": head + fn("F", refuses+prints) + fn("K", ""), "u.go": use("F")},
			map[string]string{"n.go": head + fn("K", refuses), "m.go": plain + fn("F", callsK+prints)}, false},
		// It may be the function that was renamed, so the heir is asked as well.
		{"in another file and it calls, but an heir of its file does not",
			map[string]string{"n.go": head + fn("F", refuses+prints) + fn("K", ""), "u.go": use("F")},
			map[string]string{"n.go": head + fn("K", refuses) + other, "m.go": plain + fn("F", callsK+prints)}, true},
		// A function of the same name the tree already had is another function.
		{"nowhere, beside a method of its name that was there before",
			map[string]string{"n.go": head + fn("F", refuses+prints) + fn("K", ""), "m.go": plain + fn("(U) F", prints), "u.go": use("F")},
			map[string]string{"n.go": head + fn("K", refuses), "u.go": use("K")}, false},
		{"in another package",
			map[string]string{"n.go": head + fn("F", refuses+prints) + fn("K", ""), "u.go": use("F")},
			map[string]string{"n.go": head + fn("K", refuses), "u.go": use("K"), "q/q.go": "package q\n\n" + fn("F", prints)}, true},
		{"nowhere",
			map[string]string{"n.go": head + fn("F", refuses+prints) + fn("K", ""), "u.go": use("F")},
			map[string]string{"n.go": head + fn("K", refuses), "u.go": use("K")}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := removalRepo(t, map[string]string{"n.go": head + fn("K", "")}, map[string]string{"h.go": "package g\n"})
			for _, files := range []map[string]string{tc.draft, tc.after} {
				for name, src := range files {
					ciPut(t, work, name, src)
					if strings.Contains(src, "\tif ") {
						ciSweep(t, work, name, src)
					}
					ciClean(t, name, src)
				}
				gitIn(t, work, "add", "-A")
				gitIn(t, work, "commit", "-q", "-m", "edit")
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

// The namesake came in a commit of the push that still held the guard, its body
// edited there: it is new since the first tree that held the guard, not since the last.
func TestANamesakeAnIntermediateCommitBroughtIsAsked(t *testing.T) {
	const (
		head  = "package g\n\nimport \"errors\"\n\nvar _ = errors.New\n\ntype T struct{}\ntype U struct{}\n\n"
		plain = "package g\n\n"
		uf    = "func (U) F(x int) error {\n\tprintln(x)\n\treturn nil\n}\n"
	)
	guard := func(first string) string {
		return "\tif x < 0 {\n" + first + "\t\treturn errors.New(\"neg\")\n\t}\n"
	}
	const says = "\t\tprintln(\"below zero\")\n"
	fn := func(name, body string) string {
		return "func " + name + "(x int) error {\n" + body + "\treturn nil\n}\n\n"
	}
	work := removalRepo(t, map[string]string{"n.go": head + fn("K", "")}, map[string]string{"h.go": "package g\n"})
	for _, files := range []map[string]string{
		{"n.go": head + fn("(T) F", guard("")) + fn("K", "")},
		{"n.go": head + fn("(T) F", guard(says)) + fn("K", ""), "m.go": plain + uf},
		{"n.go": head + fn("K", guard(says))},
	} {
		for name, src := range files {
			ciPut(t, work, name, src)
			if strings.Contains(src, "\tif ") {
				ciSweep(t, work, name, src)
			}
			ciClean(t, name, src)
		}
		gitIn(t, work, "add", "-A")
		gitIn(t, work, "commit", "-q", "-m", "edit")
	}
	v := judged(t, work)
	if len(v.unread) != 0 || len(v.failed) != 0 || len(v.removed) != 1 {
		t.Fatalf("unread %q, failed %q, removed %q; want one removal", v.unread, v.failed, removedOf(v))
	}
	if got := v.removed[0].String(); !strings.Contains(got, "may live on as m.go:U.F") {
		t.Errorf("removed %q does not name the function that lives on", got)
	}
}

// A file renamed with its guard, and built on fewer platforms: where it is not built
// the function of the same name runs without the guard, and never calls the one that
// has it. Renamed and built as widely, the guard answers for itself.
func TestAFileRenamedOnFewerPlatformsLeavesItsFunctionBehind(t *testing.T) {
	const gone = "package g\n"
	for name, tc := range map[string]struct {
		draft string
		head  map[string]string
		said  string // "" for an excused removal
	}{
		"without a system": {dvA, map[string]string{"n.go": gone, "m.go": "//go:build linux\n\n" + dvA, "n_other.go": "//go:build !linux\n\n" + ciNone}, "may live on as n_other.go:One"},
		"as widely":        {dvA, map[string]string{"n.go": gone, "m.go": dvA}, ""},
		"as narrowly":      {"//go:build linux\n\n" + dvA, map[string]string{"n.go": gone, "m.go": "//go:build linux\n\n" + dvA}, ""},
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
			dvSweep(t, work, "m.go", tc.head["m.go"], caught)
			ciClean(t, "m.go", tc.head["m.go"])
			v := judged(t, work)
			if len(v.unread) != 0 || len(v.failed) != 0 {
				t.Fatalf("unread %q, failed %q", v.unread, v.failed)
			}
			got := removedOf(v)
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

// The package that cannot be read is no proof that the function is gone.
func TestAPackageThatCannotBeReadIsNoAbsence(t *testing.T) {
	root := t.TempDir()
	ciPut(t, root, "p/a.go", "package p\n\nfunc F() {}\n")
	ciPut(t, root, "p/b.go", "package p\n\ntype T struct{}\n\nfunc (T) F() { G() }\nfunc G() {}\n")
	tr := &trees{root: root}
	g, err := tr.packageGraph("p", true)
	if err != nil {
		t.Fatal(err)
	}
	if !g.calls("p/b.go\x00T.F", "p/b.go\x00G") {
		t.Error("the graph of the package holds no call of T.F to G")
	}
	// The one that calls the helper and the helper itself answer; the others, one of
	// them in another directory, do not.
	refs := []funcRef{{"p/a.go", "", "F"}, {"p/b.go", "T", "F"}, {"p/b.go", "", "G"}, {"q/b.go", "", "G"}}
	silent, err := tr.silent(map[string]*callGraph{}, refs, []string{"p/b.go\x00G"}, true)
	if want := []funcRef{refs[0], refs[3]}; err != nil || !slices.Equal(silent, want) {
		t.Errorf("silent %v (%v), want %v", silent, err, want)
	}

	ciPut(t, root, "p/c.go", "package p\n\nfunc {\n")
	if _, err := tr.packageGraph("p", true); err == nil {
		t.Error("a file that does not parse was read as one that defines nothing")
	}
	// The helper itself answers without a call, yet its package has to be read.
	if _, err := tr.silent(map[string]*callGraph{}, refs[2:3], []string{"p/b.go\x00G"}, true); err == nil {
		t.Fatal("the helper of a package that does not parse answered")
	}
	if _, err := tr.silent(map[string]*callGraph{}, refs, []string{"p/b.go\x00G"}, true); err == nil {
		t.Error("a package that does not parse was asked and answered")
	}
	broken := errors.New("no listing")
	old := readDir
	t.Cleanup(func() { readDir = old })
	readDir = func(string) ([]fs.DirEntry, error) { return nil, broken }
	if _, err := tr.packageGraph("p", true); !errors.Is(err, broken) {
		t.Errorf("listing error %v, want %v", err, broken)
	}
	tr.work = maxWork
	if _, err := tr.packageGraph("p", true); err == nil || !strings.Contains(err.Error(), "git reads") {
		t.Errorf("past the bound: %v", err)
	}
}

// A head whose file cannot be read does not say that the function is gone from it: the
// question stays without an answer, for a tree of the push and for a dropped one.
func TestAFunctionWhoseFileCannotBeReadIsNotSaidGone(t *testing.T) {
	const f, k = "n.go\x00F", "n.go\x00K"
	work := ciRepo(t)
	ciCommit(t, work, "n.go", "package g\n\nfunc F() {}\nfunc K() {}\n")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	guarded := []state{{f: {"x < 0\x00body": {{}}}}}
	at := []string{strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))}
	ask := func(held, dropped []state) (bool, error) {
		return (&trees{root: work}).leftBehind(newHeadRead("", base), map[string]*callGraph{}, held, at, dropped, at, []string{f}, k, true)
	}
	for name, in := range map[string][2][]state{"push": {guarded, nil}, "dropped": {nil, guarded}} {
		ciPut(t, work, "n.go", "package g\n\nfunc F() {}\nfunc K() {}\n")
		if left, err := ask(in[0], in[1]); !left || err != nil {
			t.Errorf("%s: F, still there and silent, left behind: %v (%v)", name, left, err)
		}
		ciPut(t, work, "n.go", "package g\n\nfunc {\n")
		if left, err := ask(in[0], in[1]); left || err == nil || err.Error() != "n.go could not be read" {
			t.Errorf("%s: left behind %v (%v), want the file that could not be read", name, left, err)
		}
	}
}

// A file of the package that does not parse, and that the push does not touch, may hold
// the function that lost the guard: the push is not judged without it.
func TestAPackageNotReadForTheAnswerLeavesTheLedgerUnread(t *testing.T) {
	const (
		head    = "package g\n\nimport \"errors\"\n\nvar _ = errors.New\n\n"
		refuses = "\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n"
	)
	fn := func(name, body string) string {
		return "func " + name + "(x int) error {\n" + body + "\treturn nil\n}\n\n"
	}
	work := removalRepo(t, map[string]string{"n.go": head + fn("K", ""), "c.go": "package g\n\nfunc {\n"}, map[string]string{"h.go": "package g\n"})
	for _, files := range []map[string]string{
		{"n.go": head + fn("F", refuses+"\tprintln(x)\n") + fn("K", "")},
		{"n.go": head + fn("K", refuses), "m.go": "package g\n\n" + fn("F", "\tprintln(x)\n")},
	} {
		for name, src := range files {
			ciPut(t, work, name, src)
			if strings.Contains(src, "\tif ") {
				ciSweep(t, work, name, src)
			}
			ciClean(t, name, src)
		}
		gitIn(t, work, "add", "-A")
		gitIn(t, work, "commit", "-q", "-m", "edit")
	}
	root, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	gone, err := sweptRemovals(root, base, false)
	if err == nil || !strings.Contains(err.Error(), "c.go:3:6") {
		t.Errorf("removals %v, error %v; want the error of the file that does not parse", gone, err)
	}
}

// What the head declares under the name of a function that lost a guard is read once,
// however many functions gained that guard: reading it for each of them would multiply
// the functions of a wide push by one another.
func TestTheNamesakesOfAFunctionAreReadOnce(t *testing.T) {
	const (
		head    = "package g\n\nimport \"errors\"\n\nvar _ = errors.New\n\n"
		refuses = "\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n"
		gainers = 100
	)
	fn := func(name, body string) string {
		return "func " + name + "(x int) error {\n" + body + "\treturn nil\n}\n\n"
	}
	// The gainers the tree always had; guarded says how many hold the guard.
	ks := func(guarded int) string {
		var b strings.Builder
		for i := range gainers {
			body := ""
			if i < guarded {
				body = refuses
			}
			b.WriteString(fn(fmt.Sprintf("K%d", i), body))
		}
		return b.String()
	}
	var many strings.Builder
	many.WriteString("package g\n\n")
	for i := range 8000 { // enough for one more reading per gainer to outweigh the rest
		fmt.Fprintf(&many, "func New%d() {}\n", i)
	}
	// The bytes allocated by one reading of a push where n functions gained the guard.
	cost := func(n int) uint64 {
		work := removalRepo(t, map[string]string{"n.go": head + ks(0)}, map[string]string{"h.go": "package g\n"})
		for _, files := range []map[string]string{
			{"n.go": head + fn("F", refuses) + ks(0)},
			{"n.go": head + ks(n), "m.go": many.String()},
		} {
			for name, src := range files {
				ciPut(t, work, name, src)
				if strings.Contains(src, "\tif ") {
					ciSweep(t, work, name, src)
				}
				ciClean(t, name, src)
			}
			gitIn(t, work, "add", "-A")
			gitIn(t, work, "commit", "-q", "-m", "edit")
		}
		root, base, err := hookBaseOf(work, "")
		if err != nil {
			t.Fatal(err)
		}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err = sweptRemovals(root, base, false)
		runtime.ReadMemStats(&after)
		if err != nil {
			t.Fatal(err)
		}
		return after.TotalAlloc - before.TotalAlloc
	}
	one, all := cost(1), cost(gainers)
	t.Logf("one gainer: %d bytes, %d gainers: %d bytes", one, gainers, all)
	// Measured: 1.8 times when it is read once, 4.3 times when each gainer reads it.
	if all > 3*one {
		t.Errorf("%d bytes for %d gainers, %d for one: the head is read again for each", all, gainers, one)
	}
}

// What stopped the reading of a package is what its graph reports: contents git did
// not give are not a file that does not parse, and a checker that failed is not a
// package without calls.
func TestAPackageGraphReportsWhatStoppedIt(t *testing.T) {
	root := ciRepo(t)
	ciCommit(t, root, "p/a.go", "package p\n\nfunc F() { G() }\nfunc G() {}\n")
	tr := &trees{root: root}
	if g, err := tr.packageGraph("p", false); err != nil || !g.calls("p/a.go\x00F", "p/a.go\x00G") {
		t.Fatalf("the committed package was not read: %v", err)
	}

	broken := errors.New("no contents")
	blobs := gitBlobs
	t.Cleanup(func() { gitBlobs = blobs })
	gitBlobs = func(string, []string) ([][]byte, error) { return nil, broken }
	if _, err := tr.packageGraph("p", false); !errors.Is(err, broken) {
		t.Errorf("contents error %v, want %v", err, broken)
	}
	gitBlobs = blobs

	run := runChecker
	t.Cleanup(func() { runChecker = run })
	runChecker = func(*types.Config, string, *token.FileSet, []*ast.File, *types.Info) { panic("checker down") }
	if _, err := tr.packageGraph("p", false); err == nil || !strings.Contains(err.Error(), "checker down") {
		t.Errorf("checker error %v, want the checker's own failure", err)
	}
}
