package main

// Security review, round 2, of go-fleettools/mutate#62 at af86c92. Each test
// below FAILS on that head. No test here stops a panic.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func secR2Module(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	for _, d := range []string{"a", "b"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(dir, "b"), "b.go", "package b\n\nfunc At(s []int, i int) int {\n\tif i < 0 {\n\t\treturn 0\n\t}\n\treturn s[i]\n}\n")
	write(t, filepath.Join(dir, "b"), "b_test.go", "package b\n\nimport \"testing\"\n\nfunc TestAt(t *testing.T) {\n\tif At([]int{1}, 0) != 1 {\n\t\tt.Fatal(\"At\")\n\t}\n}\n")
	write(t, filepath.Join(dir, "a"), "a.go", "package a\n")
	write(t, filepath.Join(dir, "a"), "a_test.go", "package a\n\nimport (\n\t\"testing\"\n\n\t\"x/b\"\n)\n\n"+
		"func TestAt(t *testing.T) {\n\tdefer func() {\n\t\tif r := recover(); r != nil {\n\t\t\tt.Errorf(\"panicked: %v\", r)\n\t\t}\n\t}()\n\tb.At([]int{1}, 0)\n}\n")
	return dir
}

// -buildvcs is a boolean flag of the go command (cmd/go/internal/work/build.go:
// `func (f *buildvcsFlag) IsBoolFlag() bool { return true }`), but goTestValue
// lists it, so unvouched skips the word after it. The witness is the toolchain
// itself: `go test -buildvcs -json .` prints JSON, so -json was read as a flag.
func TestSecR2BuildvcsSwallowsARefusedFlag(t *testing.T) {
	dir := secR2Module(t)
	c := exec.Command("go", "test", "-buildvcs", "-json", "./b")
	c.Dir = dir
	out, _ := c.CombinedOutput()
	if !bytes.HasPrefix(bytes.TrimSpace(out), []byte("{")) {
		t.Fatalf("witness lost: go did not read -json after -buildvcs as a flag:\n%s", out)
	}
	for _, flag := range []string{"-json", "-toolexec=/x/wrap", "-exec=/x/run", "-modfile=/x/go.mod", "-c", "-list=.", "-gcflags=-N", "-ldflags=-s"} {
		cmd := []string{"go", "test", "-buildvcs", flag, "./..."}
		if got := buildRefusal(cmd, dir); !strings.Contains(got, "is refused") {
			t.Errorf("buildRefusal(%q) = %q, want a refusal of %s", cmd, got, flag)
		}
		words := []string{"-buildvcs", flag, "./..."}
		if got := offloadRefusal(words); !strings.Contains(got, "is refused") {
			t.Errorf("offloadRefusal(%q) = %q, want a refusal of %s", words, got, flag)
		}
	}
}

// The same skipped word can be a package pattern: go runs the tests of ./a and
// ./b, the tool believes ./b alone, and the recover() in ./a's test (which
// reaches the swept package b) is never read.
func TestSecR2BuildvcsSwallowsAPattern(t *testing.T) {
	dir := secR2Module(t)
	c := exec.Command("go", "test", "-buildvcs", "-v", "./a", "./b")
	c.Dir = dir
	out, _ := c.CombinedOutput()
	if !bytes.Contains(out, []byte("x/a")) || !bytes.Contains(out, []byte("x/b")) {
		t.Fatalf("witness lost: go did not run both packages:\n%s", out)
	}
	why, inScope := readCommand([]string{"go", "test", "-buildvcs", "./a", "./b"}, dir)
	if why != "" {
		return // a refusal is a correct answer too
	}
	guards := []guard{{dir: dir, file: "b/b.go"}}
	if err := newScanner(diskSource).refuse(guards, inScope); err == nil {
		t.Errorf("the sweep is not refused: recover() in a/a_test.go, which go runs, was not read")
	}
	// Control: without -buildvcs the same tree is refused.
	_, plain := readCommand([]string{"go", "test", "./a", "./b"}, dir)
	if err := newScanner(diskSource).refuse(guards, plain); err == nil {
		t.Fatalf("control lost: the plain command is not refused either")
	}
}

// Rule 2 follows "local bindings", and a fail-now method value is a site
// (TestR3FailNowMethodValue). A Cleanup method value is not: the function it
// registers runs while the panic unwinds and ends the goroutine.
func TestSecR2CleanupThroughAMethodValue(t *testing.T) {
	c := r3Scan(t, map[string]string{"x_test.go": "package x\n\nimport \"testing\"\n\n" +
		"func TestAt(t *testing.T) {\n\tdone := false\n\tlater := t.Cleanup\n" +
		"\tlater(func() {\n\t\tif !done {\n\t\t\tt.FailNow()\n\t\t}\n\t})\n\tAt(nil, 3)\n\tdone = true\n}\n"})
	if len(c) == 0 {
		t.Errorf("no site: a t.Cleanup registered through a method value that reaches FailNow is not seen")
	}
	// Control: the direct spelling is a site.
	d := r3Scan(t, map[string]string{"x_test.go": "package x\n\nimport \"testing\"\n\n" +
		"func TestAt(t *testing.T) {\n\tdone := false\n" +
		"\tt.Cleanup(func() {\n\t\tif !done {\n\t\t\tt.FailNow()\n\t\t}\n\t})\n\tAt(nil, 3)\n\tdone = true\n}\n"})
	if len(d) == 0 {
		t.Fatalf("control lost: the direct t.Cleanup is not a site")
	}
}

// A wrapper is accepted when its file is named go: the "not a wrapper" refusal
// reads the base name of the first word alone.
func TestSecR2AWrapperNamedGoIsAccepted(t *testing.T) {
	dir := secR2Module(t)
	real, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	tools := filepath.Join(dir, "tools")
	if err := os.Mkdir(tools, 0o755); err != nil {
		t.Fatal(err)
	}
	// The wrapper answers `env GOFLAGS` like go and adds a flag to everything else.
	script := "#!/bin/sh\nif [ \"$1\" = env ]; then exec " + real + " \"$@\"; fi\nshift\nexec " + real + " test -json \"$@\"\n"
	if err := os.WriteFile(filepath.Join(tools, "go"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := []string{filepath.Join(tools, "go"), "test", "./b"}
	if got := buildRefusal(cmd, dir); got == "" {
		t.Errorf("buildRefusal(%q) = \"\": a wrapper named go, which adds -json, is vouched for", cmd)
	}
}
