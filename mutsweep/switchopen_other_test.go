//go:build !unix

package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Where there is no flag that refuses a link, openSibling looks at the name first: a
// regular file opens, a missing name, a directory and a link do not. The window between
// the look and the open is stated in switchopen_other.go and costs one bounded read.
func TestOpenSiblingWithoutNoFollowRefusesWhatIsNotARegularFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.go")
	if err := os.WriteFile(file, []byte("package g\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fh, err := openSibling(file)
	if err != nil {
		t.Fatalf("a regular file did not open: %v", err)
	}
	fh.Close()
	if _, err := openSibling(filepath.Join(dir, "missing.go")); err == nil {
		t.Errorf("a name that is not there opened")
	}
	if _, err := openSibling(dir); !errors.Is(err, os.ErrInvalid) {
		t.Errorf("a directory: error %v, want os.ErrInvalid", err)
	}
	link := filepath.Join(dir, "b.go")
	if err := os.Symlink(file, link); err != nil {
		t.Skipf("no symbolic link here: %v", err)
	}
	if _, err := openSibling(link); !errors.Is(err, os.ErrInvalid) {
		t.Errorf("a symbolic link: error %v, want os.ErrInvalid", err)
	}
}
