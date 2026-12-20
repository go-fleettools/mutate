//go:build unix

package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHelperDialsAClosedPort is not a test: it is the -exec runner of the loopback
// case. It dials a port nothing listens on and exits 69 (EX_UNAVAILABLE) when it
// cannot connect, the way a remote runner whose host is unreachable does.
func TestHelperDialsAClosedPort(t *testing.T) {
	addr := os.Getenv("MUTATE_DIAL")
	if addr == "" {
		t.Skip("not a test: the subprocess of the -exec runner tests")
	}
	if c, err := net.Dial("tcp", addr); err == nil {
		c.Close()
		os.Exit(0)
	}
	os.Exit(69)
}

// A port that was open a moment ago and is closed now.
func closedLoopbackPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback:", err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

// toy is a one-package module whose test fails when Clamp is mutated, in dir.
func toy(t *testing.T, mainBody string) (dir, source string) {
	t.Helper()
	dir = t.TempDir()
	write(t, dir, "go.mod", "module example.invalid/toy\n\ngo 1.21\n")
	if err := os.Mkdir(filepath.Join(dir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	source = write(t, dir, "pkg/clamp.go", "package pkg\n\nimport \"errors\"\n\n"+
		"// Clamp refuses negative input.\nfunc Clamp(x int) (int, error) {\n\tif x < 0 {\n\t\treturn 0, errors.New(\"negative\")\n\t}\n\treturn x, nil\n}\n")
	write(t, dir, "pkg/clamp_test.go", "package pkg\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n"+mainBody+
		"func TestClamp(t *testing.T) {\n\tif _, err := Clamp(-1); err == nil {\n\t\tt.Fatal(\"negative accepted\")\n\t}\n}\n\nvar _ = os.Exit\n")
	return dir, source
}

// runner writes a -exec program. mode 0o755 starts, 0o644 does not.
func runner(t *testing.T, body string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "runner.sh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

// ⛔ `go test -exec RUNNER`, where RUNNER failed: go test prints the runner's
// status (or the start error) and a package FAIL line, and exits 1. That FAIL line
// is not a failed test: the mutant was not run, so it is UNREAD, not caught.
func TestAFailedExecRunnerIsUnreadNotCaught(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dial := closedLoopbackPort(t)
	for _, tt := range []struct {
		name  string
		run   func(t *testing.T) string // the -exec program
		extra []string                  // flags of mutate
		json  bool
		main  string // TestMain of the toy
		want  int
		said  []string // in stderr (UNREAD) or stdout (caught)
	}{
		{"exits 75", func(t *testing.T) string { return runner(t, "exit 75", 0o755) }, nil, false, "", 5,
			[]string{"UNREAD", "status 1 behind go test", "exit status 75", "-exec runner failed"}},
		{"exits 75, -json", func(t *testing.T) string { return runner(t, "exit 75", 0o755) }, nil, true, "", 5,
			[]string{"UNREAD", "exit status 75", "-exec runner failed"}},
		{"is not executable", func(t *testing.T) string { return runner(t, "exec \"$@\"", 0o644) }, nil, false, "", 5,
			[]string{"UNREAD", "fork/exec", "permission denied", "-exec runner failed"}},
		{"is not executable, -json", func(t *testing.T) string { return runner(t, "exec \"$@\"", 0o644) }, nil, true, "", 5,
			[]string{"UNREAD", "fork/exec", "permission denied"}},
		{"is not there", func(t *testing.T) string { return filepath.Join(t.TempDir(), "gone.sh") }, nil, false, "", 5,
			[]string{"UNREAD", "fork/exec", "no such file or directory"}},
		{"cannot reach a loopback port",
			func(t *testing.T) string {
				t.Setenv("MUTATE_DIAL", dial)
				return runner(t, "exec '"+self+"' -test.run '^TestHelperDialsAClosedPort$'", 0o755)
			}, nil, false, "", 5, []string{"UNREAD", "exit status 69"}},
		{"exits 99, which -unread-exit names", func(t *testing.T) string { return runner(t, "exit 99", 0o755) },
			[]string{"-unread-exit", "99"}, false, "", 5, []string{"UNREAD", "exit status 99"}},
		{"exits 75, unlisted but suspect", func(t *testing.T) string { return runner(t, "exit 75", 0o755) },
			[]string{"-unread-exit", "71-74"}, false, "", 5, []string{"UNREAD", "exit status 75"}},

		// What stays a verdict.
		{"runs the test, which fails", func(t *testing.T) string { return runner(t, "exec \"$@\"", 0o755) }, nil, false, "", 0,
			[]string{"--- FAIL: TestClamp", "caught"}},
		{"runs the test, which fails, -json", func(t *testing.T) string { return runner(t, "exec \"$@\"", 0o755) }, nil, true, "", 0,
			[]string{"--- FAIL: TestClamp", "caught"}},
		{"exits 1 behind the runner", func(t *testing.T) string { return runner(t, "exit 1", 0o755) }, nil, false, "", 0,
			[]string{"exit status 1", "caught"}},
		{"exits 75, which -caught-exit names", func(t *testing.T) string { return runner(t, "exit 75", 0o755) },
			[]string{"-caught-exit", "1,75", "-unread-exit", "64-74"}, false, "", 0, []string{"exit status 75", "caught"}},
		{"exits 3, neither unread nor suspect", func(t *testing.T) string { return runner(t, "exit 3", 0o755) }, nil, false, "", 0,
			[]string{"exit status 3", "caught"}},

		// The documented ambiguity: a test binary that exits 75 itself, printing
		// nothing, is told apart from the runner's by nothing. UNREAD is the safe side.
		{"a test binary that itself exits 75", func(t *testing.T) string { return runner(t, "exec \"$@\"", 0o755) }, nil, false,
			"func TestMain(m *testing.M) { os.Exit(75) }\n\n", 5, []string{"UNREAD", "exit status 75"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir, source := toy(t, tt.main)
			before, _ := os.ReadFile(source)
			args := append([]string{"-echo", "-file", source, "-from", "x < 0", "-to", "x < -100", "-name", "lostconn"}, tt.extra...)
			args = append(args, "--", "go", "-C", dir, "test", "-failfast")
			if tt.json {
				args = append(args, "-json")
			}
			args = append(args, "-exec", tt.run(t), "./pkg")
			code, out, errb := runMutate(t, args...)
			if code != tt.want {
				t.Fatalf("exit %d, want %d\nstdout %q\nstderr %q", code, tt.want, out, errb)
			}
			if after, _ := os.ReadFile(source); string(after) != string(before) {
				t.Errorf("the file was not restored: %q", after)
			}
			for _, s := range tt.said {
				if !strings.Contains(out+errb, s) {
					t.Errorf("neither stdout nor stderr says %q\nstdout %q\nstderr %q", s, out, errb)
				}
			}
			if tt.want == 5 && strings.Contains(out, "caught") {
				t.Errorf("an UNREAD run was reported caught: %q", out)
			}
		})
	}
}
