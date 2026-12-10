//go:build unix

package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// R3-C (pre-existing, informational). A source file that is a symlink comes back
// from a mutate run as a REGULAR FILE: apply and restore both rename a temporary
// over the link's name (atomicwrite.Write), so the restore writes the right bytes
// to the wrong kind of object, and git then shows a typechange.
func TestR3OpusRestoreKeepsASymlinkedSourceASymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.go")
	link := filepath.Join(dir, "link.go")
	if err := os.WriteFile(real, []byte("package p\nvar x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.go", link); err != nil {
		t.Fatal(err)
	}
	m, err := newMutation(link, "x = 1", "x = 2", "", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.apply(); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); err != nil {
		t.Fatalf("control: restore = %v", err)
	}
	fi, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("link.go is now %v, want the symlink it was", fi.Mode())
	}
}
