package main

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeGitEnv selects the fake-git behaviour of the test binary: when it is set the
// binary does not run tests, it reads its input and prints the variable's value.
const fakeGitEnv = "MUTSWEEP_TEST_FAKE_GIT_OUT"

// runFakeGit is the fake git: it drains stdin, prints out, and exits 0, a git that
// answers success but says less (or something else) than was asked. A variable
// cannot hold a NUL, so out spells it `\0`.
func runFakeGit(out string) {
	io.Copy(io.Discard, os.Stdin)
	os.Stdout.WriteString(strings.ReplaceAll(out, `\0`, "\x00"))
	os.Exit(0)
}

// fakeGit puts a `git` first on PATH that prints out and exits 0. It is a copy of
// this test binary (re-executed with fakeGitEnv set), so it runs on Windows as well:
// a shell script cannot stand in for git there.
func fakeGit(t *testing.T, out string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	name := "git"
	if runtime.GOOS == "windows" {
		name = "git.exe"
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), body, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(fakeGitEnv, out)
}
