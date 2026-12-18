package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"testing"
)

// When the original cannot be saved beside a changed file, the refusal carries
// BOTH the changed-underneath error and the save's own, and the message says the
// original could not be saved.
func TestARefusedRestoreThatCannotSaveTheOriginalSaysSo(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a read-only directory does not stop this user")
	}
	dir := t.TempDir()
	path := write(t, dir, "g.go", "keep me\n")
	var errb bytes.Buffer
	m, err := newMutation(path, "keep", "drop", "", &errb)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.apply(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("their edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	err = m.restore()
	if !errors.Is(err, errChangedUnderneath) || !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("restore = %v, want errChangedUnderneath joined with the permission error", err)
	}
	if !strings.Contains(errb.String(), "could NOT be saved") {
		t.Errorf("it said %q, which does not say the original was not saved", errb.String())
	}
}
