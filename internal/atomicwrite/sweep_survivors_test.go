package atomicwrite

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

// skipIfModesDoNotBind skips a test that needs a mode-0 file to be unreadable.
func skipIfModesDoNotBind(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a mode-0 file is still readable here")
	}
}

// A link error that says ErrUnsupported (and is no Errno) is "no hard links":
// the exclusive create takes over.
func TestAnErrUnsupportedLinkFallsBackToExclusiveCreate(t *testing.T) {
	old := link
	t.Cleanup(func() { link = old })
	link = func(_, _ string) error { return fmt.Errorf("link: %w", errors.ErrUnsupported) }
	path := filepath.Join(t.TempDir(), "f")
	if err := WriteNew(path, []byte("data"), 0o600); err != nil {
		t.Fatalf("WriteNew with ErrUnsupported links: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "data" {
		t.Errorf("content = %q", got)
	}
}

// SaveBeside answers a WriteNew error that is not "exists" at once, without
// searching for another name.
func TestSaveBesideReturnsAHardErrorWithoutTryingOtherNames(t *testing.T) {
	old := link
	t.Cleanup(func() { link = old })
	link = func(_, _ string) error { return syscall.EACCES }
	path := filepath.Join(t.TempDir(), "f")
	side, err := SaveBeside(path, []byte("orig"), 0o600)
	if !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("err = %v, want permission", err)
	}
	if side != path+OrigSuffix {
		t.Errorf("side = %q, want %q", side, path+OrigSuffix)
	}
	if _, serr := os.Lstat(path + OrigSuffix + ".1"); serr == nil {
		t.Errorf("a unique name was tried after a hard error")
	}
}

// A copy that cannot be read back (the source's mode is 0, so is the copy's) is
// still the answer when WriteNew just made it: success is not re-judged by
// reading the file.
func TestSaveBesideTrustsASuccessfulWriteWithoutReadingItBack(t *testing.T) {
	skipIfModesDoNotBind(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	side, err := SaveBeside(path, []byte("orig"), 0o600)
	if err != nil || side != path+OrigSuffix {
		t.Fatalf("SaveBeside = %q, %v; want %q", side, err, path+OrigSuffix)
	}
	if _, serr := os.Lstat(path + OrigSuffix + ".1"); serr == nil {
		t.Errorf("a second copy was made after a successful first")
	}
}

// The same for the unique name: the first free one is returned as made.
func TestSaveBesideTrustsASuccessfulUniqueWriteWithoutReadingItBack(t *testing.T) {
	skipIfModesDoNotBind(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "f")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+OrigSuffix, []byte("someone else's"), 0o600); err != nil {
		t.Fatal(err)
	}
	side, err := SaveBeside(path, []byte("orig"), 0o600)
	if err != nil || side != path+OrigSuffix+".1" {
		t.Fatalf("SaveBeside = %q, %v; want %q", side, err, path+OrigSuffix+".1")
	}
	if _, serr := os.Lstat(path + OrigSuffix + ".2"); serr == nil {
		t.Errorf("a third name was used after the second succeeded")
	}
}

// ReadBounded answers the error of each step as it is: a missing file is
// ErrNotExist, and an unreadable one is a permission error, not a nil file.
func TestReadBoundedReportsTheErrorOfEachStep(t *testing.T) {
	dir := t.TempDir()
	func() {
		// A guard removed from ReadBounded dereferences a nil FileInfo: say so
		// as an assertion, not a crash.
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("ReadBounded of a missing file panicked: %v", r)
			}
		}()
		if b, err := ReadBounded(filepath.Join(dir, "missing"), 10); !errors.Is(err, fs.ErrNotExist) || b != nil {
			t.Errorf("missing: %q, %v", b, err)
		}
	}()
	skipIfModesDoNotBind(t)
	p := filepath.Join(dir, "locked")
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	if b, err := ReadBounded(p, 10); !errors.Is(err, fs.ErrPermission) || b != nil {
		t.Errorf("unreadable: %q, %v; want a permission error", b, err)
	}
}
