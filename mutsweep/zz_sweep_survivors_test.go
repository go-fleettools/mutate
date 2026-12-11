package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A file edited by someone else during the sweep, whose original cannot be saved
// beside it (the directory is read-only), is left alone and the failure says the
// original could not be saved.
func TestEnsureRestoredSaysWhenTheOriginalCannotBeSavedBesideAnEditedFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a read-only directory does not stop this user")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "f.go")
	if err := os.WriteFile(path, []byte("their edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	err := ensureRestored(path, []byte("before"), []byte("mutant"), 0o600, nil)
	if err == nil || !strings.Contains(err.Error(), "could not be saved beside it") {
		t.Fatalf("ensureRestored = %v, want it to say the original could not be saved", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "their edit" {
		t.Errorf("the edited file holds %q", got)
	}
}
