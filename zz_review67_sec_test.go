//go:build unix

package main

// Security review proofs for PR #67 at 216b55c. Each test PASSES when the
// behaviour it describes is present, and logs what it measured.

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/go-fleettools/mutate/internal/atomicwrite"
)

const rvOrig = "package p\n\nconst secret = \"hunter2\"\n\nfunc f() bool { return true }\n"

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

// F1: a 0600 file's original is saved beside it at 0644, whatever the umask.
func TestRV_SecretModeWidened(t *testing.T) {
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	m, path, _ := rvMutated(t, 0o600)
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("setup: mutated file is %v, want 0600", fi.Mode().Perm())
	}
	// Someone else edits the file while it is mutated.
	if err := os.WriteFile(path, []byte("package p // edited\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); err == nil {
		t.Fatal("restore accepted a changed file")
	}
	fi, err := os.Stat(path + atomicwrite.OrigSuffix)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("target mode 0600, umask 077, saved copy mode = %v", fi.Mode().Perm())
	if fi.Mode().Perm() != 0o644 {
		t.Fatalf("NOT widened: %v", fi.Mode().Perm())
	}
}

// F1b: the same through the sweep's entry point (hard-coded 0o644).
func TestRV_SaveBesideIgnoresTargetMode(t *testing.T) {
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	dir := t.TempDir()
	path := filepath.Join(dir, "k.go")
	if err := os.WriteFile(path, []byte("edited"), 0o600); err != nil {
		t.Fatal(err)
	}
	side, err := atomicwrite.SaveBeside(path, []byte(rvOrig), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(side)
	t.Logf("saved copy mode = %v", fi.Mode().Perm())
	if fi.Mode().Perm() != 0o644 {
		t.Fatalf("NOT widened: %v", fi.Mode().Perm())
	}
}

// F2: a side name already taken by DIFFERENT bytes: nothing is saved, and the
// original then exists only in the memory of a process about to exit 4.
func TestRV_OriginalLostWhenSideNameTaken(t *testing.T) {
	m, path, stderr := rvMutated(t, 0o644)
	side := path + atomicwrite.OrigSuffix
	if err := os.WriteFile(side, []byte("an older save"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package p // edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); err == nil {
		t.Fatal("restore accepted a changed file")
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	found := false
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(filepath.Dir(path), e.Name()))
		if bytes.Equal(b, []byte(rvOrig)) {
			found = true
		}
		t.Logf("left in dir: %s", e.Name())
	}
	t.Logf("stderr: %s", stderr.String())
	if found {
		t.Fatal("the original IS on disk somewhere: finding not present")
	}
}

// F3: the side name is a symlink: the equality read FOLLOWS it, so a link to a
// file with the same bytes anywhere answers "saved" though nothing was written
// beside the file.
func TestRV_SideSymlinkFollowed(t *testing.T) {
	m, path, stderr := rvMutated(t, 0o644)
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.WriteFile(elsewhere, []byte(rvOrig), 0o644); err != nil {
		t.Fatal(err)
	}
	side := path + atomicwrite.OrigSuffix
	if err := os.Symlink(elsewhere, side); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package p // edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = m.restore()
	fi, _ := os.Lstat(side)
	t.Logf("side is still a symlink: %v; stderr: %s", fi.Mode()&os.ModeSymlink != 0, stderr.String())
	if !bytes.Contains(stderr.Bytes(), []byte("Its original bytes are in")) {
		t.Fatal("did not claim a save through the symlink: finding not present")
	}
}

// F4: the side name is a FIFO (or a symlink to one): the equality read blocks
// for ever, holding the mutation's lock, so the signal path cannot exit either.
func TestRV_SideFIFOHangsRestore(t *testing.T) {
	m, path, _ := rvMutated(t, 0o644)
	side := path + atomicwrite.OrigSuffix
	if err := syscall.Mkfifo(side, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package p // edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = m.restore(); close(done) }()
	select {
	case <-done:
		t.Fatal("restore returned: finding not present")
	case <-time.After(2 * time.Second):
		t.Log("restore still blocked after 2 s on a FIFO at the side name")
	}
	// Release the blocked reader so the test binary can end.
	if w, err := os.OpenFile(side, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
		w.Close()
	}
	<-done
}

// F5: the TARGET replaced by a FIFO while mutated: restore's new read blocks.
func TestRV_TargetFIFOHangsRestore(t *testing.T) {
	m, path, _ := rvMutated(t, 0o644)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = m.restore(); close(done) }()
	select {
	case <-done:
		t.Fatal("restore returned: finding not present")
	case <-time.After(2 * time.Second):
		t.Log("restore still blocked after 2 s on a FIFO at the target")
	}
	if w, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
		w.Close()
	}
	<-done
}

// F6: compare then write is two steps: an edit landing between them is erased.
// The seam is the mutation's own write field.
func TestRV_EditBetweenCompareAndWriteIsErased(t *testing.T) {
	m, path, _ := rvMutated(t, 0o644)
	real := m.write
	m.write = func(p string, data []byte, perm os.FileMode) error {
		// The other writer lands here: after the compare, before the rename.
		if err := os.WriteFile(p, []byte("package p // one hour of work\n"), 0o644); err != nil {
			return err
		}
		return real(p, data, perm)
	}
	if err := m.restore(); err != nil {
		t.Fatalf("restore refused: %v", err)
	}
	b, _ := os.ReadFile(path)
	_, serr := os.Stat(path + atomicwrite.OrigSuffix)
	t.Logf("file holds the original again: %v; side copy exists: %v", bytes.Equal(b, []byte(rvOrig)), serr == nil)
	if !bytes.Equal(b, []byte(rvOrig)) {
		t.Fatal("edit survived: finding not present")
	}
}

// Control: a symlink planted at the side name is NOT written through.
func TestRV_Control_DanglingSymlinkNotWrittenThrough(t *testing.T) {
	m, path, _ := rvMutated(t, 0o644)
	victim := filepath.Join(t.TempDir(), "victim")
	side := path + atomicwrite.OrigSuffix
	if err := os.Symlink(victim, side); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package p // edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.restore(); err == nil {
		t.Fatal("restore accepted")
	}
	if _, err := os.Stat(victim); err == nil {
		t.Fatal("WROTE THROUGH the symlink")
	}
	_ = io.Discard
}
