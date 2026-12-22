//go:build unix

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A symlink is no sibling, and a pipe with no writer is no sibling that is waited on
// (#91 N5): the kind is read from the handle opened without following a link and
// without blocking, so no gap between a look at the name and the open remains.
func TestASymlinkOrAPipeIsNotReadAsASibling(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.go")
	if err := os.WriteFile(target, []byte("package g\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.go")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	fifo := filepath.Join(dir, "fifo.go")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("no fifos here:", err)
	}
	for name, p := range map[string]string{"symlink": link, "fifo": fifo} {
		done := make(chan []byte, 1)
		go func() { done <- readSibling(p) }()
		select {
		case got := <-done:
			if got != nil {
				t.Errorf("a %s read as %d bytes, want none", name, len(got))
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("the read of a %s did not return: it waits on the open", name)
		}
	}
	if got := readSibling(target); string(got) != "package g\n" {
		t.Errorf("the regular file read as %q", got)
	}
}

// The open itself refuses a link and does not wait: a test that the flags are what
// does it, not a look at the name beforehand.
func TestTheOpenOfASiblingRefusesALinkAndDoesNotWaitOnAPipe(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "t.go")
	if err := os.WriteFile(target, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "l.go")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if f, err := openSibling(link); err == nil {
		f.Close()
		t.Error("the open of a symlink succeeded")
	}
	fifo := filepath.Join(dir, "f.go")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("no fifos here:", err)
	}
	done := make(chan struct{})
	go func() {
		if f, err := openSibling(fifo); err == nil {
			f.Close()
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the open of a pipe with no writer did not return")
	}
}
