package main

// Round 6: every branch of the reach walk, of the commit's directory listing and
// of the tree bounds is asserted by value here. None of these tests stops a
// panic: a branch that only a crash would hold is not held.

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const r6Help = "package x\n\nimport (\n\t\"os\"\n\t\"testing\"\n\n\t\"example.com/m/help\"\n)\n\nvar _ = os.Args\n\n"

// A value passed to a call that returns it runs later like any other.
func TestR6ArgumentOfACallReaches(t *testing.T) {
	calls, _, err := scanTree(t, map[string]string{
		"go.mod": modFile, "g.go": lib,
		"x_test.go": "package x\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n" + // 7 lines
			"func wrap(f func(int)) func(int) { return f }\n\n" + // 8
			"func quiet(int) {}\n\n" + // 10
			"func TestF(t *testing.T) {\n\tdefer wrap(os.Exit)(1)\n\tF()\n}\n\n" + // 12, defer 13
			"func TestG(t *testing.T) {\n\tdefer wrap(quiet)(1)\n\tF()\n}\n", // 17, defer 18
	}, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "an exit passed through a call", calls, []string{"x_test.go:13"})
}

// A function of another package of the module is followed: what it returns runs
// later, its straight-line body ran before the panic.
func TestR6CalleeInAnotherPackage(t *testing.T) {
	calls, _, err := scanTree(t, map[string]string{
		"go.mod": modFile, "g.go": lib,
		"help/h.go": "package help\n\nimport \"os\"\n\n" +
			"func Make() func() { return func() { os.Exit(3) } }\n\n" +
			"func Calm() func() {\n\tif len(os.Args) > 99 {\n\t\tos.Exit(3)\n\t}\n\treturn func() {}\n}\n",
		"x_test.go": r6Help + // 11 lines
			"func TestF(t *testing.T) {\n\tdefer help.Make()()\n\tF()\n}\n\n" + // 12, defer 13
			"func TestG(t *testing.T) {\n\tdefer help.Calm()()\n\tF()\n}\n", // 17, defer 18
	}, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "a closure returned by a helper package", calls, []string{"x_test.go:13"})
}

// A method is followed by its name: in the directory, and in the packages of the
// module the file imports. A plain function of an imported package is not a
// method of anything.
func TestR6Methods(t *testing.T) {
	const helpPkg = "package help\n\nimport \"os\"\n\ntype R struct{}\n\nfunc New() R { return R{} }\n\n" +
		"func (R) Close() { os.Exit(1) }\n\nfunc Stop() { os.Exit(1) }\n"
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"a method of the directory that exits",
			"type res struct{}\n\nfunc (res) close() { os.Exit(1) }\n\n" + // 12, 14
				"func TestF(t *testing.T) {\n\tr := res{}\n\tdefer r.close()\n\tF()\n}\n", // 16, defer 18
			[]string{"x_test.go:18"}},
		{"a method of the directory that does not",
			"type res struct{}\n\nfunc (res) close() {}\n\n" +
				"func TestF(t *testing.T) {\n\tr := res{}\n\tdefer r.close()\n\tF()\n}\n",
			nil},
		{"a method that returns a closure that exits",
			"type res struct{}\n\nfunc (res) mk() func() { return func() { os.Exit(1) } }\n\n" +
				"func TestF(t *testing.T) {\n\tr := res{}\n\tdefer r.mk()()\n\tF()\n}\n",
			[]string{"x_test.go:18"}},
		{"a method whose body exits before it returns a clean closure",
			"type res struct{}\n\nfunc (res) mk() func() {\n\tif len(os.Args) > 99 {\n\t\tos.Exit(1)\n\t}\n\treturn func() {}\n}\n\n" +
				"func TestF(t *testing.T) {\n\tr := res{}\n\tdefer r.mk()()\n\tF()\n}\n",
			nil},
		{"a method of a type of a helper package",
			"func TestF(t *testing.T) {\n\tdefer help.New().Close()\n\tF()\n}\n", // 12, defer 13
			[]string{"x_test.go:13"}},
		{"a function of a helper package is not a method",
			"type res struct{}\n\nfunc (res) Stop() {}\n\nvar _ = help.New\n\n" +
				"func TestF(t *testing.T) {\n\tr := res{}\n\tdefer r.Stop()\n\tF()\n}\n",
			nil},
	} {
		calls, _, err := scanTree(t, map[string]string{
			"go.mod": modFile, "g.go": lib, "help/h.go": helpPkg, "x_test.go": r6Help + tt.body,
		}, ".")
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		wantSites(t, tt.name, calls, tt.want)
	}
}

// A package-level variable holds a function like a local one does: in the
// directory, in a helper package, and through another variable.
func TestR6PackageVariables(t *testing.T) {
	const helpPkg = "package help\n\nimport \"os\"\n\nvar Exit = os.Exit\n\nvar Quiet = func(int) {}\n"
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"a variable of a helper package bound to an exit",
			"func TestF(t *testing.T) {\n\tdefer help.Exit(1)\n\tF()\n}\n", []string{"x_test.go:13"}},
		{"a variable of a helper package bound to nothing that ends",
			"func TestF(t *testing.T) {\n\tdefer help.Quiet(1)\n\tF()\n}\n", nil},
		{"a variable of the directory bound to an exit",
			"var exit = os.Exit\n\nvar _ = help.Quiet\n\nfunc TestF(t *testing.T) {\n\tdefer exit(1)\n\tF()\n}\n", // 12, 14, 16, defer 17
			[]string{"x_test.go:17"}},
		{"a variable bound to a variable bound to an exit",
			"var a = b\n\nvar b = os.Exit\n\nvar _ = help.Quiet\n\nfunc TestF(t *testing.T) {\n\tdefer a(1)\n\tF()\n}\n", // defer 19
			[]string{"x_test.go:19"}},
		{"a variable bound to a variable bound to a clean function",
			"var a = b\n\nvar b = func(int) {}\n\nvar _ = help.Quiet\n\nfunc TestF(t *testing.T) {\n\tdefer a(1)\n\tF()\n}\n",
			nil},
	} {
		calls, _, err := scanTree(t, map[string]string{
			"go.mod": modFile, "g.go": lib, "help/h.go": helpPkg, "x_test.go": r6Help + tt.body,
		}, ".")
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		wantSites(t, tt.name, calls, tt.want)
	}
}

// A package outside the module is not read. Named in the deferred code itself it
// is not vouched for; below a function of the module, only a name that ends a
// goroutine or the process is.
func TestR6ThirdPartyPackage(t *testing.T) {
	const head = "package x\n\nimport (\n\t\"testing\"\n\n\t\"example.org/other\"\n)\n\n" // 8 lines
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"called by the defer", "func TestF(t *testing.T) {\n\tdefer other.Do()\n\tF()\n}\n", []string{"x_test.go:10"}},
		{"its result called by the defer", "func TestF(t *testing.T) {\n\tdefer other.Make()()\n\tF()\n}\n", []string{"x_test.go:10"}},
		{"called below a function of the module",
			"func done() { other.Do() }\n\nfunc TestF(t *testing.T) {\n\tdefer done()\n\tF()\n}\n", nil},
		{"a fail-now name below a function of the module",
			"func done() { other.Fatal() }\n\nfunc TestF(t *testing.T) {\n\tdefer done()\n\tF()\n}\n", []string{"x_test.go:12"}},
	} {
		calls, _, err := scanTree(t, map[string]string{"go.mod": modFile, "g.go": lib, "x_test.go": head + tt.body}, ".")
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		wantSites(t, tt.name, calls, tt.want)
	}
}

// A name of a dot-imported package of the module is followed into it.
func TestR6DotImport(t *testing.T) {
	const helpPkg = "package help\n\nimport \"os\"\n\nfunc Die() { os.Exit(1) }\n\nfunc Calm() {}\n"
	const head = "package x\n\nimport (\n\t\"testing\"\n\n\t. \"example.com/m/help\"\n)\n\n" // 8 lines
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"a function that exits", "func TestF(t *testing.T) {\n\tdefer Die()\n\tF()\n}\n", []string{"x_test.go:10"}},
		{"a function that does not", "func TestF(t *testing.T) {\n\tdefer Calm()\n\tF()\n}\n", nil},
		{"a name the directory declares is not the dot import's",
			"func Die() {}\n\nvar _ = Calm\n\nfunc TestF(t *testing.T) {\n\tdefer Die()\n\tF()\n}\n", nil},
	} {
		calls, _, err := scanTree(t, map[string]string{
			"go.mod": modFile, "g.go": lib, "help/h.go": helpPkg, "x_test.go": head + tt.body,
		}, ".")
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		wantSites(t, tt.name, calls, tt.want)
	}
}

// A range binds its key and its value to what it ranges over.
func TestR6RangeBindings(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		want       []string
	}{
		{"the value of a range over fail-nows",
			"func TestF(t *testing.T) {\n\tfs := []func(){t.FailNow}\n\tfor _, f := range fs {\n\t\tdefer f()\n\t}\n\tF()\n}\n", // 5, 6, 7, defer 8
			[]string{"x_test.go:6", "x_test.go:8"}},
		{"the value of a range over clean functions",
			"func TestF(t *testing.T) {\n\tfs := []func(){func() {}}\n\tfor _, f := range fs {\n\t\tdefer f()\n\t}\n\tF()\n}\n",
			nil},
		{"the key of a range over an iterator of fail-nows",
			"func TestF(t *testing.T) {\n\tseq := func(yield func(func()) bool) { yield(t.FailNow) }\n\tfor f := range seq {\n\t\tdefer f()\n\t}\n\tF()\n}\n",
			[]string{"x_test.go:6", "x_test.go:8"}},
		{"the key of a range over an iterator of clean functions",
			"func TestF(t *testing.T) {\n\tseq := func(yield func(func()) bool) { yield(func() {}) }\n\tfor f := range seq {\n\t\tdefer f()\n\t}\n\tF()\n}\n",
			nil},
	} {
		calls, _, err := scanTree(t, map[string]string{"go.mod": modFile, "g.go": lib, "x_test.go": r5Head + tt.body}, ".")
		if err != nil {
			t.Errorf("%s: %v", tt.name, err)
			continue
		}
		wantSites(t, tt.name, calls, tt.want)
	}
}

// The other packages whose tests are read come in the order of their paths.
func TestR6OtherPackagesInPathOrder(t *testing.T) {
	uses := func(pkg string) string {
		return "package " + pkg + "\n\nimport (\n\t\"testing\"\n\n\tx \"example.com/m\"\n)\n\n" + // 8 lines
			"func TestF(t *testing.T) {\n\tdefer func() { _ = recover() }()\n\tx.F()\n}\n" // recover on 10
	}
	calls, _, err := scanTree(t, map[string]string{
		"go.mod": modFile, "g.go": lib,
		"c/c_test.go": uses("c"), "a/a_test.go": uses("a"), "b/b_test.go": uses("b"),
	}, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "three packages that test the swept one", calls,
		[]string{"a/a_test.go:10", "b/b_test.go:10", "c/c_test.go:10"})
}

func TestR6ImportName(t *testing.T) {
	for p, want := range map[string]string{
		"example.com/m":      "m",
		"example.com/m/v2":   "m",
		"example.com/m/v10":  "m",
		"example.com/m/v":    "v",
		"example.com/m/vx":   "vx",
		"example.com/m/v2x":  "v2x",
		"example.com/m/2":    "2",
		"example.com/m/help": "help",
	} {
		if got := importName(p); got != want {
			t.Errorf("importName(%q) = %q, want %q", p, got, want)
		}
	}
}

// A module whose directories cannot be listed is not answered for.
func TestR6TreeErrorRefuses(t *testing.T) {
	root := sec62Tree(t, map[string]string{"go.mod": modFile, "g.go": lib})
	boom := errors.New("the listing failed")
	src := scanSource{list: diskSource.list, read: diskSource.read, tree: func(string) ([]string, error) { return nil, boom }}
	if _, _, err := recoversFrom(src, root); !errors.Is(err, boom) {
		t.Errorf("a tree that cannot be listed: err = %v, want the listing's error", err)
	}
	if _, _, err := recoversFrom(diskSource, root); err != nil {
		t.Errorf("the same module, listed: %v", err)
	}
}

// A directory below the root that cannot be read is an error; an absent root is
// an empty listing.
func TestR6DiskTreeUnreadableDirectory(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a directory the process cannot read")
	}
	root := sec62Tree(t, map[string]string{"go.mod": modFile, "g.go": lib, "locked/l.go": "package locked\n"})
	locked := filepath.Join(root, "locked")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if dirs, err := diskTree(root); err == nil {
		t.Errorf("an unreadable directory listed as %v with no error", dirs)
	}
	if _, _, err := recoversIn(root); err == nil {
		t.Error("the scan answered for a module with a directory it could not read")
	}
	dirs, err := diskTree(filepath.Join(root, "absent"))
	if err != nil || len(dirs) != 0 {
		t.Errorf("an absent root: %v, %v; want an empty listing", dirs, err)
	}
}

// The commit's listing of a module: its own directories, never a nested module,
// a skipped directory, or a neighbour whose name begins like the module's.
func TestR6GitTree(t *testing.T) {
	work := newPushRepo(t)
	for name, body := range map[string]string{
		"top/t.go":             "package top\n",
		"subx/z.go":            "package subx\n",
		"sub/go.mod":           "module example.com/sub\n\ngo 1.27\n",
		"sub/a.go":             "package sub\n",
		"sub/in/b.go":          "package in\n",
		"sub/in/testdata/c.go": "package c\n",
		"sub/_skip/d.go":       "package d\n",
		"sub/deep/go.mod":      "module example.com/deep\n\ngo 1.27\n",
		"sub/deep/e.go":        "package deep\n",
		"sub/deep/far/f.go":    "package far\n",
	} {
		p := filepath.Join(work, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "a nested module")
	listed := func(modRoot string) []string {
		t.Helper()
		dirs, err := gitSource(work).tree(filepath.Join(work, filepath.FromSlash(modRoot)))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range dirs {
			r, _ := filepath.Rel(work, d)
			out = append(out, filepath.ToSlash(r))
		}
		return out
	}
	wantSites(t, "the module at the root of the repository", listed("."), []string{".", "subx", "top"})
	wantSites(t, "the module in a directory of the repository", listed("sub"), []string{"sub", "sub/in"})

	old := maxScanFiles
	t.Cleanup(func() { maxScanFiles = old })
	maxScanFiles = 3
	wantSites(t, "exactly as many directories as the bound", listed("."), []string{".", "subx", "top"})
	maxScanFiles = 2
	if _, err := gitSource(work).tree(work); err == nil || !strings.Contains(err.Error(), "in all") {
		t.Errorf("more directories than the bound: err = %v, want a refusal", err)
	}
	maxScanFiles = old

	if dirs, err := gitSource(filepath.Join(t.TempDir(), "notarepo")).tree("x"); err == nil {
		t.Errorf("a directory git cannot read listed as %v with no error", dirs)
	}
}

// A call whose function is neither a name nor a selector (an instantiated
// generic function, an element of a slice) names no callee to follow by its
// returns, so everything it mentions is followed instead.
func TestR6CallThroughAnExpression(t *testing.T) {
	calls, _, err := scanTree(t, map[string]string{
		"go.mod": modFile, "g.go": lib,
		"x_test.go": "package x\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n" + // 7 lines
			"func mk[T any]() func() { return func() { os.Exit(1) } }\n\n" + // 8
			"func calm[T any]() func() { return func() {} }\n\n" + // 10
			"var stoppers = []func() func(){func() func() { return func() { os.Exit(1) } }}\n\n" + // 12
			"var quiet = []func() func(){func() func() { return func() {} }}\n\n" + // 14
			"func TestF(t *testing.T) {\n\tdefer mk[int]()()\n\tF()\n}\n\n" + // 16, defer 17
			"func TestG(t *testing.T) {\n\tdefer calm[int]()()\n\tF()\n}\n\n" + // 21, defer 22
			"func TestH(t *testing.T) {\n\tdefer stoppers[0]()()\n\tF()\n}\n\n" + // 26, defer 27
			"func TestI(t *testing.T) {\n\tdefer quiet[0]()()\n\tF()\n}\n", // 31, defer 32
	}, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "a call through an expression", calls, []string{"x_test.go:17", "x_test.go:27"})
}

// The commit's read opens regular files only. The listing already marks a link
// as not regular, but a path that is read without being listed (go.mod) has
// this check alone: without it `git show` answers with a directory's listing or
// a link's target, and that text is read as the file.
func TestR6GitReadRefusesWhatIsNotARegularFile(t *testing.T) {
	work := newPushRepo(t)
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, work, "sub/s.go", "package sub\n")
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "a directory")
	const want = "is not a regular file in the commit"
	if b, err := gitSource(work).read(filepath.Join(work, "sub")); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("a directory of the commit was read: %q %v", b, err)
	}
	if err := os.Symlink("g.go", filepath.Join(work, "go.mod.ln")); err != nil {
		return // no symlinks here: the directory case above stands alone
	}
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "a link")
	if b, err := gitSource(work).read(filepath.Join(work, "go.mod.ln")); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("a link of the commit was read: %q %v", b, err)
	}
}

func TestR6RealDir(t *testing.T) {
	absent := filepath.Join(t.TempDir(), "absent", "dir")
	if got := realDir(absent); got != absDir(absent) {
		t.Errorf("realDir of an absent directory = %q, want its absolute path %q", got, absDir(absent))
	}
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(real, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks:", err)
	}
	if got := realDir(link); got != real {
		t.Errorf("realDir of a link = %q, want its target %q", got, real)
	}
}
