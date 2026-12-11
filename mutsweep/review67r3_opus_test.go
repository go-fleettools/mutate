//go:build unix

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// R3-A. A swept source file that is a SYMLINK (os.ReadDir lists it, guards.go:354-357)
// and that mutate never wrote (mutate refused, could not start, was killed before
// apply) still holds exactly `before`. Before this PR ensureRestored read it through
// the link, found the original, and answered nil. Now ReadBounded refuses the link
// (ErrNotRegular) and ensureRestored calls it "changed by someone else": a
// restoreFailure that stops the sweep, plus a stray .mutsweep-orig beside it.
func TestR3OpusUntouchedSymlinkedSourceIsNotAForeignEdit(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.go")
	link := filepath.Join(dir, "link.go")
	before := []byte("package p\n\nfunc f(x int) bool { return x > 0 }\n")
	if err := os.WriteFile(real, before, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.go", link); err != nil {
		t.Fatal(err)
	}
	mutant := []byte("package p\n\nfunc f(x int) bool { return x >= 0 }\n")
	if err := ensureRestored(link, before, mutant, 0o644, nil); err != nil {
		t.Errorf("ensureRestored on an untouched symlinked file = %v, want nil (it holds the original)", err)
	}
	if _, err := os.Lstat(link + ".mutsweep-orig"); err == nil {
		t.Errorf("a .mutsweep-orig was written beside a file nobody changed")
	}
}

// R3-B. README.md:889-897 says the sweep's last-resort restore, like mutate, keeps
// the original beside a file that VANISHED. ensureRestored (sweep.go:622-629) answers
// "RESTORE IMPOSSIBLE: cannot read" and saves nothing: `before` is the only copy and
// it dies with the process. mutate's keepApart (main.go:437-449) does save it.
func TestR3OpusSweepKeepsTheOriginalOfAVanishedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gone.go")
	before := []byte("package p // uncommitted work\n")
	err := ensureRestored(path, before, []byte("package q\n"), 0o600, nil)
	if err == nil {
		t.Fatal("control: a vanished file was not reported")
	}
	got, rerr := os.ReadFile(path + ".mutsweep-orig")
	if rerr != nil || string(got) != string(before) {
		t.Errorf("original of the vanished file not kept beside it (%v): %v", rerr, err)
	}
}
