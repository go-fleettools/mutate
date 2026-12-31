package main

// Round 8: the answers to the two round-2 reviews of #62 (assertions and
// Cleanup held as values, the shared package, the arity of -buildvcs, the
// program named go).

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// helpFlags reads the flag lines of a `go help` topic: one tab, the flag, and a
// word after it when the flag takes a value (`-count n`, `-race`).
func helpFlags(t *testing.T, topic string) map[string]bool {
	t.Helper()
	out, err := exec.Command("go", "help", topic).Output()
	if err != nil {
		t.Fatal(err)
	}
	takesValue := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		rest, ok := strings.CutPrefix(line, "\t-")
		if !ok || strings.HasPrefix(rest, "\t") {
			continue
		}
		name, value, _ := strings.Cut(rest, " ")
		takesValue[name] = strings.TrimSpace(value) != ""
	}
	return takesValue
}

// The arity of every vouched flag is asked of the toolchain: a boolean flag
// listed as taking a value makes unvouched skip the word after it.
func TestR8FlagArityIsTheToolchains(t *testing.T) {
	help := helpFlags(t, "build")
	for name, v := range helpFlags(t, "testflag") {
		help[name] = v
	}
	if len(help) < 40 {
		t.Fatalf("only %d flags read from go help: the format changed", len(help))
	}
	for name := range goTestBool {
		if goTestValue[name] {
			t.Errorf("-%s is in both lists", name)
		}
		takes, known := help[name]
		if !known {
			t.Errorf("-%s is vouched for and go help does not list it", name)
		} else if takes {
			t.Errorf("-%s is listed as boolean and go help gives it a value", name)
		}
	}
	for name := range goTestValue {
		takes, known := help[name]
		if !known {
			t.Errorf("-%s is vouched for and go help does not list it", name)
		} else if !takes {
			t.Errorf("-%s is listed as taking a value and go help gives it none", name)
		}
	}
}

func TestR8BuildvcsFormsStayAccepted(t *testing.T) {
	for _, words := range [][]string{{"-buildvcs", "./..."}, {"-buildvcs=false", "./..."}, {"-buildvcs=auto", "."}} {
		bad, patterns := unvouched(words)
		if bad != "" || len(patterns) != 1 {
			t.Errorf("unvouched(%q) = %q, %q; want no refusal and one pattern", words, bad, patterns)
		}
	}
}

func TestR8IsProgram(t *testing.T) {
	real, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	if real, err = filepath.Abs(real); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "go")
	if err := os.WriteFile(wrapper, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Dir(real))
	for _, tc := range []struct {
		word, name string
		want       bool
	}{
		{"go", "go", true},
		{"go.exe", "go", goos == "windows"}, // the other side of goos: recover_round9_test.go
		{"offload", "offload", true},
		{real, "go", true},
		{wrapper, "go", false},
		{"./" + filepath.Base(real), "go", false}, // the same file, named from another directory
		{filepath.Join(dir, "absent", "go"), "go", false},
		{wrapper, "a-program-no-path-holds", false},
		{"gotest", "go", false},
		{"go", "offload", false},
	} {
		if got := isProgram(tc.word, tc.name); got != tc.want {
			t.Errorf("isProgram(%q, %q) = %v, want %v", tc.word, tc.name, got, tc.want)
		}
	}
}

func TestR8TheProgramOfTheCommand(t *testing.T) {
	dir := secR2Module(t)
	real, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	if real, err = filepath.Abs(real); err != nil {
		t.Fatal(err)
	}
	if got := buildRefusal([]string{real, "test", "./b"}, dir); got != "" {
		t.Errorf("the toolchain named by its absolute path is refused: %s", got)
	}
	fake := filepath.Join(dir, "offload")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := buildRefusal([]string{fake, "test", "./b"}, dir); !strings.Contains(got, "wrapper") {
		t.Errorf("a file named offload that the PATH does not find is vouched for: %q", got)
	}
	for _, cmd := range [][]string{
		{"env", "PATH=" + dir, "go", "test", "./b"},
		{"env", "A=B", "PATH=" + dir, "offload", "test", "./b"},
	} {
		if got := buildRefusal(cmd, dir); !strings.Contains(got, "PATH set by the command is refused") {
			t.Errorf("buildRefusal(%q) = %q, want the PATH refusal", cmd, got)
		}
	}
	if got := buildRefusal([]string{"env", "A=B", "go", "test", "./b"}, dir); got != "" {
		t.Errorf("another variable is refused: %s", got)
	}
}

const r8Testify = "package x\n\nimport (\n\t\"testing\"\n\n\t\"github.com/stretchr/testify/assert\"\n)\n\n"

func TestR8ValuesThatAreSites(t *testing.T) {
	for name, src := range map[string]string{
		"parenthesised call": r8Testify + "func TestAt(t *testing.T) {\n\t(assert.NotPanics)(t, func() { At(nil, 3) })\n}\n",
		"gomega matcher as a value": "package x\n\nimport (\n\t\"testing\"\n\n\tg \"github.com/onsi/gomega\"\n)\n\n" +
			"func TestAt(t *testing.T) {\n\tm := g.Panic\n\tg.NewWithT(t).Expect(func() { At(nil, 3) }).NotTo(m())\n}\n",
		"dot-imported assertion as a value": "package x\n\nimport (\n\t\"testing\"\n\n\t. \"github.com/stretchr/testify/assert\"\n)\n\n" +
			"func TestAt(t *testing.T) {\n\tcheck := NotPanics\n\tcheck(t, func() { At(nil, 3) })\n}\n",
		"dot-imported assertion called": "package x\n\nimport (\n\t\"testing\"\n\n\t. \"github.com/stretchr/testify/assert\"\n)\n\n" +
			"func TestAt(t *testing.T) {\n\tNotPanics(t, func() { At(nil, 3) })\n}\n",
		"dot-imported gomega matcher as a value": "package x\n\nimport (\n\t\"testing\"\n\n\t. \"github.com/onsi/gomega\"\n)\n\n" +
			"func TestAt(t *testing.T) {\n\tm := Panic\n\tNewWithT(t).Expect(func() { At(nil, 3) }).NotTo(m())\n}\n",
		"Cleanup passed as an argument": "package x\n\nimport \"testing\"\n\n" +
			"func register(later func(func()), f func()) { later(f) }\n\n" +
			"func TestAt(t *testing.T) {\n\tregister(t.Cleanup, func() { t.FailNow() })\n\tAt(nil, 3)\n}\n",
	} {
		if c := r3Scan(t, map[string]string{"x_test.go": src}); len(c) != 1 {
			t.Errorf("%s: sites %v, want one", name, c)
		}
	}
}

func TestR8NamesThatAreNotSites(t *testing.T) {
	for name, src := range map[string]string{
		// A field of a local struct, read or set, is data.
		"fields named like the sites": r8Testify + "type tc struct {\n\tPanics  bool\n\tCleanup func()\n}\n\n" +
			"func TestAt(t *testing.T) {\n\tc := tc{Panics: false}\n\tc.Cleanup = func() {}\n" +
			"\tassert.Equal(t, c.Panics, false)\n\tAt([]int{1}, 0)\n}\n",
		// The key of a composite literal is unresolved like a dot-imported name.
		"a literal key under a dot import": "package x\n\nimport (\n\t\"testing\"\n\n\t. \"github.com/stretchr/testify/assert\"\n)\n\n" +
			"type tc struct{ Panics bool }\n\n" +
			"func TestAt(t *testing.T) {\n\tc := tc{Panics: false}\n\tEqual(t, c.Panics, false)\n\tAt([]int{1}, 0)\n}\n",
		// A local variable that shadows the dot-imported name is resolved.
		"a local named like the assertion": "package x\n\nimport (\n\t\"testing\"\n\n\t. \"github.com/stretchr/testify/assert\"\n)\n\n" +
			"func TestAt(t *testing.T) {\n\tPanics := false\n\tEqual(t, Panics, false)\n\tAt([]int{1}, 0)\n}\n",
		// Panic of another package than gomega, and with no testify import.
		"a Panics of another package": "package x\n\nimport (\n\t\"testing\"\n\n\t\"example.com/other\"\n)\n\n" +
			"func TestAt(t *testing.T) {\n\tv := other.Panics\n\tw := other.Panic\n\t_, _ = v, w\n\tAt([]int{1}, 0)\n}\n",
		// A Cleanup that reaches no fail-now, called directly.
		"a harmless Cleanup call": "package x\n\nimport \"testing\"\n\n" +
			"func TestAt(t *testing.T) {\n\tt.Cleanup(func() {})\n\tAt([]int{1}, 0)\n}\n",
	} {
		if c := r3Scan(t, map[string]string{"x_test.go": src}); len(c) != 0 {
			t.Errorf("%s: sites %v, want none", name, c)
		}
	}
}

// A shared package is read by use: the function production calls and no test
// names stays allowed, as a production recover() of the swept package does.
func TestR8SharedPackageIsReadByUse(t *testing.T) {
	root := t.TempDir()
	write(t, root, "go.mod", "module m\n\ngo 1.24\n")
	for _, d := range []string{"x", "safe"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(root, "safe"), "safe.go", "package safe\n\n"+
		"func Do(f func()) (err any) {\n\tdefer func() { err = recover() }()\n\tf()\n\treturn nil\n}\n\n"+
		"func Name() string { return \"safe\" }\n")
	write(t, filepath.Join(root, "x"), "x.go", "package x\n\nimport \"m/safe\"\n\n"+
		"func At(s []int, i int) int { return s[i] }\n\nfunc Run(f func()) any { return safe.Do(f) }\n")
	write(t, filepath.Join(root, "x"), "x_test.go", "package x\n\nimport (\n\t\"testing\"\n\n\t\"m/safe\"\n)\n\n"+
		"func TestAt(t *testing.T) {\n\tif safe.Name() != \"safe\" || At([]int{1}, 0) != 1 {\n\t\tt.Fatal(\"At\")\n\t}\n}\n")
	c, stray, err := recoversIn(filepath.Join(root, "x"))
	if err != nil || len(c) != 0 || len(stray) != 0 {
		t.Fatalf("sites %v, stray %v, err %v: a recover() of a shared package that no test names is refused", c, stray, err)
	}
	// A waiver comment in the shared package, on a line with no site, is not
	// judged either: the package is production's too.
	write(t, filepath.Join(root, "safe"), "note.go", "package safe\n\nvar N = 1 // mutsweep:recover-ok kept for the next call\n")
	if _, stray, err = recoversIn(filepath.Join(root, "x")); err != nil || len(stray) != 0 {
		t.Fatalf("stray %v, err %v: a waiver in a shared package is judged as a helper's", stray, err)
	}
}
