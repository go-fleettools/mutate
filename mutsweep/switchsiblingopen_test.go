package mutsweep

import (
	"os"
	"path/filepath"
	"testing"
)

// TestReadSiblingFailedOpenIsNil holds the two facts readSibling relies on instead of a
// check of openSibling's error: a failed openSibling gives a nil *os.File, and Stat and
// Close on a nil *os.File return an error instead of panicking. If either stops being
// true, readSibling could read a handle it was refused, and this test fails first.
func TestReadSiblingFailedOpenIsNil(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("readSibling / openSibling panicked on a failed open: %v", r)
		}
	}()

	var nilFile *os.File
	if fi, err := nilFile.Stat(); err == nil || fi != nil {
		t.Errorf("Stat on a nil *os.File = (%v, %v), want (nil, an error)", fi, err)
	}
	if err := nilFile.Close(); err == nil {
		t.Errorf("Close on a nil *os.File = nil, want an error")
	}

	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.go")
	cases := map[string]string{"missing": missing}

	target := filepath.Join(dir, "target.go")
	if err := os.WriteFile(target, []byte("package p\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.go")
	if err := os.Symlink(target, link); err == nil {
		cases["symlink"] = link
	} else {
		t.Logf("no symlink on this system (%v): the missing-file case still runs", err)
	}

	for name, path := range cases {
		fh, err := openSibling(path)
		if err == nil {
			fh.Close()
			t.Errorf("%s: openSibling(%q) succeeded, want an error", name, path)
			continue
		}
		if fh != nil {
			fh.Close()
			t.Errorf("%s: openSibling(%q) returned a non-nil *os.File with error %v", name, path, err)
		}
		if got := readSibling(path); got != nil {
			t.Errorf("%s: readSibling(%q) = %q, want nil", name, path, got)
		}
	}

	// The regular file the link points at is still read: the case that must not be lost.
	if got := readSibling(target); string(got) != "package p\n" {
		t.Errorf("readSibling(%q) = %q, want %q", target, got, "package p\n")
	}
}
