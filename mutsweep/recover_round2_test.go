package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// scanTree writes files (slash paths, parents made) under a fresh root and scans
// dir, returning "relative/path:line" strings.
func scanTree(t *testing.T, files map[string]string, dir string) (calls, stray []string, err error) {
	t.Helper()
	root := t.TempDir()
	for n, body := range files {
		p := filepath.Join(root, filepath.FromSlash(n))
		if e := os.MkdirAll(filepath.Dir(p), 0o755); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, []byte(body), 0o644); e != nil {
			t.Fatal(e)
		}
	}
	c, s, err := recoversIn(filepath.Join(root, filepath.FromSlash(dir)))
	rel := func(x site) string {
		r, _ := filepath.Rel(root, x.file)
		return filepath.ToSlash(r) + ":" + itoa(x.line)
	}
	for _, x := range c {
		calls = append(calls, rel(x))
	}
	for _, x := range s {
		stray = append(stray, rel(x))
	}
	return calls, stray, err
}

func wantSites(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !sameStrings(got, want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

const modFile = "module example.com/m\n\ngo 1.27\n"

// rev62 F1: testify's panic assertions recover inside the library.
func TestRecoverFindsTestifyPanicAssertions(t *testing.T) {
	const pkg = "package x\n\nimport (\n\t\"testing\"\n\n\t\"github.com/stretchr/testify/assert\"\n)\n\n"
	calls, _, err := scanTree(t, map[string]string{
		"x.go": lib,
		"x_test.go": pkg + "func TestA(t *testing.T) {\n\tassert.NotPanics(t, func() { F() })\n\tassert.Panics(t, func() {})\n" +
			"\tassert.New(t).PanicsWithValue(1, func() {})\n}\n",
	}, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "testify", calls, []string{"x_test.go:10", "x_test.go:11", "x_test.go:12"})

	calls, stray, err := scanTree(t, map[string]string{
		"x.go": lib,
		"x_test.go": "package x\n\nimport (\n\t\"testing\"\n\n\t. \"github.com/stretchr/testify/assert\"\n)\n\n" +
			"func TestA(t *testing.T) {\n\tNotPanics(t, func() { F() }) // mutsweep:recover-ok asserts the panic\n\tPanics(t, func() {})\n}\n",
	}, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "dot-imported testify, one waived", calls, []string{"x_test.go:11"})
	wantSites(t, "dot-imported testify stray", stray, nil)

	// A method called Panics of something that is not testify is not a site.
	calls, _, err = scanTree(t, map[string]string{
		"x.go": lib, "x_test.go": "package x\n\ntype s struct{}\n\nfunc (s) Panics() {}\n\nfunc g(v s) { v.Panics() }\n",
	}, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "no testify import", calls, nil)
}

func TestRecoverFindsGomegaPanicMatchers(t *testing.T) {
	for _, tt := range []struct{ name, imp, call string }{
		{"default name", "\"github.com/onsi/gomega\"", "gomega.Panic()"},
		{"renamed", "g \"github.com/onsi/gomega\"", "g.PanicWith(1)"},
		{"dot import", ". \"github.com/onsi/gomega\"", "Panic()"},
	} {
		calls, _, err := scanTree(t, map[string]string{
			"x.go":      lib,
			"x_test.go": "package x\n\nimport " + tt.imp + "\n\nfunc g() {\n\t_ = " + tt.call + "\n}\n",
		}, ".")
		if err != nil {
			t.Fatal(tt.name, err)
		}
		wantSites(t, tt.name, calls, []string{"x_test.go:6"})
	}
	// A package that merely shares the method name is not gomega.
	calls, _, err := scanTree(t, map[string]string{
		"x.go": lib, "x_test.go": "package x\n\nimport \"example.com/other\"\n\nfunc g() { _ = other.Panic() }\n",
	}, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "another package's Panic", calls, nil)
}

// sec62 F1: a deferred t.Fatalf swallows the panic with no recover() in sight.
func TestRecoverFindsAGoexitInADeferredCall(t *testing.T) {
	calls, _, err := scanTree(t, map[string]string{
		"x.go": lib,
		"x_test.go": "package x\n\nimport (\n\t\"runtime\"\n\t\"testing\"\n)\n\n" +
			"func TestA(t *testing.T) {\n\tdefer func() {\n\t\tt.Fatalf(\"x\")\n\t}()\n\tF()\n}\n\n" +
			"func TestB(t *testing.T) {\n\tdefer t.SkipNow()\n\tdefer runtime.Goexit()\n}\n\n" +
			"func TestC(t *testing.T) {\n\tt.Fatal(\"not deferred: fine\")\n}\n",
	}, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "deferred goexit", calls, []string{"x_test.go:9", "x_test.go:16", "x_test.go:17"})
}

// sec62 F2 and rev62 F2: a shadow of recover in a file the build may leave out
// hides nothing; one in a file with no constraint does.
func TestRecoverShadowCountsOnlyWhereTheBuildKeepsIt(t *testing.T) {
	test := "package x\n\nfunc g() { _ = recover() }\n"
	for _, tt := range []struct {
		name, shadow string
		want         []string
	}{
		{"//go:build !sweep", "//go:build !sweep\n\npackage x\n\nfunc recover() any { return nil }\n", []string{"x_test.go:3"}},
		{"// +build !sweep", "// +build !sweep\n\npackage x\n\nfunc recover() any { return nil }\n", []string{"x_test.go:3"}},
		{"_windows suffix", "package x\n\nfunc recover() any { return nil }\n", nil}, // file renamed below
		{"unconstrained", "package x\n\nfunc recover() any { return nil }\n", []string{"x_test.go:3"}},
		{"a comment after the package clause is no constraint", "package x\n\n//go:build !sweep\n\nfunc recover() any { return nil }\n", []string{"x_test.go:3"}},
	} {
		name := "shadow_test.go"
		if strings.HasPrefix(tt.name, "_windows") {
			name = "shadow_windows_test.go"
			tt.want = []string{"x_test.go:3"}
		}
		calls, _, err := scanTree(t, map[string]string{"x.go": lib, "x_test.go": test, name: tt.shadow}, ".")
		if err != nil {
			t.Fatal(tt.name, err)
		}
		wantSites(t, tt.name, calls, tt.want)
	}
}

// rev62 F3 and sec62 F4: a //line directive moves the reported line and the waiver
// cover; both are the physical ones.
func TestRecoverLineDirectivesDoNotMoveSites(t *testing.T) {
	body := "package x\n\nfunc g() {\n//line other.go:100\n\t_ = recover()\n}\n\nfunc h() {\n\t/*line foo.go:7*/ _ = recover() // mutsweep:recover-ok reason\n}\n"
	calls, stray, err := scanTree(t, map[string]string{"x.go": lib, "x_test.go": body}, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "line directive", calls, []string{"x_test.go:5"})
	wantSites(t, "line directive stray", stray, nil)
}

// sec62 F3: the helper sits in a non-test file of the package. Only what
// production cannot reach counts.
func TestRecoverFindsAnUnreachedHelperInANonTestFile(t *testing.T) {
	helper := "package x\n\nfunc noPanic(fail func(string, ...any), f func()) {\n\tdefer func() {\n\t\tif r := recover(); r != nil {\n\t\t\tfail(\"%v\", r)\n\t\t}\n\t}()\n\tf()\n}\n"
	calls, _, err := scanTree(t, map[string]string{"x.go": lib, "testhelp.go": helper}, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "unreferenced unexported helper", calls, []string{"testhelp.go:5"})

	// Referenced by production code: production's own recover stays allowed.
	calls, stray, err := scanTree(t, map[string]string{
		"x.go": "package x\n\nfunc F() { noPanic(nil, func() {}) }\n", "testhelp.go": helper,
		"y.go": "package x\n\nfunc Safe() {\n\tdefer func() { _ = recover() }()\n}\n",
		"z.go": "package x\n\nfunc other() {\n\tdefer func() { _ = recover() }()\n}\n\nfunc W() { other() } // mutsweep:recover-ok kept\n",
	}, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "production recover", calls, nil)
	wantSites(t, "waiver in production is not stray", stray, nil)
}

// rev62 F1b: the helper lives in another package of the module that the tests
// import and production does not.
func TestRecoverFindsHelperPackages(t *testing.T) {
	rec := "package h\n\nfunc Guard(f func()) {\n\tdefer func() { _ = recover() }()\n\tf()\n}\n"
	files := map[string]string{
		"go.mod":                 modFile,
		"p/p.go":                 "package p\n\nfunc F() {}\n",
		"p/p_test.go":            "package p\n\nimport \"example.com/m/h\"\n\nfunc g() { h.Guard(F) }\n",
		"h/h.go":                 rec,
		"h/h_test.go":            "package h\n\nfunc t() { _ = recover() }\n",
		"deep/deep.go":           "package deep\n\nimport \"example.com/m/h\"\n\nfunc D() { h.Guard(nil) }\n",
		"p/ext_test.go":          "package p_test\n\nimport \"example.com/m/p\"\n\nvar _ = p.F\n",
		"outside/outside.go":     "package outside\n\nfunc o() { _ = recover() }\n",
		"p/helper_via_deep.go":   "package p\n",
		"unrelated/unrelated.go": "package unrelated\n\nfunc u() { _ = recover() }\n",
	}
	calls, _, err := scanTree(t, files, "p")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "test-imported helper package", calls, []string{"h/h.go:4"})

	// Production imports it too. The package is then read as production files
	// are, by use: the test names Guard, so its recover is a site (second
	// review round of #62; it was allowed before).
	files["p/p.go"] = "package p\n\nimport \"example.com/m/h\"\n\nfunc F() { h.Guard(nil) }\n"
	calls, _, err = scanTree(t, files, "p")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "shared helper package, named by the test", calls, []string{"h/h.go:4"})

	// Shared, and no test names the function: production's own recover.
	testFile := files["p/p_test.go"]
	files["p/p_test.go"] = "package p\n\nimport \"example.com/m/h\"\n\nvar _ = h.Other\n"
	files["h/other.go"] = "package h\n\nvar Other int\n"
	calls, _, err = scanTree(t, files, "p")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "shared helper package, not named by a test", calls, nil)
	files["p/p_test.go"] = testFile
	delete(files, "h/other.go")

	// Reached transitively from the test, and waived / stray in the helper.
	files["p/p.go"] = "package p\n\nfunc F() {}\n"
	files["p/p_test.go"] = "package p\n\nimport \"example.com/m/deep\"\n\nfunc g() { deep.D() }\n"
	calls, _, err = scanTree(t, files, "p")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "transitive", calls, []string{"h/h.go:4"})
	files["h/h.go"] = "package h\n\nfunc Guard(f func()) {\n\tdefer func() { _ = recover() }() // mutsweep:recover-ok asserted\n\tf()\n}\n// mutsweep:recover-ok nothing here\n"
	calls, stray, err := scanTree(t, files, "p")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "waived helper", calls, nil)
	wantSites(t, "stray waiver in helper", stray, []string{"h/h.go:7"})

	// A helper directory that cannot be loaded is an error, not a clean scan.
	files["h/h.go"] = rec
	files["h/bad_test.go"] = "package h\n\nfunc (\n"
	files["p/p_test.go"] = "package p\n\nimport \"example.com/m/h\"\n\nfunc g() { h.Guard(F) }\n"
	if _, _, err := scanTree(t, files, "p"); err == nil {
		t.Error("a helper directory that does not load was read as clean")
	}

	// The same for a package production imports.
	files["h/bad_test.go"] = "package h\n"
	files["q/q.go"] = "package q\n"
	files["q/bad_test.go"] = "package q\n\nfunc (\n"
	files["p/p.go"] = "package p\n\nimport _ \"example.com/m/q\"\n\nfunc F() {}\n"
	// (The external test would reach it through the helper closure, so it goes.)
	delete(files, "p/ext_test.go")
	if _, _, err := scanTree(t, files, "p"); err == nil {
		t.Error("a production import that does not load was read as clean")
	}
}

func TestRecoverModuleLookup(t *testing.T) {
	// No module line: nothing to tell helper packages by, so the scan does not
	// answer (it used to read the own directory alone and call that clean).
	calls, _, err := scanTree(t, map[string]string{
		"go.mod": "go 1.27\n", "p/p.go": lib,
		"p/p_test.go": "package x\n\nimport \"example.com/m/h\"\n\nvar _ = h.G\n",
	}, "p")
	if err == nil || !strings.Contains(err.Error(), "no module path") || calls != nil {
		t.Fatalf("go.mod without a module line: calls %v err %v, want a refusal", calls, err)
	}

	// Any error but "absent" on the way up is an error.
	src := scanSource{
		list: diskSource.list,
		read: func(p string) ([]byte, error) {
			if filepath.Base(p) == "go.mod" {
				return nil, errors.New("denied")
			}
			return os.ReadFile(p)
		},
	}
	dir := t.TempDir()
	write(t, dir, "x.go", lib)
	if _, _, err := recoversFrom(src, dir); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Errorf("an unreadable go.mod was read as none: %v", err)
	}
	src.read = func(p string) ([]byte, error) {
		if filepath.Base(p) == "go.mod" {
			return nil, fs.ErrNotExist
		}
		return os.ReadFile(p)
	}
	if _, _, err := recoversFrom(src, dir); err != nil {
		t.Errorf("no go.mod anywhere is a clean case: %v", err)
	}
}

// sec62 F5 and F7 of the bounds: only regular files, and a bounded number and size.
func TestRecoverScanRefusesWhatItCannotReadSafely(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "x.go", lib)
	if err := os.Symlink(filepath.Join(dir, "absent"), filepath.Join(dir, "dangling_test.go")); err != nil {
		t.Skip("no symlinks:", err)
	}
	if _, _, err := recoversIn(dir); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("a dangling .go name was read as clean: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "dangling_test.go")); err != nil {
		t.Fatal(err)
	}
	// A name that is not a .go file is never looked at, whatever it is.
	if err := os.Symlink(filepath.Join(dir, "absent"), filepath.Join(dir, "notes.txt")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := recoversIn(dir); err != nil {
		t.Errorf("a non-.go name broke the scan: %v", err)
	}
	// A directory named like a source file is not one.
	if err := os.Mkdir(filepath.Join(dir, "d_test.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := recoversIn(dir); err != nil {
		t.Errorf("a directory named d_test.go broke the scan: %v", err)
	}

	oldN, oldS := maxGoFiles, maxGoFileSize
	defer func() { maxGoFiles, maxGoFileSize = oldN, oldS }()
	maxGoFiles = 0
	if _, _, err := recoversIn(dir); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("too many files: %v", err)
	}
	maxGoFiles = oldN
	maxGoFileSize = 3
	if _, _, err := recoversIn(dir); err == nil || !strings.Contains(err.Error(), "bytes") {
		t.Errorf("a file over the size bound: %v", err)
	}
}

func TestOverlayFlag(t *testing.T) {
	for _, tt := range []struct {
		words  []string
		goflag string
		want   bool
	}{
		{[]string{"go", "test", "-overlay", "o.json", "./..."}, "", true},
		{[]string{"go", "test", "--overlay=o.json"}, "", true},
		{[]string{"go", "test", "-overlay=o.json"}, "", true},
		{[]string{"go", "test", "./..."}, "-count=1 -overlay=o.json", true},
		{[]string{"go", "test", "./..."}, "-count=1", false},
		{[]string{"go", "test", "overlay"}, "", false},
		{[]string{"go", "test", "-overlays"}, "", false},
		{nil, "", false},
	} {
		if got := overlayFlag(tt.words, tt.goflag); got != tt.want {
			t.Errorf("overlayFlag(%v, %q) = %v, want %v", tt.words, tt.goflag, got, tt.want)
		}
	}
}

// sec62 F6: -overlay swaps a test after the scan; the run is refused.
func TestRunRefusesAnOverlay(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", "package x\n\nimport \"errors\"\n\nvar errNeg = errors.New(\"negative\")\n\n"+
		"func Check(n int) error {\n\tif n < 0 {\n\t\treturn errNeg\n\t}\n\treturn nil\n}\n")
	var out, errOut strings.Builder
	code := run([]string{"-dir", dir, "--", "go", "test", "-overlay", "o.json", "./..."}, &out, &errOut)
	if code != 2 || !strings.Contains(errOut.String(), "-overlay") {
		t.Errorf("exit %d, stderr %q", code, errOut.String())
	}
	t.Setenv("GOFLAGS", "-overlay=o.json")
	errOut.Reset()
	code = run([]string{"-dir", dir, "--", "go", "test", "./..."}, &out, &errOut)
	if code != 2 || !strings.Contains(errOut.String(), "-overlay") {
		t.Errorf("GOFLAGS: exit %d, stderr %q", code, errOut.String())
	}
}

// sec62 F7: the hook scans the tree that is pushed, and refuses what the sweep
// refuses.
func TestTheHookRefusesACommitWhoseTestsStopAPanic(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	test := heldTest + "\nfunc helper() {\n\tdefer func() { _ = recover() }()\n}\n"
	write(t, work, "g_test.go", test)
	gitIn(t, work, "commit", "-am", "a test that recovers")
	code, _, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 2 || !strings.Contains(why, "g_test.go:") || !strings.Contains(why, "stop a panic") {
		t.Errorf("exit %d: the hook let a commit through that the sweep refuses:\n%s", code, why)
	}
}

func TestGitSource(t *testing.T) {
	work := newPushRepo(t)
	write(t, work, "link_test.go", "x")
	if err := os.Symlink("g.go", filepath.Join(work, "ln.go")); err != nil {
		t.Skip("no symlinks:", err)
	}
	if err := os.MkdirAll(filepath.Join(work, "sub", "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, work, "sub/s.go", "package sub\n")
	write(t, work, "sub/notgo.txt", "x")
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "more")
	src := gitSource(work)

	es, err := src.list(work)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.name)
		if e.name == "ln.go" && e.regular {
			t.Error("a symlink was listed as a regular file")
		}
		if e.name == "g.go" && (!e.regular || e.size == 0) {
			t.Errorf("g.go: %+v", e)
		}
	}
	if !sameStrings(names, []string{"g.go", "g_test.go", "link_test.go", "ln.go"}) {
		t.Errorf("listed %v", names)
	}
	es, err = src.list(filepath.Join(work, "sub"))
	if err != nil || len(es) != 1 || es[0].name != "s.go" {
		t.Errorf("sub: %v %v", es, err)
	}
	if b, err := src.read(filepath.Join(work, "g.go")); err != nil || !strings.Contains(string(b), "Check") {
		t.Errorf("read g.go: %q %v", b, err)
	}
	if _, err := src.read(filepath.Join(work, "absent.go")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("an absent path: %v", err)
	}
	// A directory that is not in the commit is refused (it listed as empty
	// until the fourth security round); one that git cannot read at all is an
	// error.
	if es, err := src.list(filepath.Join(work, "nowhere")); err == nil || !strings.Contains(err.Error(), "is not a directory of the commit") {
		t.Errorf("absent directory: %v %v, want a refusal", es, err)
	}
	// The paths are inside the root, so the failure is git's and not the
	// refusal of a path outside the repository.
	notARepo := filepath.Join(t.TempDir(), "notarepo")
	gitFailed := func(err error) bool {
		return err != nil && !errors.Is(err, fs.ErrNotExist) &&
			!strings.Contains(err.Error(), "is outside the repository at") &&
			!strings.Contains(err.Error(), "is not a directory of the commit")
	}
	if _, err := gitSource(notARepo).list(notARepo); !gitFailed(err) {
		t.Errorf("a git failure was read as a listing: %v", err)
	}
	if _, err := gitSource(notARepo).read(filepath.Join(notARepo, "x")); !gitFailed(err) {
		t.Errorf("a git failure was read as an absent file: %v", err)
	}
	if _, err := gitSource(notARepo).tree(notARepo); !gitFailed(err) {
		t.Errorf("a git failure was read as a tree: %v", err)
	}
}

// A package reached twice (a diamond) is listed and read once.
func TestRecoverClosureReadsEachPackageOnce(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"p", "a", "b", "c"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, root, "go.mod", modFile)
	write(t, root, "p/p.go", "package p\n")
	write(t, root, "p/p_test.go", "package p\n\nimport (\n\t_ \"example.com/m/a\"\n\t_ \"example.com/m/b\"\n)\n")
	write(t, root, "a/a.go", "package a\n\nimport _ \"example.com/m/c\"\n")
	write(t, root, "b/b.go", "package b\n\nimport _ \"example.com/m/c\"\n")
	write(t, root, "c/c.go", "package c\n")
	listed := map[string]int{}
	src := scanSource{
		list: func(d string) ([]goEntry, error) {
			listed[filepath.Base(d)]++
			return diskSource.list(d)
		},
		read: diskSource.read,
	}
	if _, _, err := recoversFrom(src, filepath.Join(root, "p")); err != nil {
		t.Fatal(err)
	}
	if listed["c"] != 1 || listed["a"] != 1 || listed["b"] != 1 {
		t.Errorf("directories listed %v, want a, b and c once each", listed)
	}
}
