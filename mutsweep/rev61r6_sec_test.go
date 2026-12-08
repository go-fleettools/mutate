package main

// Security re-review of #61, head e54a376ab8d1a146a0ac0523ca9010d46c0a6bd4.
// Drop into mutsweep/ ; uses the package's own helpers write and buildMutate.
// Revised: the word-boundary test accepts a fallback, since a faithful reading
// of these values leaves no test to select and the full command then answers.

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func rev61r6Module(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", "package x\n\nfunc Clamp(n int) int {\n\tif n > 10 {\n\t\treturn 10\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestTouch(t *testing.T) { _ = Clamp(50) }\n\nfunc TestKill(t *testing.T) {\n\tif Clamp(50) != 10 {\n\t\tt.Fatal(\"Clamp\")\n\t}\n}\n")
	return dir
}

// rev61r6Sweep is sweepWithin without its refusal of a fallback: here a fallback
// is a correct answer, and what is measured is the verdict, not the route to it.
func rev61r6Sweep(t *testing.T, dir string, on bool, cmd []string) (string, string) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	cfg := config{dir: dir, runIn: dir, timeout: 3 * time.Minute, mutate: buildMutate(t), coverSelect: on}
	gs, _, err := collect(cfg)
	if err != nil || len(gs) != 1 {
		t.Fatalf("guards %v, err %v", gs, err)
	}
	var out, errOut bytes.Buffer
	sweep(cfg, gs, cmd, &out, &errOut)
	log := out.String() + errOut.String()
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(l, "[1/1] ") {
			return strings.TrimSpace(l[len("[1/1] "):][:12]), log
		}
	}
	t.Fatalf("no mutant line:\n%s", log)
	return "", ""
}

// Control for the root of the round-6 fix: the two spellings share one value in
// the go command, the LAST word wins whatever its spelling, as goflagsRun assumes.
func TestRev61r6ControlLastSpellingWins(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestTouch(t *testing.T) {}\n\nfunc TestRed(t *testing.T) { t.Fatal(\"red\") }\n")
	for _, c := range []struct {
		flags string
		red   bool
	}{
		{"-test.run=^TestTouch$ -run=^TestRed$", true},
		{"-run=^TestRed$ -test.run=^TestTouch$", false},
		{"-run=^TestTouch$ -test.run=^TestRed$", true},
		{"-test.run=^TestRed$ -run=^TestTouch$", false},
	} {
		cmd := exec.Command("go", "test", "-count=1", "./...")
		cmd.Dir, cmd.Env = dir, append(os.Environ(), "GOFLAGS="+c.flags)
		out, err := cmd.CombinedOutput()
		if (err != nil) != c.red {
			t.Errorf("GOFLAGS=%q: red=%v, want %v\n%s", c.flags, err != nil, c.red, out)
		}
		re, why := goflagsRun(c.flags)
		if re == nil || why != "" {
			t.Errorf("goflagsRun(%q) = %v, %q", c.flags, re, why)
			continue
		}
		if re.MatchString("TestRed") != c.red {
			t.Errorf("goflagsRun(%q) keeps TestRed=%v, the go command runs it=%v", c.flags, re.MatchString("TestRed"), c.red)
		}
	}
}

// Control: the go command reads each of these values as ONE word, a pattern no
// test matches, so the failing-under-mutation TestKill never runs. Without this
// the test below would prove nothing about the go command's word boundaries.
func TestRev61r6ControlGoReadsTheWordWhole(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestKill(t *testing.T) { t.Fatal(\"red\") }\n")
	for _, sep := range []string{"\v", "\f", " ", "\u0085"} {
		cmd := exec.Command("go", "test", "-count=1", "./...")
		cmd.Dir, cmd.Env = dir, append(os.Environ(), "GOFLAGS=-run=TestKill"+sep+"zzz")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("separator %q: the go command ran TestKill, so it cut the word there: %v\n%s", sep, err, out)
		}
	}
}

// The unit: whatever goflagsRun answers for such a word, it must not be a
// pattern that keeps a test the go command's own pattern does not match.
func TestRev61r6GoflagsRunKeepsNoTestTheGoCommandDrops(t *testing.T) {
	for _, sep := range []string{"\v", "\f", " ", "\u0085"} {
		flags := "-run=TestKill" + sep + "zzz"
		re, why := goflagsRun(flags)
		if why != "" {
			continue // refused: the full command answers
		}
		if re == nil {
			t.Errorf("goflagsRun(%q) says GOFLAGS selects nothing", flags)
			continue
		}
		if re.MatchString("TestKill") {
			t.Errorf("goflagsRun(%q) keeps TestKill, which the go command does not run", flags)
		}
	}
}

// End to end: the verdict under -cover-select must be the full command's. A
// fallback ("UNAVAILABLE") is a correct route to it and is accepted here.
func TestRev61r6GOFLAGSWordBoundary(t *testing.T) {
	for _, sep := range []string{"\v", "\f", " ", "\u0085"} {
		flags := "-run=TestKill" + sep + "zzz"
		dir := rev61r6Module(t)
		t.Setenv("GOFLAGS", flags)
		cmd := []string{"go", "test", "./..."}
		off, logOff := rev61r6Sweep(t, dir, false, cmd)
		if off != "SURVIVED" {
			t.Fatalf("control, GOFLAGS=%q: the full command must let it survive, it says %q\n%s", flags, off, logOff)
		}
		on, logOn := rev61r6Sweep(t, dir, true, cmd)
		if on != off {
			t.Errorf("GOFLAGS=%q: the full command says %q, -cover-select says %q\n%s", flags, off, on, logOn)
		}
	}
}
