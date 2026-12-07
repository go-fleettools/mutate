package main

// Security re-review of #61, head e54a376ab8d1a146a0ac0523ca9010d46c0a6bd4.
// Drop into mutsweep/ ; uses the package's own helpers write and sweepWith.

import (
	"os"
	"os/exec"
	"testing"
)

func rev61r6Module(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, "go.mod", "module x\n\ngo 1.27.1\n")
	write(t, dir, "x.go", "package x\n\nfunc Clamp(n int) int {\n\tif n > 10 {\n\t\treturn 10\n\t}\n\treturn n\n}\n")
	write(t, dir, "x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestTouch(t *testing.T) { _ = Clamp(50) }\n\nfunc TestKill(t *testing.T) {\n\tif Clamp(50) != 10 {\n\t\tt.Fatal(\"Clamp\")\n\t}\n}\n")
	return dir
}

// Control for the root of the fix: the two spellings share one value in the go
// command, the LAST word wins whatever its spelling, as goflagsRun assumes.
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

// The go command splits GOFLAGS on space, tab, CR and LF only; goflagsRun splits
// with strings.Fields, which also cuts at \v, \f, U+0085, U+00A0. A word the go
// command reads whole is then read as a shorter pattern.
func TestRev61r6GOFLAGSWordBoundary(t *testing.T) {
	for _, sep := range []string{"\v", "\f", " ", "\u0085"} {
		flags := "-run=TestKill" + sep + "zzz"
		dir := rev61r6Module(t)
		t.Setenv("GOFLAGS", flags)
		cmd := []string{"go", "test", "./..."}
		off, logOff := sweepWith(t, dir, false, cmd)
		on, logOn := sweepWith(t, dir, true, cmd)
		if on != off {
			t.Errorf("GOFLAGS=%q: the full command says %q, -cover-select says %q\n%s\n%s", flags, off, on, logOff, logOn)
		}
	}
}
