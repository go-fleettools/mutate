//go:build unix

package main

// Security review, round 3, of PR #67 at 8e3dd34304b0d02fb82c4693a6241e40977af217.
//
// R3-F3 (older than this PR): newMutation reads THROUGH a symlink (os.Stat,
// os.ReadFile) and apply renames a regular file over the name, so the link is
// gone from the first write on. The restore then finds a regular file holding
// the mutant, writes the original bytes back and answers nil: exit 0, with a
// tree that is not as it was (a symlink became a copy of its target).
//
// FAILS at the head above.

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestR3SecARestoreLeavesASymlinkedSourceASymlink(t *testing.T) {
	dir := t.TempDir()
	const orig = "package p\n\nfunc f() bool { return true }\n"
	target := filepath.Join(dir, "real.go")
	if err := os.WriteFile(target, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "p.go")
	if err := os.Symlink("real.go", path); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	m, err := newMutation(path, "return true", "return false", "r3", &stderr)
	if err != nil {
		// A refusal of a symlinked source is a sound answer too.
		return
	}
	if err := m.apply(); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); err != nil {
		// Said aloud: not the silent success this test is about.
		return
	}
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the restore answered nil and %s, a symlink before the mutation, is now %v", path, fi.Mode())
	}
	if got, _ := os.ReadFile(target); string(got) != orig {
		t.Fatalf("the link's target holds %q", got)
	}
}
