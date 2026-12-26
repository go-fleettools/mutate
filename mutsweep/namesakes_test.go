package main

import (
	"errors"
	"io/fs"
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
	if got, want := g.namesakes([]string{"p/gone.go\x00U.F"}), []string{"p/a.go\x00F", "p/b.go\x00T.F"}; !slices.Equal(got, want) {
		t.Errorf("namesakes %q, want %q", got, want)
	}
	if got := g.namesakes([]string{"p/gone.go\x00" + packageLevel}); got != nil {
		t.Errorf("the package level is no function, got %q", got)
	}
	if !g.calls("p/b.go\x00T.F", "p/b.go\x00G") {
		t.Error("the graph of the package holds no call of T.F to G")
	}

	ciPut(t, root, "p/c.go", "package p\n\nfunc {\n")
	if _, err := tr.packageGraph("p", true); err == nil {
		t.Error("a file that does not parse was read as one that defines nothing")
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
