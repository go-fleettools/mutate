//go:build !windows

package main

// Round 2 of the security review of #61: the profile a test run leaves is read
// by name, and the test binary can change what the name is.

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestReadProfileRefusesALink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "outside")
	if err := os.WriteFile(target, []byte("mode: set\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "cover.out")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if b, err := readProfile(link); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("a link was read: %q, %v", b, err)
	}
}

func TestReadProfileDoesNotWaitOnAFIFO(t *testing.T) {
	p := filepath.Join(t.TempDir(), "cover.out")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skip(err)
	}
	done := make(chan error, 1)
	go func() { _, err := readProfile(p); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a FIFO was read")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("readProfile blocked on a FIFO")
	}
}

// The name is a regular file when looked at, and a FIFO when opened: the
// descriptor, not the name, is what is checked.
func TestReadProfileChecksTheOpenedFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "cover.out")
	if err := os.WriteFile(p, []byte("mode: set\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := openProfile
	defer func() { openProfile = old }()
	openProfile = func(string) (*os.File, error) { return os.Open("/dev/null") }
	if _, err := readProfile(p); err == nil || !strings.Contains(err.Error(), "changed while") {
		t.Errorf("another file was read in its place: %v", err)
	}
	openProfile = func(string) (*os.File, error) { return os.Open(p + "-missing") }
	if _, err := readProfile(p); err == nil || !os.IsNotExist(err) {
		t.Errorf("an open failure must be the open's own error: %v", err)
	}
	openProfile = func(string) (*os.File, error) {
		f, err := os.Open(p)
		f.Close()
		return f, err
	}
	if _, err := readProfile(p); err == nil || !strings.Contains(err.Error(), "changed while") {
		t.Errorf("a file that cannot be examined was read: %v", err)
	}
	// The same file, but not readable: the read error is the answer.
	openProfile = func(string) (*os.File, error) { return os.OpenFile(p, os.O_WRONLY, 0) }
	if _, err := readProfile(p); err == nil || strings.Contains(err.Error(), "changed while") {
		t.Errorf("an unreadable profile: %v", err)
	}
}

func TestRemoveOnSignalRemovesTheScratch(t *testing.T) {
	oldRm, oldExit := removeAll, osExit
	defer func() { removeAll, osExit = oldRm, oldExit }()
	got := make(chan string, 1)
	removeAll = func(p string) error { got <- p; return nil }
	code := make(chan int, 1)
	osExit = func(c int) { code <- c }
	stop := removeOnSignal("scratch-dir")
	defer stop()
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-got:
		if p != "scratch-dir" {
			t.Errorf("removed %q", p)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the scratch directory was not removed on SIGTERM")
	}
	if c := <-code; c != 130 {
		t.Errorf("exit code %d", c)
	}
}
