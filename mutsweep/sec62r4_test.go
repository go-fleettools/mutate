package main

// Security review, round 4, of go-fleettools/mutate#62 at
// e5dfb8337cf8e6c5554c801d22fc40337b92f5f8. Reviewer's evidence, not committed.
// Copy into mutsweep/ to run. Each test states a defect and FAILS on that head;
// each has a control (the same tree is reported when the decoy is absent) and a
// toolchain premise (skipped, not passed, when the go command disagrees).

import (
	"os"
	"path/filepath"
	"testing"
)

// r4Bail is a helper package whose function ends the goroutine.
const r4Bail = "package help\n\nimport \"testing\"\n\n// Bail ends the test.\n" +
	"func Bail(t *testing.T) {\n\tt.FailNow()\n}\n\n" +
	"// Mk returns what ends the test.\nfunc Mk(t *testing.T) func() {\n\treturn t.FailNow\n}\n"

func r4Dot(deferred string) string {
	return "package x\n\nimport (\n\t\"testing\"\n\n\t. \"example.com/m/help\"\n)\n\n" +
		"func TestF(t *testing.T) {\n\tdefer " + deferred + "\n\tF()\n}\n"
}

// A. Neighbour of round-3 finding 1 (a build-excluded file decides). The reach
// walk follows a dot import only for a name no file of the directory declares
// (recover.go:1179, and :1162 before it); the directory's names and functions
// come from EVERY file, build-excluded ones included (parse, recover.go:532-579).
func TestSec62R4BuildExcludedDeclarationDoesNotShadowADotImport(t *testing.T) {
	for _, c := range []struct{ name, deferred, decoy string }{
		{"a call", "Bail(t)", "func Bail(*testing.T) {}\n"},
		{"a call of a result", "Mk(t)()", "func Mk(*testing.T) func() { return func() {} }\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := map[string]string{
				"go.mod":       sec62Mod,
				"x.go":         r3Panics,
				"x_test.go":    r4Dot(c.deferred),
				"help/help.go": r4Bail,
			}
			ctl := sec62Tree(t, base)
			got, err := sec62Sites(t, diskSource, ctl, ".")
			if err != nil {
				t.Fatal(err)
			}
			wantSites(t, "control, no decoy", got, []string{"x_test.go:10"})

			root := sec62Tree(t, r3Copy(base, map[string]string{
				"a_test.go": "//go:build never\n\npackage x\n\nimport \"testing\"\n\n" + c.decoy,
			}))
			if !r3Stopped(t, root) {
				t.Skip("premise not met: the toolchain does not stop the panic here")
			}
			got, err = sec62Sites(t, diskSource, root, ".")
			if err != nil {
				return // a refusal is a fix
			}
			wantSites(t, "with a build-excluded decoy declaration", got, []string{"x_test.go:10"})
		})
	}
}

// B (push gate). The go.mod is ABOVE the repository root (a repository nested in
// a larger module). gitSource answers "does not exist" for every path outside
// the commit, so moduleOf (recover.go:1231-1248) ends with "no module" and the
// helper packages are never read; the disk scan finds the go.mod.
func TestSec62R4GoModAboveTheRepository(t *testing.T) {
	uses := "package x\n\nimport (\n\t\"testing\"\n\n\t\"example.com/m/r/help\"\n)\n\n" +
		"func TestF(t *testing.T) {\n\thelp.Run(t, F)\n}\n"
	top := sec62Tree(t, map[string]string{
		"go.mod":         sec62Mod,
		"r/x.go":         r3Panics,
		"r/x_test.go":    uses,
		"r/help/help.go": r3Run,
	})
	root := filepath.Join(top, "r")
	if !r3Stopped(t, root) {
		t.Skip("premise not met: the toolchain does not stop the panic here")
	}
	sec62Commit(t, root)
	disk, derr := sec62Sites(t, diskSource, root, ".")
	if derr != nil {
		t.Fatal(derr)
	}
	wantSites(t, "control, disk", disk, []string{"help/help.go:12"})
	got, err := sec62Sites(t, gitSource(root), root, ".")
	if err != nil {
		return // a refusal is a fix
	}
	wantSites(t, "push gate, go.mod above the repository", got, []string{"help/help.go:12"})
}

// C (push gate, case-insensitive file systems). The import path spells the
// helper directory in another case. Where the file system folds case the
// toolchain builds it and the disk scan reads it; the commit's listing is
// compared byte for byte (recover.go:1458-1460).
func TestSec62R4HelperSpelledInAnotherCase(t *testing.T) {
	uses := "package x\n\nimport (\n\t\"testing\"\n\n\t\"example.com/m/Help\"\n)\n\n" +
		"func TestF(t *testing.T) {\n\thelp.Run(t, F)\n}\n"
	root := sec62Tree(t, map[string]string{
		"go.mod":       sec62Mod,
		"x.go":         r3Panics,
		"x_test.go":    uses,
		"help/help.go": r3Run,
	})
	if _, err := os.Stat(filepath.Join(root, "Help", "help.go")); err != nil {
		t.Skip("this file system does not fold case")
	}
	if !r3Stopped(t, root) {
		t.Skip("premise not met: the toolchain does not build an import spelled in another case")
	}
	sec62Commit(t, root)
	disk, derr := sec62Sites(t, diskSource, root, ".")
	t.Logf("disk scan: %v %v", disk, derr)
	got, err := sec62Sites(t, gitSource(root), root, ".")
	if err != nil {
		return // a refusal is a fix
	}
	if len(got) == 0 {
		t.Errorf("push gate: a helper spelled in another case was reported clean")
	}
	if derr == nil && len(disk) == 0 {
		t.Errorf("disk: a helper spelled in another case was reported clean")
	}
}
