//go:build unix

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// R3 (opus, "no test drives the recording in oneMutation"): the mode the copy of a
// changed file gets is the one oneMutation recorded when it READ the file. The
// stub replaces the file by a NEW public one, as another writer would, so the
// copy beside it can only be private if the recording happened: with none it is 0000.
func TestOneMutationRecordsTheModeTheOriginalWasReadFrom(t *testing.T) {
	bin := stubMutate(t)
	dir := t.TempDir()
	write(t, dir, "x.go", oneGuard)
	path := filepath.Join(dir, "x.go")
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STUB_EXIT", "1")
	t.Setenv("STUB_REPLACE", path)
	got := oneMutation(config{dir: dir, timeout: time.Minute, mutate: bin}, oneGuardOf(t, dir)[0], []string{"true"})
	if got.verdict != restoreFail || !strings.Contains(got.note, "NOT RESTORED") {
		t.Fatalf("control: verdict %q (%s), want the foreign edit refused", got.verdict, got.note)
	}
	fi, err := os.Lstat(path + ".mutsweep-orig")
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Errorf("the copy is %v, want the 0600 the original was read from", perm)
	}
}

// R3-A end to end: a symlinked source that mutate never touched is not a foreign
// edit, and nothing is written beside it.
func TestOneMutationOnAnUntouchedSymlinkedSourceIsNotAFailure(t *testing.T) {
	bin := stubMutate(t)
	dir := t.TempDir()
	write(t, dir, "real.txt", oneGuard)
	if err := os.Symlink("real.txt", filepath.Join(dir, "x.go")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STUB_EXIT", "7")
	t.Setenv("STUB_OUT", "something unexpected\n")
	got := oneMutation(config{dir: dir, timeout: time.Minute, mutate: bin}, oneGuardOf(t, dir)[0], []string{"true"})
	if got.verdict == restoreFail {
		t.Fatalf("an untouched symlinked source stopped the sweep: %s", got.note)
	}
	if _, err := os.Lstat(filepath.Join(dir, "x.go.mutsweep-orig")); err == nil {
		t.Error("a copy was kept beside a file nobody changed")
	}
}

// The restore of last resort puts a symlinked source back THROUGH the link: the
// link stays a link and its target holds the original.
func TestEnsureRestoredPutsASymlinkedSourceBackThroughTheLink(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real.go"), filepath.Join(dir, "link.go")
	before, mutant := []byte("package p // a\n"), []byte("package p // b\n")
	if err := os.WriteFile(real, mutant, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.go", link); err != nil {
		t.Fatal(err)
	}
	if err := ensureRestored(link, before, mutant, 0o644, nil); err == nil || !strings.Contains(err.Error(), "put back") {
		t.Fatalf("got %v, want the 'put back' report", err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is now %v (%v)", fi, err)
	}
	if got, _ := os.ReadFile(real); string(got) != string(before) {
		t.Errorf("the target holds %q", got)
	}
}

// A dangling link is no file at all: the original is kept beside it.
func TestEnsureRestoredKeepsTheOriginalOfADanglingLink(t *testing.T) {
	link := filepath.Join(t.TempDir(), "link.go")
	if err := os.Symlink("nowhere.go", link); err != nil {
		t.Fatal(err)
	}
	if err := ensureRestored(link, []byte("original\n"), []byte("mutant\n"), 0o600, nil); err == nil {
		t.Fatal("a dangling link was not reported")
	}
	if got, _ := os.ReadFile(link + ".mutsweep-orig"); string(got) != "original\n" {
		t.Errorf("the copy holds %q", got)
	}
}

// A read that FAILED must not be read as an empty file: when the original is
// itself empty, a vanished file would compare equal to it and pass for restored.
func TestEnsureRestoredDoesNotTakeAFailedReadForAnEmptyOriginal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gone.go")
	if err := ensureRestored(path, []byte{}, []byte("mutant\n"), 0o600, nil); err == nil || !strings.Contains(err.Error(), "NOT RESTORED") {
		t.Fatalf("a vanished file with an empty original was taken for restored: %v", err)
	}
	if _, err := os.Lstat(path + ".mutsweep-orig"); err != nil {
		t.Errorf("the original was not kept: %v", err)
	}
}
