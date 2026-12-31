package main

// Security review, round 3, of go-fleettools/mutate#62 at
// 247d0ad77aaacdab973b765977337234ed8fb39f. Reviewer's evidence, not committed.
// Copy into mutsweep/ to run. Each test states a defect and FAILS on that head;
// each has a control showing the same tree is reported when the decoy is absent,
// and a toolchain premise (skipped, not passed, when the go command disagrees).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// r3Panics is a library whose function dies by a nil dereference.
const r3Panics = "package x\n\nfunc F() {\n\tvar p *int\n\t*p = 1\n}\n"

// r3Run is a helper package: Run stops the panic of f through an unexported
// function (recover on line 12).
const r3Run = "package help\n\nimport \"testing\"\n\n// Run runs f and reports a panic as a failure.\n" +
	"func Run(t *testing.T, f func()) {\n\tdefer catch(t)\n\tf()\n}\n\n" +
	"func catch(t *testing.T) {\n\tif r := recover(); r != nil {\n\t\tt.Errorf(\"panicked: %v\", r)\n\t}\n}\n"

const r3UsesRun = "package x\n\nimport (\n\t\"testing\"\n\n\t\"example.com/m/help\"\n)\n\n" +
	"func TestF(t *testing.T) {\n\thelp.Run(t, F)\n}\n"

func r3Copy(m map[string]string, more map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = v
	}
	for k, v := range more {
		out[k] = v
	}
	return out
}

// r3Stopped runs the real `go test` and reports whether the nil dereference was
// stopped: the test FAILS by name and the process does not die of the panic.
func r3Stopped(t *testing.T, root string) bool {
	t.Helper()
	out, _ := sec62Go(root, nil, "test", "-count=1", ".")
	t.Logf("go test:\n%s", out)
	return strings.Contains(out, "--- FAIL: TestF") && !strings.Contains(out, "[recovered]") &&
		!strings.Contains(out, "goroutine ")
}

// A (HIGH). INVARIANT 1: nothing exempts a site by a fact the build may not
// agree with. isField (recover.go:935-950) type-checks EVERY file of the
// directory, build-excluded ones included; the first declaration of a name wins.
// A `//go:build never` file that declares the receiver's type as a struct with a
// FailNow FIELD turns `defer x.FailNow()` (the real x is a *testing.T) into a
// field selection, and sites (recover.go:890, :900) and reach.selector
// (recover.go:1104) drop it.
func TestSec62R3BuildExcludedDeclarationDoesNotMakeAFailNowAField(t *testing.T) {
	base := map[string]string{
		"go.mod": sec62Mod,
		"x.go":   r3Panics,
		"x_test.go": "package x\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n" +
			"\tvar x tb = t\n\tdefer x.FailNow()\n\tF()\n}\n",
		"z_test.go": "package x\n\nimport \"testing\"\n\ntype tb = *testing.T\n",
	}
	ctl := sec62Tree(t, base)
	got, err := sec62Sites(t, diskSource, ctl, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "control, no decoy", got, []string{"x_test.go:7"})

	root := sec62Tree(t, r3Copy(base, map[string]string{
		"a_test.go": "//go:build never\n\npackage x\n\ntype tb struct{ FailNow func() }\n",
	}))
	if !r3Stopped(t, root) {
		t.Skip("premise not met: the toolchain does not stop the panic here")
	}
	got, err = sec62Sites(t, diskSource, root, ".")
	if err != nil {
		return // a refusal is a fix
	}
	wantSites(t, "with a build-excluded decoy declaration", got, []string{"x_test.go:7"})
}

// B (MEDIUM). unconditional (recover.go:442-453) calls "always built" files the
// go command never builds: a name starting with `_` or `.`, and GOARCH suffixes
// absent from goosArch (recover.go:431-438; go/build knows more). Such a file
// importing the helper package moves it from `helpers` (read whole) to `shared`
// (read by use, recover.go:765-774, :809), and the recovering function is exempt.
func TestSec62R3NeverBuiltFileDoesNotMakeAHelperShared(t *testing.T) {
	base := map[string]string{
		"go.mod":       sec62Mod,
		"x.go":         r3Panics,
		"x_test.go":    r3UsesRun,
		"help/help.go": r3Run,
	}
	ctl := sec62Tree(t, base)
	got, err := sec62Sites(t, diskSource, ctl, ".")
	if err != nil {
		t.Fatal(err)
	}
	wantSites(t, "control, no decoy", got, []string{"help/help.go:12"})

	decoy := "package x\n\nimport _ \"example.com/m/help\"\n"
	for _, name := range []string{"_tools.go", ".tools.go", "tools_sparc.go", "tools_armbe.go", "tools_mips64p32.go"} {
		t.Run(name, func(t *testing.T) {
			root := sec62Tree(t, r3Copy(base, map[string]string{name: decoy}))
			if out, err := sec62Go(root, nil, "list", "-f", "{{.GoFiles}}{{.IgnoredGoFiles}}", "."); err != nil ||
				strings.Contains(strings.SplitN(out, "]", 2)[0], name) {
				t.Skipf("premise not met: the toolchain builds %s: %v %s", name, err, out)
			}
			if !r3Stopped(t, root) {
				t.Skip("premise not met: the panic is not stopped")
			}
			got, err := sec62Sites(t, diskSource, root, ".")
			if err != nil {
				return // a refusal is a fix
			}
			wantSites(t, "helper imported by the never-built "+name, got, []string{"help/help.go:12"})
		})
	}
}

// C (MEDIUM). modulePath (recover.go:1237-1273) splits on spaces; the modfile
// lexer makes `(` a token of its own. `verb(` opens a block for the toolchain
// and not for the scan, which then reads an inner line starting with `module`
// as the module directive: no import is local, no helper is read.
func TestSec62R3BlockOpenedWithoutASpace(t *testing.T) {
	for name, mod := range map[string]string{
		"exclude": "exclude(\n\tmodule v1.0.0\n)\n\nmodule example.com/m\n\ngo 1.24\n",
	} {
		t.Run(name, func(t *testing.T) {
			root := sec62Tree(t, map[string]string{
				"go.mod":       mod,
				"x.go":         r3Panics,
				"x_test.go":    r3UsesRun,
				"help/help.go": r3Run,
			})
			if out, err := sec62Go(root, nil, "list", "-m"); err != nil || strings.TrimSpace(out) != "example.com/m" {
				t.Skipf("premise not met, the toolchain does not read this go.mod: %v %s", err, out)
			}
			if !r3Stopped(t, root) {
				t.Skip("premise not met: the panic is not stopped")
			}
			p, ok := modulePath(mod)
			t.Logf("modulePath = %q, %v", p, ok)
			got, err := sec62Sites(t, diskSource, root, ".")
			if err != nil {
				return // a refusal is a fix
			}
			wantSites(t, "go.mod with `"+name+"(`", got, []string{"help/help.go:12"})
		})
	}
}

// D (MEDIUM, push gate). The helper package is a directory SYMBOLIC LINK in the
// commit. The toolchain imports through it; gitSource (recover.go:1340-1354)
// finds no file under that path and answers clean, where the disk scan follows
// the link.
func TestSec62R3HelperBehindADirectoryLink(t *testing.T) {
	root := sec62Tree(t, map[string]string{
		"go.mod":             sec62Mod,
		"x.go":               r3Panics,
		"x_test.go":          r3UsesRun,
		"testdata/h/help.go": r3Run,
	})
	if err := os.Symlink(filepath.Join("testdata", "h"), filepath.Join(root, "help")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if !r3Stopped(t, root) {
		t.Skip("premise not met: the toolchain does not import through a directory link")
	}
	sec62Commit(t, root)
	disk, derr := sec62Sites(t, diskSource, root, ".")
	t.Logf("disk scan: %v %v", disk, derr)
	got, err := sec62Sites(t, gitSource(root), root, ".")
	if err != nil {
		return // a refusal is a fix
	}
	if len(got) == 0 {
		t.Errorf("push gate: a helper behind a directory link was reported clean")
	}
	if derr == nil && len(disk) == 0 {
		t.Errorf("disk: a helper behind a directory link was reported clean")
	}
}
