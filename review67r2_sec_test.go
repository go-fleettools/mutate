//go:build unix

package main

// Security re-review of PR #67 at ab841b61db2894daf5c88073c33d35c2ba82c3bf.
//
// R2-F1: the copy of the ORIGINAL takes its mode from whatever sits at the
// path when the restore is refused (atomicwrite.SaveBeside stats the path),
// not from the file the original bytes were read from. The path is, by the
// very condition that leads here, no longer that file: another writer put
// something else there. A writer that recreates the file (git checkout, git
// stash, an editor saving through a rename) gives it 0644 under the usual
// umask, and the private original is then saved world-readable beside it.
//
// Both tests FAIL at the head above. They pass once the mode is recorded when
// the original is read and the copy is never wider than that.

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

const r2Orig = "package p\n\nconst secret = \"hunter2\"\n\nfunc f() bool { return true }\n"

// r2Mutated applies a mutation to a fresh 0600 file.
func r2Mutated(t *testing.T) (*mutation, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "p.go")
	if err := os.WriteFile(path, []byte(r2Orig), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	m, err := newMutation(path, "return true", "return false", "r2", &stderr)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.apply(); err != nil {
		t.Fatal(err)
	}
	return m, path
}

// r2CopyIsPrivate fails unless the side copy holds the original and is no
// wider than the 0600 the original had.
func r2CopyIsPrivate(t *testing.T, path string) {
	t.Helper()
	side := path + ".mutsweep-orig"
	fi, err := os.Lstat(side)
	if err != nil {
		t.Fatalf("the original was not saved: %v", err)
	}
	got, err := os.ReadFile(side)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, []byte(r2Orig)) {
		t.Fatalf("control: %s does not hold the original: %q", side, got)
	}
	if perm := fi.Mode().Perm(); perm&^0o600 != 0 {
		t.Fatalf("the original was read from a 0600 file and its copy %s is %v: readable by others", side, perm)
	}
}

// The other writer recreates the file, as `git checkout -- p.go` does: a new
// inode, mode 0644, renamed over the name.
func TestR2SecCopyOfAPrivateOriginalStaysPrivateWhenTheFileIsRecreated(t *testing.T) {
	m, path := r2Mutated(t)
	fresh := path + ".fresh"
	if err := os.WriteFile(fresh, []byte("package p // checked out again\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(fresh, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(fresh, path); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); err == nil {
		t.Fatal("control: the restore was not refused")
	}
	r2CopyIsPrivate(t, path)
}

// The path now holds a symlink to a world-readable file. The read refuses it
// (not a regular file), and the save then stats THROUGH it for the mode.
func TestR2SecCopyOfAPrivateOriginalStaysPrivateWhenThePathIsASymlink(t *testing.T) {
	m, path := r2Mutated(t)
	public := filepath.Join(filepath.Dir(path), "public.txt")
	if err := os.WriteFile(public, []byte("anything\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(public, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(public, path); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); err == nil {
		t.Fatal("control: the restore was not refused")
	}
	r2CopyIsPrivate(t, path)
}
