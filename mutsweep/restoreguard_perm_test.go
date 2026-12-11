//go:build unix

package main

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// ensureRestored's copy of a changed file is never wider than the mode the
// original was read from, whatever now sits at the path (R2-F1).
func TestEnsureRestoredCopyIsNoWiderThanTheModeItWasReadFrom(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.go")
	if err := os.WriteFile(path, []byte("someone else's edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	err := ensureRestored(path, []byte("original\n"), []byte("mutant\n"), 0o600, nil)
	if err == nil || !strings.Contains(err.Error(), "someone else") {
		t.Fatalf("control: the restore was not refused: %v", err)
	}
	fi, serr := os.Lstat(path + ".mutsweep-orig")
	if serr != nil {
		t.Fatal(serr)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Fatalf("the copy is %v, want 0600", got)
	}
}

// A foreign edit NOT longer than either side passes the bounded read, so only
// the "is it the mutant" comparison refuses it: it is kept, never overwritten.
func TestEnsureRestoredKeepsAShortForeignEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.go")
	const theirs = "theirs\n"
	if err := os.WriteFile(path, []byte(theirs), 0o600); err != nil {
		t.Fatal(err)
	}
	err := ensureRestored(path, []byte("original\n"), []byte("mutant!!\n"), 0o600, nil)
	if err == nil || !strings.Contains(err.Error(), "NOT RESTORED") {
		t.Fatalf("got %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != theirs {
		t.Fatalf("the file holds %q: the other writer's edit was erased", got)
	}
	if got, _ := os.ReadFile(path + ".mutsweep-orig"); string(got) != "original\n" {
		t.Fatalf("the original beside it holds %q", got)
	}
}

// A FIFO at the path must not block the read (R2-F2).
func TestEnsureRestoredDoesNotBlockOnAFifo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.go")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skip(err)
	}
	done := make(chan error, 1)
	go func() { done <- ensureRestored(path, []byte("o\n"), []byte("m\n"), 0o600, nil) }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "NOT RESTORED") {
			t.Fatalf("got %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ensureRestored blocked on a FIFO")
	}
}

// A file far longer than either side is refused unread, and the original kept.
func TestEnsureRestoredRefusesAnOversizeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.go")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 4096)), 0o600); err != nil {
		t.Fatal(err)
	}
	err := ensureRestored(path, []byte("o\n"), []byte("m\n"), 0o600, nil)
	if err == nil || !strings.Contains(err.Error(), "NOT RESTORED") {
		t.Fatalf("got %v", err)
	}
	if _, serr := os.Lstat(path + ".mutsweep-orig"); serr != nil {
		t.Fatalf("the original was not kept: %v", serr)
	}
}
