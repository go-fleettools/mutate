//go:build unix

package main

// Regression tests from the security review of PR #67. Each one failed at
// 216b55c, where the defect it names was present, and holds the fix in place.

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/go-fleettools/mutate/internal/atomicwrite"
)

const rvOrig = "package p\n\nconst secret = \"hunter2\"\n\nfunc f() bool { return true }\n"

const rvEdit = "package p // edited by someone else\n"

// rvMutated returns a mutation applied to a fresh file of the given mode.
func rvMutated(t *testing.T, mode os.FileMode) (*mutation, string, *bytes.Buffer) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "p.go")
	if err := os.WriteFile(path, []byte(rvOrig), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	m, err := newMutation(path, "return true", "return false", "rv", &stderr)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.apply(); err != nil {
		t.Fatal(err)
	}
	return m, path, &stderr
}

// rvHoldsOriginal fails unless name is a REGULAR file holding the original.
func rvHoldsOriginal(t *testing.T, name string) {
	t.Helper()
	fi, err := os.Lstat(name)
	if err != nil {
		t.Fatalf("the original was not saved: %v", err)
	}
	if !fi.Mode().IsRegular() {
		t.Fatalf("%s is %v, not a regular file", name, fi.Mode().Type())
	}
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b, []byte(rvOrig)) {
		t.Fatalf("%s holds %q, not the original", name, b)
	}
}

// rvRestoreWithin runs restore and fails if it has not returned in time. unblock
// names a FIFO to open for writing so a blocked reader, and the test binary,
// can end.
func rvRestoreWithin(t *testing.T, m *mutation, unblock string) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- m.restore() }()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		if w, err := os.OpenFile(unblock, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			w.Close()
		}
		t.Fatalf("restore still blocked after 10 s on the FIFO at %s: it holds the mutation's lock, so a signal cannot exit either", unblock)
		return nil
	}
}

// A 0600 file's original must not be saved beside it with a wider mode,
// whatever the umask is. At 216b55c the copy was 0644.
func TestRV_SavedCopyKeepsAPrivateFilePrivate(t *testing.T) {
	old := syscall.Umask(0o022)
	defer syscall.Umask(old)
	m, path, _ := rvMutated(t, 0o600)
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("setup: the mutated file is not 0600: %v %v", fi, err)
	}
	if err := os.WriteFile(path, []byte(rvEdit), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); !errors.Is(err, errChangedUnderneath) {
		t.Fatalf("restore over a changed file = %v, want errChangedUnderneath", err)
	}
	side := path + atomicwrite.OrigSuffix
	rvHoldsOriginal(t, side)
	fi, err := os.Stat(side)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Fatalf("saved copy has mode %o beside a 0600 file", got)
	}
}

// SaveBeside takes the mode from the TARGET, not from the caller, and when the
// target is gone it keeps only the owner's bits of what the caller asked for.
func TestRV_SaveBesideTakesTheTargetMode(t *testing.T) {
	old := syscall.Umask(0o022)
	defer syscall.Umask(old)
	dir := t.TempDir()

	private := filepath.Join(dir, "k.go")
	if err := os.WriteFile(private, []byte(rvEdit), 0o600); err != nil {
		t.Fatal(err)
	}
	side, err := atomicwrite.SaveBeside(private, []byte(rvOrig), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(side); fi.Mode().Perm() != 0o600 {
		t.Fatalf("copy of a 0600 file has mode %o", fi.Mode().Perm())
	}

	gone := filepath.Join(dir, "gone.go")
	side, err = atomicwrite.SaveBeside(gone, []byte(rvOrig), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(side); fi.Mode().Perm() != 0o600 {
		t.Fatalf("copy of a vanished file has mode %o, want 0600", fi.Mode().Perm())
	}

	// The mode recorded at read time is a ceiling: a 0600 original stays private
	// even when what now sits at the path is public.
	public := filepath.Join(dir, "pub.go")
	if err := os.WriteFile(public, []byte(rvEdit), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(public, 0o644); err != nil {
		t.Fatal(err)
	}
	side, err = atomicwrite.SaveBeside(public, []byte(rvOrig), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(side); fi.Mode().Perm() != 0o600 {
		t.Fatalf("copy of a 0600 original beside a 0644 file has mode %o, want 0600", fi.Mode().Perm())
	}

	// And a public original beside a public file is not made private for no reason.
	pub2 := filepath.Join(dir, "pub2.go")
	if err := os.WriteFile(pub2, []byte(rvEdit), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(pub2, 0o644); err != nil {
		t.Fatal(err)
	}
	side, err = atomicwrite.SaveBeside(pub2, []byte(rvOrig), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(side); fi.Mode().Perm() != 0o644 {
		t.Fatalf("copy of a 0644 original beside a 0644 file has mode %o", fi.Mode().Perm())
	}
}

// A side name already taken by DIFFERENT bytes: the earlier save is kept as it
// is AND the original is saved under a unique name. At 216b55c it was saved
// nowhere and died with the process.
func TestRV_OriginalSavedWhenSideNameTaken(t *testing.T) {
	m, path, stderr := rvMutated(t, 0o644)
	side := path + atomicwrite.OrigSuffix
	if err := os.WriteFile(side, []byte("an older save"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(rvEdit), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); !errors.Is(err, errChangedUnderneath) {
		t.Fatalf("restore over a changed file = %v, want errChangedUnderneath", err)
	}
	if b, _ := os.ReadFile(side); string(b) != "an older save" {
		t.Fatalf("the earlier save was replaced: %q", b)
	}
	if b, _ := os.ReadFile(path); string(b) != rvEdit {
		t.Fatalf("the other writer's edit was not kept: %q", b)
	}
	alt := side + ".1"
	rvHoldsOriginal(t, alt)
	if !bytes.Contains(stderr.Bytes(), []byte(alt)) {
		t.Fatalf("stderr does not name where the original went (%s): %s", alt, stderr.String())
	}
}

// A symlink at the side name pointing at a file with the same bytes is NOT the
// save: nothing would then be beside the file. At 216b55c the equality read
// followed the link and the tool answered "saved".
func TestRV_SideSymlinkIsNotASave(t *testing.T) {
	m, path, stderr := rvMutated(t, 0o644)
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.WriteFile(elsewhere, []byte(rvOrig), 0o644); err != nil {
		t.Fatal(err)
	}
	side := path + atomicwrite.OrigSuffix
	if err := os.Symlink(elsewhere, side); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(rvEdit), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); !errors.Is(err, errChangedUnderneath) {
		t.Fatalf("restore over a changed file = %v, want errChangedUnderneath", err)
	}
	if fi, err := os.Lstat(side); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the planted symlink was replaced or removed: %v %v", fi, err)
	}
	alt := side + ".1"
	rvHoldsOriginal(t, alt)
	if !bytes.Contains(stderr.Bytes(), []byte(alt)) {
		t.Fatalf("stderr does not name where the original went (%s): %s", alt, stderr.String())
	}
}

// A dangling symlink at the side name is never written through.
func TestRV_SideDanglingSymlinkNotWrittenThrough(t *testing.T) {
	m, path, _ := rvMutated(t, 0o644)
	victim := filepath.Join(t.TempDir(), "victim")
	side := path + atomicwrite.OrigSuffix
	if err := os.Symlink(victim, side); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(rvEdit), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); !errors.Is(err, errChangedUnderneath) {
		t.Fatalf("restore over a changed file = %v, want errChangedUnderneath", err)
	}
	if _, err := os.Lstat(victim); err == nil {
		t.Fatal("the save was written THROUGH the symlink")
	}
	rvHoldsOriginal(t, side+".1")
}

// A FIFO at the side name must not block the restore: it runs under the
// mutation's lock, and the signal path waits for that lock. At 216b55c the
// equality read opened the FIFO and never returned.
func TestRV_SideFIFODoesNotHangRestore(t *testing.T) {
	m, path, _ := rvMutated(t, 0o644)
	side := path + atomicwrite.OrigSuffix
	if err := syscall.Mkfifo(side, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(rvEdit), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := rvRestoreWithin(t, m, side); !errors.Is(err, errChangedUnderneath) {
		t.Fatalf("restore over a changed file = %v, want errChangedUnderneath", err)
	}
	if fi, err := os.Lstat(side); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("the FIFO was replaced or removed: %v %v", fi, err)
	}
	rvHoldsOriginal(t, side+".1")
}

// The TARGET replaced by a FIFO while mutated: the restore refuses, does not
// block, does not write over the FIFO, and saves the original beside it.
func TestRV_TargetFIFODoesNotHangRestore(t *testing.T) {
	m, path, _ := rvMutated(t, 0o644)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := rvRestoreWithin(t, m, path); !errors.Is(err, errChangedUnderneath) {
		t.Fatalf("restore over a FIFO = %v, want errChangedUnderneath", err)
	}
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
		t.Fatalf("the FIFO at the target was replaced or removed: %v %v", fi, err)
	}
	rvHoldsOriginal(t, path+atomicwrite.OrigSuffix)
}

// A target grown far past anything it is compared with is not read whole: it is
// unequal by its size alone, and the restore still refuses and saves.
func TestRV_OversizedTargetIsRefusedNotRestored(t *testing.T) {
	m, path, _ := rvMutated(t, 0o644)
	big := bytes.Repeat([]byte("x"), 4<<20)
	if err := os.WriteFile(path, big, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); !errors.Is(err, errChangedUnderneath) {
		t.Fatalf("restore over a changed file = %v, want errChangedUnderneath", err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Size() != int64(len(big)) {
		t.Fatalf("the other writer's file was not kept: %v %v", fi, err)
	}
	rvHoldsOriginal(t, path+atomicwrite.OrigSuffix)
}

// A second restore (the signal handler after the main goroutine, or the
// deferred one) repeats the first refusal instead of answering nil, and saves
// nothing twice.
func TestRV_SecondRestoreRepeatsTheRefusal(t *testing.T) {
	m, path, _ := rvMutated(t, 0o644)
	if err := os.WriteFile(path, []byte(rvEdit), 0o644); err != nil {
		t.Fatal(err)
	}
	first := m.restore()
	if !errors.Is(first, errChangedUnderneath) {
		t.Fatalf("first restore = %v, want errChangedUnderneath", first)
	}
	if second := m.restore(); !errors.Is(second, errChangedUnderneath) {
		t.Fatalf("second restore = %v, want the first refusal again", second)
	}
	side := path + atomicwrite.OrigSuffix
	rvHoldsOriginal(t, side)
	if _, err := os.Lstat(side + ".1"); err == nil {
		t.Fatal("the second restore saved a second copy")
	}
}
