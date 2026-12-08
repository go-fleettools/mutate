package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoflagsFromEnvFile(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"GOFLAGS=-count=1\n", "-count=1"},
		{"GOFLAGS=-v\nGOFLAGS=-short\n", "-short"},
		{"GOFLAGS=-v\r\n", "-v"},
		{"goflags=-v\n", ""},
		{"# GOFLAGS=-v\n", ""},
		{"GOFLAGS\n", ""},
		{"XGOFLAGS=-v\n", ""},
		{"GOFLAGS=-tags=a=b\n", "-tags=a=b"},
	} {
		if got := goflagsFromEnvFile(c.in); got != c.want {
			t.Errorf("goflagsFromEnvFile(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestEffectiveGOFLAGS(t *testing.T) {
	file := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(file, []byte("GOFLAGS=-count=2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, flags, goenv, want string }{
		{"environment wins", "-short", file, "-short"},
		{"empty environment falls to the file", "", file, "-count=2"},
		{"GOENV=off reads no file", "", "off", ""},
		{"missing file", "", filepath.Join(t.TempDir(), "none"), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("GOFLAGS", c.flags)
			t.Setenv("GOENV", c.goenv)
			if got := effectiveGOFLAGS(); got != c.want {
				t.Errorf("effectiveGOFLAGS() = %q, want %q", got, c.want)
			}
		})
	}
}

func TestGoflagsVet(t *testing.T) {
	for _, c := range []struct {
		in      string
		refused bool
	}{
		{"", false},
		{"-v -race", false},
		{"-count=1 -run=^TestA$", false},
		{"-count 1 -test.run ^TestA$", false},
		{"-tags integration -short", false},
		{"-u", true},
		{"-w", true},
		{"-changed", true},
		{"-run=^TestKill$ -skip=^TestKill$", true},
		{"-count", true},
		{"-run", true},
		{"-list", true},
		{"-bench=.", true},
		{"notaflag", true},
		{"-", true},
		{`-tags="a b"`, true},
	} {
		if got := goflagsVet(c.in); (got != "") != c.refused {
			t.Errorf("goflagsVet(%q) = %q, refused want %v", c.in, got, c.refused)
		}
	}
}

func TestWithGOFLAGSRestores(t *testing.T) {
	t.Setenv("GOFLAGS", "-v")
	withGOFLAGS("-short", func() {
		if got := os.Getenv("GOFLAGS"); got != "-short" {
			t.Errorf("inside: %q", got)
		}
	})
	if got := os.Getenv("GOFLAGS"); got != "-v" {
		t.Errorf("after: %q", got)
	}
	os.Unsetenv("GOFLAGS")
	withGOFLAGS("", func() {})
	if _, ok := os.LookupEnv("GOFLAGS"); ok {
		t.Error("a variable that was unset is set after")
	}
}

// The refusal names the spelling it read, not always -run.
func TestGoflagsRunNamesItsSpelling(t *testing.T) {
	for _, w := range []string{"-run", "--run", "-test.run", "--test.run"} {
		_, why := goflagsRun("-v " + w)
		if why != w+" has no value" {
			t.Errorf("goflagsRun(%q) = %q, want %q", w, why, w+" has no value")
		}
	}
}

// A bound of zero (or less) means no bound, not "keep nothing".
func TestRunBoundedMaxZeroIsUnbounded(t *testing.T) {
	for _, max := range []int{0, -1} {
		out, err := runBoundedMax(context.Background(), exec.Command("go", "version"), max)
		if err != nil || !strings.HasPrefix(string(out), "go version") {
			t.Errorf("max %d: %q, %v", max, out, err)
		}
	}
}
