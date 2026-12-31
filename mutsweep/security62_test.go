package main

// Security review of go-fleettools/mutate#62 at
// 13933961e894625b786c054be27bb5bde2e84034. Every test here states a defect and
// FAILS on that head. Not committed: it is the reviewer's evidence.
//
// Two kinds of test:
//   - scan tests: a tree whose tests stop a panic, which the recover() scan
//     reports clean (or reads without refusing);
//   - probes: a real `go test` of a module whose only test dies by a nil
//     dereference, read by classify(): the scan is clean AND the verdict is
//     "caught", the pair the pull request exists to make impossible.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const sec62Mod = "module example.com/m\n\ngo 1.24\n"

// sec62Help is a test-helper package of the module that recovers (line 7).
const sec62Help = "package help\n\nimport \"testing\"\n\n// Catch stops a panic.\nfunc Catch(t *testing.T) {\n" +
	"\tif r := recover(); r != nil {\n\t\tt.Errorf(\"panicked: %v\", r)\n\t}\n}\n"

// sec62UsesHelp is a test of package x that defers the helper.
const sec62UsesHelp = "package x\n\nimport (\n\t\"testing\"\n\n\t\"example.com/m/help\"\n)\n\n" +
	"func TestF(t *testing.T) {\n\tdefer help.Catch(t)\n\tF()\n}\n"

func sec62Tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for n, body := range files {
		p := filepath.Join(root, filepath.FromSlash(n))
		if e := os.MkdirAll(filepath.Dir(p), 0o755); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, []byte(body), 0o644); e != nil {
			t.Fatal(e)
		}
	}
	return root
}

func sec62Sites(t *testing.T, src scanSource, root, dir string) ([]string, error) {
	t.Helper()
	calls, _, err := recoversFrom(src, filepath.Join(root, filepath.FromSlash(dir)))
	var out []string
	for _, x := range calls {
		r, _ := filepath.Rel(root, x.file)
		out = append(out, filepath.ToSlash(r)+":"+itoa(x.line))
	}
	return out, err
}

// sec62Go runs the go command in dir with a neutral environment.
func sec62Go(dir string, env []string, args ...string) (string, error) {
	c := exec.Command("go", args...)
	c.Dir = dir
	c.Env = append(append(os.Environ(), "GOFLAGS=", "GOWORK=off", "GOTRACEBACK="), env...)
	out, err := c.CombinedOutput()
	return string(out), err
}

func sec62Commit(t *testing.T, root string) {
	t.Helper()
	gitIn(t, root, "init", "-b", "main", root)
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-m", "tree")
}

// F1 (HIGH). -run-in tells the user to run `go test ./...` from the MODULE ROOT
// so that tests living in other packages hold the guard (guards.go:110-113). The
// scan reads the swept directory and the helper packages ITS tests import
// (recover.go:304-326): a recovering test of another package, run by the same
// command, is never opened. The limit is not in WHAT IS NOT SEEN.
func TestSec62RecoverInAnotherPackagesTestsIsSeen(t *testing.T) {
	root := sec62Tree(t, map[string]string{
		"go.mod":      sec62Mod,
		"a/a.go":      "package a\n\nfunc F() {}\n",
		"a/a_test.go": "package a\n\nimport \"testing\"\n\nfunc TestNothing(t *testing.T) {}\n",
		"b/b_test.go": "package b\n\nimport (\n\t\"testing\"\n\n\t\"example.com/m/a\"\n)\n\nfunc TestF(t *testing.T) {\n" +
			"\tdefer func() {\n\t\tif r := recover(); r != nil {\n\t\t\tt.Errorf(\"panicked: %v\", r)\n\t\t}\n\t}()\n\ta.F()\n}\n",
	})
	got, err := sec62Sites(t, diskSource, root, "a")
	if err != nil {
		t.Fatal(err)
	}
	// A fix may instead refuse a command whose packages reach beyond what was
	// scanned; either way this tree must not come back clean.
	wantSites(t, "sweep of a/ run with `go test ./...` at the module root", got, []string{"b/b_test.go:11"})
}

// F2 (MEDIUM). go.mod accepts the block form of the module directive; moduleOf
// (recover.go:519-522) reads the path as "(" and no import is local any more, so
// no helper package is scanned.
func TestSec62ModuleDirectiveInBlockForm(t *testing.T) {
	files := map[string]string{
		"go.mod":       "module (\n\texample.com/m\n)\n\ngo 1.24\n",
		"x.go":         lib,
		"x_test.go":    sec62UsesHelp,
		"help/help.go": sec62Help,
	}
	root := sec62Tree(t, files)
	if out, err := sec62Go(root, nil, "list", "-m"); err != nil || strings.TrimSpace(out) != "example.com/m" {
		t.Skipf("premise not met, the toolchain does not read the block form: %v %s", err, out)
	}
	if out, err := sec62Go(root, nil, "vet", "./..."); err != nil {
		t.Skipf("premise not met, the module does not build: %v %s", err, out)
	}
	got, err := sec62Sites(t, diskSource, root, ".")
	if err != nil {
		return // a refusal is a fix too
	}
	wantSites(t, "block-form module directive", got, []string{"help/help.go:7"})
}

// F3 (MEDIUM). Rule 1: nothing exempts a site by a fact the build may not agree
// with. A non-test file the build EXCLUDES (//go:build ignore) that imports the
// helper package puts it in the "production" closure (recover.go:579-586), and
// the helper is exempt.
func TestSec62BuildExcludedFileDoesNotMakeAHelperProduction(t *testing.T) {
	root := sec62Tree(t, map[string]string{
		"go.mod":       sec62Mod,
		"x.go":         lib,
		"tools.go":     "//go:build ignore\n\npackage x\n\nimport _ \"example.com/m/help\"\n",
		"x_test.go":    sec62UsesHelp,
		"help/help.go": sec62Help,
	})
	got, err := sec62Sites(t, diskSource, root, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "helper imported by a build-excluded file", got, []string{"help/help.go:7"})
}

// F4 (MEDIUM). A read that fails must refuse. A non-test file of a HELPER package
// that does not parse is skipped (recover.go:287-292) and the scan answers clean
// about a package it read in part. On the push gate the blob is what git stores,
// not what the checkout builds (a git-lfs pointer, a clean/smudge filter).
func TestSec62HelperFileThatDoesNotParseRefuses(t *testing.T) {
	root := sec62Tree(t, map[string]string{
		"go.mod":        sec62Mod,
		"x.go":          lib,
		"x_test.go":     sec62UsesHelp,
		"help/doc.go":   "package help\n",
		"help/catch.go": "version https://git-lfs.github.com/spec/v1\noid sha256:0\nsize 180\n",
	})
	sec62Commit(t, root)
	for name, src := range map[string]scanSource{"disk": diskSource, "push gate": gitSource(root)} {
		if got, err := sec62Sites(t, src, root, "."); err == nil {
			t.Errorf("%s: a helper package with an unreadable file was reported clean (sites %v)", name, got)
		}
	}
}

// F5 (MEDIUM, push gate). Rule 4: every read is bounded, go.mod included.
// gitSource.read (recover.go:635-645) checks neither the mode nor the size.
// (a) go.mod committed as a symbolic link: `git show` returns the link's target
// text, no module line is found, and the helper packages are not scanned, while
// the toolchain follows the link and builds. (b) a go.mod blob of any size is read.
func TestSec62PushGateReadsGoModBounded(t *testing.T) {
	t.Run("symbolic link", func(t *testing.T) {
		root := sec62Tree(t, map[string]string{
			"real.mod":     sec62Mod,
			"x.go":         lib,
			"x_test.go":    sec62UsesHelp,
			"help/help.go": sec62Help,
		})
		if err := os.Symlink("real.mod", filepath.Join(root, "go.mod")); err != nil {
			t.Skip("no symbolic links here:", err)
		}
		if out, err := sec62Go(root, nil, "vet", "./..."); err != nil {
			t.Skipf("premise not met, the toolchain does not build through a linked go.mod: %v %s", err, out)
		}
		sec62Commit(t, root)
		disk, err := sec62Sites(t, diskSource, root, ".")
		if err != nil {
			t.Fatal(err)
		}
		wantSites(t, "control, the same tree on disk", disk, []string{"help/help.go:7"})
		got, err := sec62Sites(t, gitSource(root), root, ".")
		if err != nil {
			return // a refusal is a fix
		}
		wantSites(t, "the commit, as the push gate reads it", got, []string{"help/help.go:7"})
	})
	t.Run("size", func(t *testing.T) {
		root := sec62Tree(t, map[string]string{
			"go.mod":    sec62Mod + "// " + strings.Repeat("x", 4096) + "\n",
			"x.go":      lib,
			"x_test.go": "package x\n",
		})
		sec62Commit(t, root)
		old := maxGoFileSize
		maxGoFileSize = 1024
		t.Cleanup(func() { maxGoFileSize = old })
		if _, err := sec62Sites(t, diskSource, root, "."); err == nil {
			t.Fatal("control: the disk scan must refuse a go.mod over the bound")
		}
		if _, err := sec62Sites(t, gitSource(root), root, "."); err == nil {
			t.Error("the push gate read a go.mod over the bound the disk scan refuses")
		}
	})
}

// F6 (MEDIUM). Rule 3: a command this tool cannot read is refused. Only -overlay
// is (recover.go:676). The words below change which sources, which module file or
// which program the run uses, or what the run prints, and all are vouched for.
func TestSec62CommandThatChangesTheRunIsRefused(t *testing.T) {
	root := sec62Tree(t, map[string]string{"go.mod": sec62Mod, "x.go": lib})
	for _, cmd := range [][]string{
		{"go", "test", "-modfile=alt.mod", "./..."},
		{"env", "GOFLAGS=-modfile=alt.mod", "go", "test", "./..."},
		{"go", "test", "-toolexec=./swap", "./..."},
		{"go", "test", "-exec=./quiet", "./..."},
		{"env", "GOTRACEBACK=none", "go", "test", "./..."},
	} {
		if why := buildRefusal(cmd, root); why == "" {
			t.Errorf("vouched for: %s", strings.Join(cmd, " "))
		}
	}
}

const sec62Prod = "package a\n\ntype T struct{ N int }\n\n// F with its nil guard deleted: the mutant.\nfunc F(p *T) int { return p.N }\n"

func sec62Test(imports, extra, prelude string) string {
	return "package a\n\nimport (\n\t\"testing\"\n" + imports + ")\n\n" + extra +
		"func TestF(t *testing.T) {\n" + prelude + "\tif F(nil) != 0 {\n\t\tt.Fatal(\"want 0\")\n\t}\n}\n"
}

// sec62Probe runs the suite of a module whose package a holds the mutant, and
// returns the sites the scan of a/ reports and the verdict classify() gives.
func sec62Probe(t *testing.T, files map[string]string, env ...string) (sites []string, v verdict, out string) {
	t.Helper()
	files["go.mod"] = sec62Mod
	files["a/a.go"] = sec62Prod
	root := sec62Tree(t, files)
	sites, err := sec62Sites(t, diskSource, root, "a")
	if err != nil {
		return []string{"refused: " + err.Error()}, "", ""
	}
	out, runErr := sec62Go(root, env, "test", "-count=1", "-timeout=90s", "./...")
	if runErr == nil {
		t.Fatalf("the suite is green on the mutant:\n%s", out)
	}
	v, _ = classify([]byte(out), false)
	return sites, v, out
}

// F7. The mutant dies by a nil dereference in every case. The scan reports no
// site and the verdict is "caught". Each is the neighbour of a site rule 2 names:
// the same act (ending the goroutine or the process while it panics, or hiding
// the trace panic.go needs) reached without a `defer` of a function of the
// directory.
func TestSec62PanicDeathReadAsCaughtWithACleanScan(t *testing.T) {
	if _, v, out := sec62Probe(t, map[string]string{"a/a_test.go": sec62Test("", "", "")}); v != caughtByPanic {
		t.Fatalf("control: a plain test must read %q, got %q\n%s", caughtByPanic, v, out)
	}
	for _, tt := range []struct {
		name  string
		files map[string]string
		env   []string
	}{
		{name: "os.Exit in t.Cleanup", files: map[string]string{
			"a/a_test.go": sec62Test("\t\"os\"\n", "", "\tt.Cleanup(func() { os.Exit(1) })\n"),
		}},
		{name: "os.Exit through a function value in a defer", files: map[string]string{
			"a/a_test.go": sec62Test("\t\"os\"\n", "", "\texit := os.Exit\n\tdefer func() { exit(1) }()\n"),
		}},
		{name: "deferred fail-now of a helper package", files: map[string]string{
			"a/a_test.go": sec62Test("\n\t\"example.com/m/help\"\n", "", "\tdefer help.Stop(t)\n"),
			"help/help.go": "package help\n\nimport \"testing\"\n\n// Stop ends the test.\nfunc Stop(t *testing.T) {\n" +
				"\tif t.Failed() {\n\t\treturn\n\t}\n\tt.Errorf(\"stopped\")\n\tt.FailNow()\n}\n",
		}},
		{name: "traceback silenced by the command's env", env: []string{"GOTRACEBACK=none"}, files: map[string]string{
			"a/a_test.go": sec62Test("", "", ""),
		}},
		{name: "recover in another package's test", files: map[string]string{
			"a/a_test.go": "package a\n\nimport \"testing\"\n\nfunc TestNothing(t *testing.T) {}\n",
			"b/b_test.go": "package b\n\nimport (\n\t\"testing\"\n\n\t\"example.com/m/a\"\n)\n\nfunc TestF(t *testing.T) {\n" +
				"\tdefer func() {\n\t\tif r := recover(); r != nil {\n\t\t\tt.Errorf(\"panicked: %v\", r)\n\t\t}\n\t}()\n" +
				"\tif a.F(nil) != 0 {\n\t\tt.Fatal(\"want 0\")\n\t}\n}\n",
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sites, v, out := sec62Probe(t, tt.files, tt.env...)
			if len(sites) > 0 {
				return // refused: the scan saw it
			}
			if v != caughtByPanic {
				t.Errorf("the scan is clean and a nil-dereference death reads %q, want a refusal or %q\n%s", v, caughtByPanic, out)
			}
		})
	}
}
