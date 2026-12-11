package atomicwrite

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func TestReadBoundedRefusesWhatIsNotAComparableRegularFile(t *testing.T) {
	posixOnly(t)
	dir := t.TempDir()
	reg := filepath.Join(dir, "r")
	if err := os.WriteFile(reg, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadBounded(reg, 3); err != nil || string(got) != "abc" {
		t.Errorf("exact size = %q, %v", got, err)
	}
	if got, err := ReadBounded(reg, 10); err != nil || string(got) != "abc" {
		t.Errorf("shorter file = %q, %v", got, err)
	}
	if _, err := ReadBounded(reg, 2); !errors.Is(err, ErrTooLong) {
		t.Errorf("longer file = %v, want ErrTooLong", err)
	}
	if _, err := ReadBounded(reg, 0); !errors.Is(err, ErrTooLong) {
		t.Errorf("limit 0 = %v, want ErrTooLong (never equal to an empty original)", err)
	}
	link := filepath.Join(dir, "l")
	if err := os.Symlink(reg, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadBounded(link, 3); !errors.Is(err, ErrNotRegular) {
		t.Errorf("symlink = %v, want ErrNotRegular", err)
	}
	if _, err := ReadBounded(filepath.Join(dir, "none"), 3); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing = %v", err)
	}
}

// posixOnly skips what only a POSIX filesystem can be asked.
//
// Windows has no permission bits — Go maps a file's mode to the read-only
// attribute — and a read-only DIRECTORY there does not stop a file being
// created inside it. Both are needed to arrange a real failure, so those tests
// are POSIX-only.
//
// ⚠ This is part of why the per-step failures below are INJECTED rather than
// arranged: an injected error is the same error on every platform, so the five
// guards it holds are held on Windows too.
func posixOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs POSIX directory permissions and mode bits")
	}
}

func TestItReplacesTheContents(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "g.go")
	if err := os.WriteFile(path, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, []byte("after\n"), 0o644); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "after\n" {
		t.Errorf("contents = %q", got)
	}
}

// It must also create a file that does not exist yet, since that is what a
// plain WriteFile did.
func TestItCreatesAFileThatIsNotThereYet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.go")
	if err := Write(path, []byte("fresh\n"), 0o600); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "fresh\n" {
		t.Errorf("contents = %q", got)
	}
}

// ⛔⛔ THE DISCRIMINATOR, and the whole reason this package exists.
//
// ⚠ IT DOES NOT REPRODUCE A SIGKILL. Killing a process inside the truncate
// window is not something a test can schedule. What it pins is the property
// that makes a kill survivable: the target is NEVER OPENED FOR TRUNCATION, so
// a write that cannot complete leaves the old bytes untouched.
//
// An unwritable DIRECTORY is the one failure a test can arrange that separates
// the two implementations. os.WriteFile does not need to create anything — it
// opens the existing file with O_TRUNC, which the directory's permissions do
// not govern — so it succeeds in emptying the file. CreateTemp needs to make a
// new entry, fails, and nothing is touched.
//
// Swap Write's body for os.WriteFile and this test goes red with "the file was
// emptied by a write that could not complete".
func TestTheOriginalSurvivesAWriteThatCannotComplete(t *testing.T) {
	posixOnly(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "g.go")
	const original = "package g\n\n// 434 lines of somebody's afternoon\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	// r-x: existing files stay writable, new entries cannot be made.
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	// Put it back, or t.TempDir cannot clean up after itself.
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	err := Write(path, []byte("mutated\n"), 0o644)
	if err == nil {
		t.Fatal("a write into an unwritable directory reported success")
	}

	got, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("the file is gone: %v", readErr)
	}
	if len(got) == 0 {
		t.Fatal("the file was emptied by a write that could not complete — this is the 2026-11-21 defect")
	}
	if string(got) != original {
		t.Errorf("contents changed to %q", got)
	}
}

// ⛔ A FILE THAT IS THERE KEEPS THE MODE IT HAD, whatever the caller passes.
// CreateTemp makes its file 0o600 and the rename installs that new inode, so
// without the chmod every file a sweep touched would come back private — and a
// caller passing 0o644, as all of them used to, would WIDEN a 0o600 file. The
// second argument is for a file that does not exist; the mode of one that does
// is the file's own business.
func TestAFileThatIsThereKeepsTheModeItHad(t *testing.T) {
	posixOnly(t)
	for _, had := range []os.FileMode{0o600, 0o644, 0o755} {
		dir := t.TempDir()
		path := filepath.Join(dir, "g.go")
		if err := os.WriteFile(path, []byte("x\n"), had); err != nil {
			t.Fatal(err)
		}
		// Asked for something else entirely, on purpose.
		if err := Write(path, []byte("y\n"), 0o666); err != nil {
			t.Fatalf("Write: %v", err)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != had {
			t.Errorf("mode = %o, want the %o it had", got, had)
		}
	}
}

// And a file that is NOT there gets the mode asked for, which is the only case
// the argument governs.
func TestAFileThatIsNotThereGetsTheModeAskedFor(t *testing.T) {
	posixOnly(t)
	for _, perm := range []os.FileMode{0o600, 0o644, 0o755} {
		path := filepath.Join(t.TempDir(), "new.go")
		if err := Write(path, []byte("y\n"), perm); err != nil {
			t.Fatalf("Write: %v", err)
		}
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != perm {
			t.Errorf("mode = %o, want %o", got, perm)
		}
	}
}

// A sweep makes thousands of writes. One leftover temporary per write would
// fill the directory it is sweeping, and the next `go build ./...` would try
// to compile them.
func TestNoTemporaryFileIsLeftBehind(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "g.go")
	if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if err := Write(path, []byte("y\n"), 0o644); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("the directory holds %d entries, want 1: %v", len(entries), names)
	}
}

// And a refused write leaves none either: the directory it would not touch
// must not end up holding a stray temporary from the attempt.
func TestARefusedWriteLeavesNothingBehind(t *testing.T) {
	posixOnly(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "g.go")
	if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(sub, "h.go")
	if err := os.WriteFile(inner, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sub, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(sub, 0o700) })

	if err := Write(inner, []byte("y\n"), 0o644); err == nil {
		t.Fatal("a write into an unwritable directory reported success")
	}
	entries, err := os.ReadDir(sub)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("the directory holds %d entries, want 1", len(entries))
	}
}

// ⛔ THE STAND-IN IS ASSERTED BY ITS TYPE, NOT BY CALLING IT, and the order of
// these two checks is the point. A nil *os.File inside a non-nil interface is
// not nil to the language, so `tmp == nil` would be false and `tmp.Name()`
// would CRASH — the very thing the stand-in exists to prevent would be
// reported as a panic again. Asking what it IS fails by assertion instead.
func TestTheWrapperNeverHandsBackTheNilFileItself(t *testing.T) {
	posixOnly(t)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	tmp, err := createTemp(dir, "x-*")
	if err == nil {
		t.Fatal("making a temporary file in an unwritable directory reported success")
	}
	if _, isFile := tmp.(*os.File); isFile {
		t.Fatal("it handed back the *os.File itself, which is nil here: Name() crashes instead of answering")
	}
	if got := tmp.Name(); got != "" {
		t.Errorf("Name() = %q, want the empty string", got)
	}
}

// fakeTemp is a real temporary file that fails at ONE named step, so each
// guard can be asked about on its own.
type fakeTemp struct {
	file *os.File
	fail string
	err  error
}

func (f *fakeTemp) Write(p []byte) (int, error) {
	if f.fail == "write" {
		return 0, f.err
	}
	return f.file.Write(p)
}

func (f *fakeTemp) Sync() error {
	if f.fail == "sync" {
		return f.err
	}
	return f.file.Sync()
}

// ⛔⛔ THE REAL FILE IS ALWAYS CLOSED, EVEN WHEN AN ERROR IS REPORTED, and
// getting that wrong manufactured a defect on a platform this machine cannot
// run. (*os.File).Close releases the descriptor and THEN returns its error; a
// fake that returned an error while keeping the handle open does not model it.
// On Windows an open file cannot be deleted, so the deferred os.Remove failed
// and left the temporary behind — "the directory holds 2 entries, want 1" on
// windows-latest, 2026-11-21, green on macOS and Linux. The writer was right
// and the stand-in was lying about what a failure looks like.
func (f *fakeTemp) Close() error {
	err := f.file.Close()
	if f.fail == "close" {
		return f.err
	}
	return err
}

func (f *fakeTemp) Name() string { return f.file.Name() }

// ⛔⛔ EVERY ONE OF THESE GUARDS WAS A SURVIVOR, and the first was worse than
// one: mutsweep went red on it by PANICKING on a nil file, which is luck and
// not a test — the next edit that gives the nil a name turns it into a silent
// survivor too.
//
// The point of each guard is the same, and it is the point of the package: a
// step that cannot complete must leave the target holding ALL of its old
// bytes. The mutation these hold is the guard being skipped, after which Write
// runs on to the next step and ends up reporting success — so every case
// asserts that an error came back, that it names the file and carries the
// cause, and that the original is still there.
//
// ⛔ THE CREATE CASE RETURNS A USABLE FILE BESIDE THE ERROR, on purpose. That
// is what moves this from a panic to an assertion: with the guard mutated
// away, Write carries on with a working file and returns nil, and the "no
// error" line below is what fails. A nil file would merely crash, which proves
// nothing about what the guard is for.
func TestEachStepThatCannotCompleteLeavesTheOriginalWhole(t *testing.T) {
	const original = "package g\n\n// 434 lines of somebody's afternoon\n"
	boom := errors.New("the disk said no")

	for _, tc := range []struct {
		name, fail string
		// On the create case the stray temporary is the FAKE's own — Write
		// never learned its name. The real refusal leaves nothing behind, and
		// TestARefusedWriteLeavesNothingBehind measures that on a real
		// filesystem.
		wantNoLeftover bool
	}{
		{"the temporary file cannot be created", "create", false},
		{"the bytes cannot be written", "write", true},
		{"the bytes cannot be flushed to the disk", "sync", true},
		{"the temporary file cannot be closed", "close", true},
		{"the mode cannot be set", "chmod", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "g.go")
			if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
				t.Fatal(err)
			}

			realCreate, realChmod := createTemp, chmod
			t.Cleanup(func() { createTemp, chmod = realCreate, realChmod })
			createTemp = func(d, p string) (tempFile, error) {
				f, err := os.CreateTemp(d, p)
				if err != nil {
					t.Fatalf("the test's own temporary file: %v", err)
				}
				t.Cleanup(func() { _ = f.Close() })
				tf := &fakeTemp{file: f, fail: tc.fail, err: boom}
				if tc.fail == "create" {
					return tf, boom
				}
				return tf, nil
			}
			if tc.fail == "chmod" {
				chmod = func(string, fs.FileMode) error { return boom }
			}

			err := Write(path, []byte("mutated\n"), 0o600)
			if err == nil {
				t.Fatalf("a write whose %s step failed reported success", tc.fail)
			}
			if !errors.Is(err, boom) {
				t.Errorf("error = %v, which does not carry the cause", err)
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("error = %v, which does not name the file", err)
			}

			got, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatalf("the file is gone: %v", readErr)
			}
			if string(got) != original {
				t.Errorf("contents = %q, want the original back", got)
			}
			if tc.wantNoLeftover {
				entries, err := os.ReadDir(dir)
				if err != nil {
					t.Fatal(err)
				}
				if len(entries) != 1 {
					t.Errorf("the directory holds %d entries, want 1", len(entries))
				}
			}
		})
	}
}

// The stand-in for a file that could not be created answers EVERY call with the
// create error, so a guard that is skipped meets the same cause later on
// instead of a nil dereference or a silent success.
func TestTheStandInAnswersEveryCallWithTheCreateError(t *testing.T) {
	boom := errors.New("no room")
	u := unusable{err: boom}
	if n, err := u.Write([]byte("x")); n != 0 || !errors.Is(err, boom) {
		t.Errorf("Write = %d, %v", n, err)
	}
	if err := u.Sync(); !errors.Is(err, boom) {
		t.Errorf("Sync = %v", err)
	}
	if err := u.Close(); !errors.Is(err, boom) {
		t.Errorf("Close = %v", err)
	}
	if got := u.Name(); got != "" {
		t.Errorf("Name = %q", got)
	}
}

// The rename is the one step a real filesystem refuses on demand: a directory
// cannot be replaced by a file. No seam, therefore — the guard is held by the
// kernel, which is a better witness than an injected error.
func TestARenameThatCannotHappenIsReported(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "in-the-way")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "keep"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := Write(path, []byte("mutated\n"), 0o644)
	if err == nil {
		t.Fatal("a rename onto a non-empty directory reported success")
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("error = %v, which does not name the target", err)
	}
	fi, statErr := os.Stat(path)
	if statErr != nil {
		t.Fatalf("the directory is gone: %v", statErr)
	}
	if !fi.IsDir() {
		t.Fatal("the directory was replaced by the write")
	}
	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 1 {
		t.Errorf("the directory holds %d entries, want 1 — the temporary was left behind", len(entries))
	}
}

// ⛔ A SAVE THAT REPLACED AN EARLIER ONE would destroy the one copy that matters:
// WriteNew refuses a taken name, whatever it holds, and leaves no temporary.
func TestWriteNewNeverReplacesAndLeavesNoTemporary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "g.go.saved")
	if err := WriteNew(path, []byte("first\n"), 0o644); err != nil {
		t.Fatalf("WriteNew on a free name: %v", err)
	}
	err := WriteNew(path, []byte("second\n"), 0o644)
	if !errors.Is(err, fs.ErrExist) {
		t.Fatalf("WriteNew over an existing file = %v, want ErrExist", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "first\n" {
		t.Errorf("the file holds %q, the first save was replaced", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("the directory holds %d entries, a temporary was left", len(entries))
	}
}

func TestWriteNewReportsAFailedStage(t *testing.T) {
	old := createTemp
	t.Cleanup(func() { createTemp = old })
	createTemp = func(dir, pattern string) (tempFile, error) {
		return unusable{err: errors.New("boom")}, errors.New("boom")
	}
	// The stage's own error is the one returned: without the early return the
	// link of an empty name would be tried and its error reported instead.
	if err := WriteNew(filepath.Join(t.TempDir(), "x"), []byte("a"), 0o644); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("WriteNew did not report the failed stage: %v", err)
	}
}

func TestSaveBesideKeepsTheOriginalAndRefusesAnotherOneOverIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "g.go")
	side, err := SaveBeside(path, []byte("orig\n"), 0o644)
	if err != nil || side != path+OrigSuffix {
		t.Fatalf("SaveBeside = %q, %v", side, err)
	}
	if got, _ := os.ReadFile(side); string(got) != "orig\n" {
		t.Fatalf("the copy holds %q", got)
	}
	// The same bytes again is the same save, made by the other half of the tool.
	if _, err := SaveBeside(path, []byte("orig\n"), 0o644); err != nil {
		t.Errorf("an identical earlier save was refused: %v", err)
	}
	// Other bytes: an earlier save of something else must survive, and the new
	// original goes to a unique name.
	alt, err := SaveBeside(path, []byte("other\n"), 0o644)
	if err != nil || alt != side+".1" {
		t.Fatalf("a different original over an existing save = %q, %v, want %q", alt, err, side+".1")
	}
	if got, _ := os.ReadFile(side); string(got) != "orig\n" {
		t.Errorf("the earlier save now holds %q", got)
	}
	if got, _ := os.ReadFile(alt); string(got) != "other\n" {
		t.Errorf("the unique copy holds %q", got)
	}
	// The same bytes again find the unique copy; a third original takes .2.
	if again, err := SaveBeside(path, []byte("other\n"), 0o644); err != nil || again != alt {
		t.Errorf("a repeated save = %q, %v, want %q", again, err, alt)
	}
	if third, err := SaveBeside(path, []byte("third\n"), 0o644); err != nil || third != side+".2" {
		t.Errorf("a third original = %q, %v, want %q", third, err, side+".2")
	}
}

// When every unique name is taken the save is refused, never overwritten.
func TestSaveBesideGivesUpWhenEveryUniqueNameIsTaken(t *testing.T) {
	oldMax := maxUnique
	maxUnique = 5
	t.Cleanup(func() { maxUnique = oldMax })
	path := filepath.Join(t.TempDir(), "g.go")
	side := path + OrigSuffix
	if err := os.WriteFile(side, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= maxUnique; n++ {
		if err := os.WriteFile(fmt.Sprintf("%s.%d", side, n), []byte("b"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := SaveBeside(path, []byte("c"), 0o644); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("SaveBeside with every name taken = %v, want ErrExist", err)
	}
}

// The copy never has a wider mode than the file it is a copy of, and never more
// than the owner's bits when that file cannot be stat'ed.
func TestSaveBesideCopiesTheSourceModeAndNeverWidensIt(t *testing.T) {
	posixOnly(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "g.go")
	if err := os.WriteFile(path, []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	side, err := SaveBeside(path, []byte("x"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(side); fi.Mode().Perm() != 0o640 {
		t.Errorf("copy mode %v, want 0640", fi.Mode().Perm())
	}
	gone := filepath.Join(dir, "gone.go")
	side, err = SaveBeside(gone, []byte("x"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(side); fi.Mode().Perm() != 0o600 {
		t.Errorf("copy of an unreadable source has mode %v, want 0600", fi.Mode().Perm())
	}
}

// Where hard links are unsupported the name is still taken atomically with
// O_EXCL; where the name is taken the answer stays ErrExist.
func TestWriteNewFallsBackToExclusiveCreateWhenLinksAreUnsupported(t *testing.T) {
	old := link
	t.Cleanup(func() { link = old })
	link = func(_, new string) error {
		return &os.LinkError{Op: "link", New: new, Err: syscall.EPERM}
	}
	path := filepath.Join(t.TempDir(), "n")
	if err := WriteNew(path, []byte("one"), 0o600); err != nil {
		t.Fatalf("fallback failed: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "one" {
		t.Errorf("holds %q", got)
	}
	if err := WriteNew(path, []byte("two"), 0o600); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("a taken name = %v, want ErrExist", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "one" {
		t.Errorf("the taken file now holds %q", got)
	}
	// Another link failure is not "unsupported" and is reported, not worked around.
	link = func(_, new string) error {
		return &os.LinkError{Op: "link", New: new, Err: syscall.EIO}
	}
	other := filepath.Join(filepath.Dir(path), "o")
	if err := WriteNew(other, []byte("x"), 0o600); !errors.Is(err, syscall.EIO) {
		t.Errorf("an I/O error = %v", err)
	}
	if _, err := os.Stat(other); err == nil {
		t.Errorf("the file was created despite the failed link")
	}
}

// A symlink at the side name is never followed: even when it points at a file
// with the same bytes, the original is saved to a unique regular file.
func TestSaveBesideDoesNotTrustASymlinkAtTheSideName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "p.go")
	if err := os.WriteFile(path, []byte("cur"), 0o600); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.WriteFile(elsewhere, []byte("orig"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, path+OrigSuffix); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	got, err := SaveBeside(path, []byte("orig"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if got != path+OrigSuffix+".1" {
		t.Fatalf("saved to %s, want the unique name beside the symlink", got)
	}
	if fi, err := os.Lstat(got); err != nil || !fi.Mode().IsRegular() {
		t.Errorf("the saved copy is not a regular file: %v %v", fi, err)
	}
}

// A failure other than "taken" while looking for a free unique name is
// reported, not retried.
func TestSaveBesideReportsAnErrorOtherThanATakenUniqueName(t *testing.T) {
	old := link
	t.Cleanup(func() { link = old })
	path := filepath.Join(t.TempDir(), "p.go")
	if err := os.WriteFile(path, []byte("cur"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+OrigSuffix, []byte("other"), 0o600); err != nil {
		t.Fatal(err)
	}
	link = func(_, new string) error {
		if new == path+OrigSuffix {
			return &os.LinkError{Op: "link", New: new, Err: fs.ErrExist}
		}
		return &os.LinkError{Op: "link", New: new, Err: syscall.EIO}
	}
	if _, err := SaveBeside(path, []byte("orig"), 0o600); !errors.Is(err, syscall.EIO) {
		t.Fatalf("SaveBeside = %v, want the I/O error", err)
	}
}

// A failed exclusive create removes the file it made.
func TestCreateExclRemovesWhatItMadeOnAFailure(t *testing.T) {
	old := chmod
	t.Cleanup(func() { chmod = old })
	chmod = func(string, fs.FileMode) error { return errors.New("boom") }
	path := filepath.Join(t.TempDir(), "n")
	if err := createExcl(path, []byte("x"), 0o600); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("createExcl = %v", err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Errorf("the failed create left its file")
	}
}

func TestLinkUnsupported(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{&os.LinkError{Err: syscall.EPERM}, true},
		{&os.LinkError{Err: syscall.ENOTSUP}, true},
		{&os.LinkError{Err: syscall.ENOSYS}, true},
		{&os.LinkError{Err: syscall.EOPNOTSUPP}, true},
		{&os.LinkError{Err: syscall.EIO}, false},
		{errors.New("x"), false},
	} {
		if got := linkUnsupported(c.err); got != c.want {
			t.Errorf("linkUnsupported(%v) = %v", c.err, got)
		}
	}
}

// An existing save that cannot be read is a refusal too, never a success.
func TestSaveBesideRefusesAnUnreadableExistingSave(t *testing.T) {
	posixOnly(t)
	path := filepath.Join(t.TempDir(), "g.go")
	side := path + OrigSuffix
	if err := os.WriteFile(side, []byte("orig\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads a 0o000 file")
	}
	// Never reported as the existing copy, and never overwritten: a unique name.
	if got, err := SaveBeside(path, []byte("orig\n"), 0o644); err != nil || got != side+".1" {
		t.Errorf("an unreadable existing save = %q, %v, want %q", got, err, side+".1")
	}
}
