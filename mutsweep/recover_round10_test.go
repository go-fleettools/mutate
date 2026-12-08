package main

// Fourth security round of #62: what a file the build leaves out may decide
// (nothing), and what a commit that does not hold a path may answer (a refusal,
// never "absent"). Each guard is held from both sides.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// r10Dsl is a test that defers a name of a dot-imported package outside the
// module, which the scan does not read (line 10).
func r10Dsl(deferred string) string {
	return "package x\n\nimport (\n\t\"testing\"\n\n\t. \"example.org/dsl\"\n)\n\n" +
		"func TestF(t *testing.T) {\n\tdefer " + deferred + "\n\tF()\n}\n"
}

const r10Never = "//go:build never\n\n"

func r10Scan(t *testing.T, files map[string]string) []string {
	t.Helper()
	got, err := sec62Sites(t, diskSource, sec62Tree(t, files), ".")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// A declaration hides a dot-imported name only when every build holds it, in
// the package of the file that uses the name.
func TestR10OnlyAnAlwaysBuiltFileOfThePackageHidesADotImport(t *testing.T) {
	site := []string{"x_test.go:10"}
	for _, c := range []struct {
		what, name, body string
		want             []string
	}{
		{"no declaration", "", "", site},
		{"a function of an always-built file", "decl.go", "package x\n\nfunc Finish() {}\n", nil},
		{"a function of an always-built test file", "decl_test.go", "package x\n\nfunc Finish() {}\n", nil},
		{"a variable of an always-built file", "decl.go", "package x\n\nvar Finish = func() {}\n", nil},
		{"a function behind a build line", "decl.go", r10Never + "package x\n\nfunc Finish() {}\n", site},
		{"a variable behind a build line", "decl_test.go", r10Never + "package x\n\nvar Finish = func() {}\n", site},
		{"a function of a file named after a platform", "decl_plan9.go", "package x\n\nfunc Finish() {}\n", site},
		{"a function of the other package of the directory", "ext_test.go", "package x_test\n\nfunc Finish() {}\n", site},
	} {
		files := map[string]string{"go.mod": sec62Mod, "x.go": r3Panics, "x_test.go": r10Dsl("Finish()")}
		if c.name != "" {
			files[c.name] = c.body
		}
		wantSites(t, c.what, r10Scan(t, files), c.want)
	}
}

// A name the file itself declares is not a dot import's, whatever the build
// says of the file.
func TestR10ANameTheFileResolvesIsNotADotImport(t *testing.T) {
	body := r10Never + r10Dsl("finish()") + "\nfunc finish() {}\n"
	wantSites(t, "declared in the conditional file that uses it",
		r10Scan(t, map[string]string{"go.mod": sec62Mod, "x.go": r3Panics, "x_test.go": body}), nil)
}

// `defer Mk(t)()`: a function of the same name in a file the build leaves out
// does not answer for the dot import, and a callee that is no dot import is
// still read for what it returns only.
func TestR10ACalledDotImportIsJudgedBesideAHomonym(t *testing.T) {
	mk := "package x\n\nimport \"testing\"\n\nfunc Mk(*testing.T) func() { return func() {} }\n"
	base := map[string]string{"go.mod": sec62Mod, "x.go": r3Panics, "x_test.go": r10Dsl("Mk(t)()")}
	wantSites(t, "homonym behind a build line", r10Scan(t, r3Copy(base, map[string]string{"a_test.go": r10Never + mk})), []string{"x_test.go:10"})
	wantSites(t, "homonym every build holds", r10Scan(t, r3Copy(base, map[string]string{"a_test.go": mk})), nil)

	// The straight-line body of a function of the directory ran before the
	// panic: only what it returns is read, in a file with a dot import too.
	skips := "package x\n\nimport \"testing\"\n\nfunc mk(t *testing.T) func() {\n\tt.SkipNow()\n\treturn func() {}\n}\n"
	wantSites(t, "a function of the directory", r10Scan(t, map[string]string{
		"go.mod": sec62Mod, "x.go": r3Panics, "x_test.go": r10Dsl("mk(t)()"), "h_test.go": skips,
	}), nil)
}

// Production "uses" a function only from a file every build holds: a use
// written in a file the build leaves out takes no site away.
func TestR10AUseInAFileTheBuildLeavesOutKeepsTheSite(t *testing.T) {
	guard := "package x\n\nfunc guard() {\n\tdefer func() {\n\t\trecover()\n\t}()\n\tF()\n}\n"
	test := "package x\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tF()\n}\n"
	use := "package x\n\n// Use calls it.\nfunc Use() {\n\tguard()\n}\n"
	site := []string{"guard.go:5"}
	for _, c := range []struct {
		what, name, body string
		want             []string
	}{
		{"no use", "", "", site},
		{"a use every build holds", "use.go", use, nil},
		{"a use behind a build line", "use.go", r10Never + use, site},
		{"a use in a file named after a platform", "use_plan9.go", use, site},
	} {
		files := map[string]string{"go.mod": sec62Mod, "x.go": r3Panics, "guard.go": guard, "x_test.go": test}
		if c.name != "" {
			files[c.name] = c.body
		}
		wantSites(t, c.what, r10Scan(t, files), c.want)
	}
}

func r10Outside(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil || errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "is outside the repository at") {
		t.Errorf("%s: got %v, want the refusal of a path outside the repository", what, err)
	}
}

// The commit says nothing of a path outside the repository: every reader
// refuses it, and "no go.mod above" is never concluded from it.
func TestR10APathOutsideTheRepositoryIsRefusedNotAbsent(t *testing.T) {
	top := sec62Tree(t, map[string]string{
		"go.mod":     sec62Mod,
		"r/x.go":     r3Panics,
		"r/..x/a.go": "package a\n",
		"r/sub/b.go": "package sub\n",
	})
	root := filepath.Join(top, "r")
	sec62Commit(t, root)
	src := gitSource(root)

	_, err := src.read(filepath.Join(top, "go.mod"))
	r10Outside(t, "read, one directory up", err)
	_, err = src.read(filepath.Join(filepath.Dir(top), "go.mod"))
	r10Outside(t, "read, two directories up", err)
	_, err = src.list(top)
	r10Outside(t, "list, the directory above", err)
	_, err = src.list(filepath.Dir(top))
	r10Outside(t, "list, two directories up", err)
	_, err = src.tree(top)
	r10Outside(t, "tree, the directory above", err)
	_, err = src.tree(filepath.Dir(top))
	r10Outside(t, "tree, two directories up", err)
	_, _, err = moduleOf(src, filepath.Join(root, "sub"))
	r10Outside(t, "moduleOf, go.mod above the repository", err)
	if _, _, err := recoversFrom(src, root); err == nil || !strings.Contains(err.Error(), "is outside the repository at") {
		t.Errorf("scan with the go.mod above the repository: got %v, want a refusal", err)
	}
	// A root that is not absolute places no absolute path.
	_, err = gitSource("not-absolute").read(filepath.Join(top, "go.mod"))
	r10Outside(t, "read, relative root", err)
	_, err = gitSource("not-absolute").list(top)
	r10Outside(t, "list, relative root", err)
	_, err = gitSource("not-absolute").tree(top)
	r10Outside(t, "tree, relative root", err)

	// Inside the repository nothing changed: an absent file is absent, and a
	// directory whose name merely begins with two dots is read.
	if _, err := src.read(filepath.Join(root, "go.mod")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("read of an absent file of the commit: got %v, want fs.ErrNotExist", err)
	}
	if es, err := src.list(filepath.Join(root, "..x")); err != nil || len(es) != 1 || es[0].name != "a.go" {
		t.Errorf("list of ..x: got %v %v, want a.go", es, err)
	}
	if b, err := src.read(filepath.Join(root, "..x", "a.go")); err != nil || string(b) != "package a\n" {
		t.Errorf("read of ..x/a.go: got %q %v", b, err)
	}
	if dirs, err := src.tree(root); err != nil || len(dirs) == 0 {
		t.Errorf("tree of the root: got %v %v", dirs, err)
	}
}

// A directory the commit does not hold is refused, not listed as empty: an
// import that spells a directory in another case is built where the file
// system folds case.
func TestR10ADirectoryTheCommitDoesNotHoldIsRefused(t *testing.T) {
	uses := "package x\n\nimport (\n\t\"testing\"\n\n\t\"example.com/m/Help\"\n)\n\n" +
		"func TestF(t *testing.T) {\n\thelp.Run(t, F)\n}\n"
	root := r10Commit(t, map[string]string{
		"go.mod":          sec62Mod,
		"x.go":            r3Panics,
		"x_test.go":       uses,
		"help/help.go":    r3Run,
		"docs/readme.txt": "text\n",
	})
	src := gitSource(root)
	const refusal = "is not a directory of the commit"
	if es, err := src.list(filepath.Join(root, "Help")); err == nil || !strings.Contains(err.Error(), refusal) {
		t.Errorf("list of a directory spelled in another case: got %v %v, want a refusal", es, err)
	}
	if es, err := src.list(filepath.Join(root, "nowhere", "deep")); err == nil || !strings.Contains(err.Error(), refusal) {
		t.Errorf("list of an absent directory: got %v %v, want a refusal", es, err)
	}
	if es, err := src.list(filepath.Join(root, "docs")); err != nil || len(es) != 0 {
		t.Errorf("list of a directory with no .go file: got %v %v, want none and no error", es, err)
	}
	if es, err := src.list(filepath.Join(root, "help")); err != nil || len(es) != 1 {
		t.Errorf("list of help: got %v %v, want one file", es, err)
	}
	if es, err := src.list(root); err != nil || len(es) != 2 {
		t.Errorf("list of the root: got %v %v, want two files", es, err)
	}
	if got, err := sec62Sites(t, src, root, "."); err == nil || !strings.Contains(err.Error(), refusal) {
		t.Errorf("scan of an import spelled in another case: got %v %v, want a refusal", got, err)
	}
}

// Two directories or two .go files of the commit that differ by case only are
// one where the file system folds case: the commit is refused. Other files are
// not this scan's to judge.
func TestR10PathsThatDifferByCaseOnlyAreRefused(t *testing.T) {
	const refusal = "which differ by case only"
	for _, c := range []struct {
		what    string
		files   []string
		refused bool
	}{
		{"two directories with .go files", []string{"go.mod", "Help/doc.go", "help/help.go"}, true},
		{"two directories without", []string{"x.go", "Docs/a.txt", "docs/b.txt"}, true},
		{"two .go files of one directory", []string{"A.go", "a.go"}, true},
		{"two other files of one directory", []string{"x.go", "README.md", "readme.md"}, false},
		{"none", []string{"x.go", "help/help.go"}, false},
	} {
		files := map[string]string{}
		for _, n := range c.files {
			files[n] = "package p\n"
		}
		root := r10Commit(t, files)
		for name, call := range map[string]func(scanSource) error{
			"list": func(s scanSource) error { _, err := s.list(root); return err },
			"read": func(s scanSource) error {
				_, err := s.read(filepath.Join(root, "absent.go"))
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			},
			"tree": func(s scanSource) error { _, err := s.tree(root); return err },
		} {
			err := call(gitSource(root))
			if c.refused && (err == nil || !strings.Contains(err.Error(), refusal)) {
				t.Errorf("%s, %s: got %v, want a refusal", c.what, name, err)
			}
			if !c.refused && err != nil {
				t.Errorf("%s, %s: got %v, want no error", c.what, name, err)
			}
		}
	}
}

// r10Commit makes a repository whose HEAD holds the files, written to the
// index directly: the commit can then hold what the file system of the machine
// running the test would fold (Help and help).
func r10Commit(t *testing.T, files map[string]string) string {
	t.Helper()
	root := sec62Tree(t, map[string]string{})
	gitIn(t, root, "init", "-b", "main", root)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	blob := filepath.Join(t.TempDir(), "blob")
	for _, n := range names {
		if err := os.WriteFile(blob, []byte(files[n]), 0o644); err != nil {
			t.Fatal(err)
		}
		sha := strings.TrimSpace(gitIn(t, root, "hash-object", "-w", blob))
		gitIn(t, root, "-c", "core.ignorecase=false", "update-index", "--add", "--cacheinfo", "100644,"+sha+","+n)
	}
	gitIn(t, root, "-c", "core.ignorecase=false", "commit", "-m", "tree")
	return root
}
