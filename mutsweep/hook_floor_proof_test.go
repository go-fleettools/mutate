package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// provenNoRepo answers true only on git's own "not a git repository"; everything
// else, including a different 128, is "cannot prove".
func TestProvenNoRepoOnlyOnGitsNotARepository(t *testing.T) {
	if !provenNoRepo(t.TempDir()) {
		t.Error("an empty directory was not proven to be outside a repository")
	}
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	if provenNoRepo(work) {
		t.Error("a repository was proven not to be one")
	}
	if provenNoRepo(filepath.Join(t.TempDir(), "missing")) {
		t.Error("a directory that does not exist was proven to be outside a repository")
	}
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_CEILING_DIRECTORIES", "GIT_DISCOVERY_ACROSS_FILESYSTEM"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv(v, t.TempDir())
			if provenNoRepo(t.TempDir()) {
				t.Errorf("%s is set in the hook's environment, yet the directory was proven bare", v)
			}
		})
	}
}

func TestProvenNoRepoRefusesWhatIsNotThatAnswer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands in for git")
	}
	bin := t.TempDir()
	script := func(body string) {
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin)
	}
	// Dubious ownership: exit 128, a different message.
	script("echo 'fatal: detected dubious ownership in repository at /x' >&2; exit 128")
	if provenNoRepo(t.TempDir()) {
		t.Error("dubious ownership was read as not-a-repository")
	}
	// The right words under another exit status.
	script("echo 'fatal: not a git repository' >&2; exit 1")
	if provenNoRepo(t.TempDir()) {
		t.Error("exit 1 was read as not-a-repository")
	}
	// The exact answer.
	script("echo 'fatal: not a git repository (or any of the parent directories): .git' >&2; exit 128")
	if !provenNoRepo(t.TempDir()) {
		t.Error("git's own not-a-repository was not accepted")
	}
	// No git at all.
	t.Setenv("PATH", t.TempDir())
	if provenNoRepo(t.TempDir()) {
		t.Error("a missing git was read as not-a-repository")
	}
}
