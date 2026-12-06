package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// scan writes files into a fresh directory and returns what recoversIn says, as
// "name:line" strings.
func scan(t *testing.T, files map[string]string) (calls, stray []string) {
	t.Helper()
	dir := t.TempDir()
	for n, body := range files {
		write(t, dir, n, body)
	}
	c, s, err := recoversIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range c {
		calls = append(calls, filepath.Base(x.file)+":"+itoa(x.line))
	}
	for _, x := range s {
		stray = append(stray, filepath.Base(x.file)+":"+itoa(x.line))
	}
	return calls, stray
}

func itoa(n int) string { return site{"", n}.String()[1:] }

func same(got, want []string) bool {
	return strings.Join(got, ",") == strings.Join(want, ",")
}

const lib = "package x\n\nfunc F() {}\n"

func TestRecoverInATestIsFound(t *testing.T) {
	const helper = "package x\n\nimport \"testing\"\n\nfunc guard(t *testing.T, f func()) {\n" +
		"\tdefer func() {\n\t\tif r := recover(); r != nil {\n\t\t\tt.Errorf(\"%v\", r)\n\t\t}\n\t}()\n\tf()\n}\n"
	for _, tt := range []struct {
		name  string
		files map[string]string
		calls []string
		stray []string
	}{
		{"internal test", map[string]string{"x.go": lib, "x_test.go": helper}, []string{"x_test.go:7"}, nil},
		{"external test package", map[string]string{"x.go": lib,
			"x_test.go": strings.Replace(helper, "package x", "package x_test", 1)}, []string{"x_test.go:7"}, nil},
		{"parenthesised", map[string]string{"x.go": lib,
			"x_test.go": "package x\n\nfunc g() {\n\t_ = (recover)()\n}\n"}, []string{"x_test.go:4"}, nil},
		{"not a test file", map[string]string{"x.go": "package x\n\nfunc F() { _ = recover() }\n"}, nil, nil},
		{"no recover", map[string]string{"x.go": lib, "x_test.go": "package x\n\nfunc g() {}\n"}, nil, nil},
		{"a method named recover is not the builtin", map[string]string{"x.go": lib,
			"x_test.go": "package x\n\ntype s struct{}\n\nfunc (s) recover() {}\n\nfunc g(v s) { v.recover() }\n"}, nil, nil},
		{"shadowed by a local", map[string]string{"x.go": lib,
			"x_test.go": "package x\n\nfunc g() {\n\trecover := func() any { return nil }\n\t_ = recover()\n}\n"}, nil, nil},
		{"shadowed by a parameter", map[string]string{"x.go": lib,
			"x_test.go": "package x\n\nfunc g(recover func() any) { _ = recover() }\n"}, nil, nil},
		{"a package-level func of a non-test file never exempts", map[string]string{
			"x.go":      "package x\n\nfunc recover() any { return nil }\n",
			"x_test.go": "package x\n\nfunc g() { _ = recover() }\n"}, []string{"x_test.go:3"}, nil},
		{"a package-level var of another test file never exempts", map[string]string{"x.go": lib,
			"a_test.go": "package x\n\nvar recover = func() any { return nil }\n",
			"b_test.go": "package x\n\nfunc g() { _ = recover() }\n"}, []string{"b_test.go:3"}, nil},
		{"a shadow in the OTHER package does not shadow", map[string]string{
			"x.go":      "package x\n\nfunc F() {}\n",
			"x_test.go": "package x\n\nfunc g() { _ = recover() }\n",
			"e_test.go": "package x_test\n\nfunc recover() any { return nil }\n"}, []string{"x_test.go:3"}, nil},
		{"a shadow in a file the build leaves out shadows nothing", map[string]string{"x.go": lib,
			"y_ignored.go": "//go:build ignore\n\npackage x\n\nfunc recover() any { return nil }\n",
			"x_test.go":    "package x\n\nfunc g() { _ = recover() }\n"}, []string{"x_test.go:3"}, nil},
		{"a test file the build leaves out is still read", map[string]string{"x.go": lib,
			"x_test.go": "//go:build ignore\n\npackage x\n\nfunc g() { _ = recover() }\n"}, []string{"x_test.go:5"}, nil},
		{"a broken non-test file is skipped, not fatal", map[string]string{
			"x.go":      "package x\n\nfunc F( {\n",
			"x_test.go": "package x\n\nfunc g() { _ = recover() }\n"}, []string{"x_test.go:3"}, nil},
		{"waived", map[string]string{"x.go": lib,
			"x_test.go": "package x\n\nfunc g() { _ = recover() } // mutsweep:recover-ok asserts the documented panic\n"}, nil, nil},
		{"waived with //-no-space", map[string]string{"x.go": lib,
			"x_test.go": "package x\n\nfunc g() { _ = recover() } //mutsweep:recover-ok because\n"}, nil, nil},
		{"a waiver without a reason waives nothing", map[string]string{"x.go": lib,
			"x_test.go": "package x\n\nfunc g() { _ = recover() } // mutsweep:recover-ok\n"}, []string{"x_test.go:3"}, nil},
		{"a /* */ waiver waives nothing", map[string]string{"x.go": lib,
			"x_test.go": "package x\n\nfunc g() { _ = recover() } /* mutsweep:recover-ok reason */\n"}, []string{"x_test.go:3"}, nil},
		{"a waiver on the line above waives nothing, and is stray", map[string]string{"x.go": lib,
			"x_test.go": "package x\n\n// mutsweep:recover-ok reason\nfunc g() { _ = recover() }\n"}, []string{"x_test.go:4"}, []string{"x_test.go:3"}},
		{"a waiver with no recover on its line is stray", map[string]string{"x.go": lib,
			"x_test.go": "package x\n\nfunc g() {} // mutsweep:recover-ok reason\n"}, nil, []string{"x_test.go:3"}},
		{"a waiver on a SHADOWED recover is stray", map[string]string{"x.go": lib,
			"x_test.go": "package x\n\nfunc g(recover func() any) { _ = recover() } // mutsweep:recover-ok reason\n"}, nil, []string{"x_test.go:3"}},
		{"a waiver in a non-test file is not read", map[string]string{
			"x.go":      "package x\n\nfunc F() {} // mutsweep:recover-ok reason\n",
			"x_test.go": "package x\n\nfunc g() { _ = recover() }\n"}, []string{"x_test.go:3"}, nil},
		{"one waived and one not", map[string]string{"x.go": lib,
			"x_test.go": "package x\n\nfunc g() {\n\t_ = recover() // mutsweep:recover-ok reason\n\t_ = recover()\n}\n"}, []string{"x_test.go:5"}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls, stray := scan(t, tt.files)
			if !same(calls, tt.calls) || !same(stray, tt.stray) {
				t.Errorf("calls %v stray %v, want calls %v stray %v", calls, stray, tt.calls, tt.stray)
			}
		})
	}
}

func TestRecoverScanErrors(t *testing.T) {
	if _, _, err := recoversIn(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Error("a directory that cannot be listed was read as clean")
	}
	dir := t.TempDir()
	write(t, dir, "x.go", lib)
	write(t, dir, "x_test.go", "package x\n\nfunc g( {\n")
	if _, _, err := recoversIn(dir); err == nil {
		t.Error("a test file that does not parse was read as clean")
	}
	write(t, dir, "x_test.go", "package x\n")
	was := readSource
	defer func() { readSource = was }()
	readSource = func(string) ([]byte, error) { return nil, errors.New("boom") }
	if _, _, err := recoversIn(dir); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("an unreadable file was read as clean: %v", err)
	}
}

func TestRefuseRecoverNamesEveryFileAndLine(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "x.go", lib)
	write(t, dir, "x_test.go", "package x\n\nfunc g() { _ = recover() }\n\nfunc h() { _ = recover() }\n")
	write(t, dir, "sub/y.go", "package y\n")
	write(t, dir, "sub/y_test.go", "package y\n\nfunc g() { _ = recover() } // mutsweep:recover-ok reason\n\nfunc h() {} // mutsweep:recover-ok reason\n")

	// Two guards in the same directory read it once; a file in a subdirectory
	// reads that directory too.
	gs := []guard{{dir: dir, file: "x.go"}, {dir: dir, file: "x.go"}, {dir: dir, file: "sub/y.go"}}
	err := refuseRecover(gs)
	if err == nil {
		t.Fatal("recover() in a test was not refused")
	}
	for _, want := range []string{
		filepath.Join(dir, "x_test.go") + ":3", filepath.Join(dir, "x_test.go") + ":5",
		filepath.Join(dir, "sub", "y_test.go") + ":5", "mutsweep:recover-ok", "No sweep was run",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not say %q:\n%v", want, err)
		}
	}
	if strings.Contains(err.Error(), "y_test.go:3") {
		t.Errorf("a waived call was named:\n%v", err)
	}
	if strings.Count(err.Error(), "x_test.go:3") != 1 {
		t.Errorf("a directory shared by two guards was read twice:\n%v", err)
	}

	// Only the clean directory: nothing to refuse.
	if err := refuseRecover([]guard{{dir: dir, file: "x.go"}}[:0]); err != nil {
		t.Errorf("no guards, refused: %v", err)
	}
	clean := t.TempDir()
	write(t, clean, "c.go", lib)
	if err := refuseRecover([]guard{{dir: clean, file: "c.go"}}); err != nil {
		t.Errorf("a package with no recover() was refused: %v", err)
	}

	// A directory that cannot be read is an error, not a clean package.
	if err := refuseRecover([]guard{{dir: filepath.Join(clean, "absent"), file: "c.go"}}); err == nil {
		t.Error("an unreadable directory was read as clean")
	}
}

// The refusal reaches the user as the sweep's answer: exit 2, every file:line, no
// verdict line and nothing run.
func TestRunRefusesARecoverWrappedGuardEndToEnd(t *testing.T) {
	mutateBin := buildMutate(t)
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", "package x\n\nimport \"errors\"\n\nvar errNeg = errors.New(\"negative\")\n\n"+
		"func Check(n int) error {\n\tif n < 0 {\n\t\treturn errNeg\n\t}\n\treturn nil\n}\n")
	// The guard is held, but only through the helper: deleting it makes the
	// helper's recover() report the failure, so a sweep without this refusal
	// says "caught" for what the test cannot vouch for.
	test := "package x\n\nimport \"testing\"\n\nfunc TestRefuses(t *testing.T) {\n\tdefer func() {\n" +
		"\t\tif r := recover(); r != nil {%s\n\t\t\tt.Errorf(\"panicked: %v\", r)\n\t\t}\n\t}()\n" +
		"\tif Check(-1) == nil {\n\t\tt.Fatal(\"a negative was accepted\")\n\t}\n}\n"
	write(t, dir, "x_test.go", strings.Replace(test, "%s", "", 1))

	args := []string{"-dir", dir, "-mutate-bin", mutateBin, "-timeout", "2m", "--", "go", "test", "-count=1", "./..."}
	var out, errOut bytes.Buffer
	if code := run(args, &out, &errOut); code != 2 {
		t.Fatalf("exit %d, want 2\nstdout: %s\nstderr: %s", code, out.String(), errOut.String())
	}
	if !strings.Contains(errOut.String(), filepath.Join(dir, "x_test.go")+":7") {
		t.Errorf("the refusal does not name the call:\n%s", errOut.String())
	}
	for _, s := range []string{out.String(), errOut.String()} {
		if strings.Contains(s, "caught") && !strings.Contains(s, "caught\", the verdict") {
			t.Errorf("a verdict was printed:\n%s", s)
		}
	}
	if strings.Contains(out.String(), "[1/1]") {
		t.Errorf("a mutant was run:\n%s", out.String())
	}

	// The same package with its recover() waived is swept, and the guard is held.
	write(t, dir, "x_test.go", strings.Replace(test, "%s", " // mutsweep:recover-ok the test asserts what it recovers", 1))
	out.Reset()
	errOut.Reset()
	args[5] = (2 * time.Minute).String()
	if code := run(args, &out, &errOut); code != 0 {
		t.Fatalf("waived: exit %d, want 0\nstdout: %s\nstderr: %s", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "[1/1] caught") {
		t.Errorf("the waived package was not swept:\n%s", out.String())
	}
}
