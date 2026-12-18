// Package atomicwrite replaces a file's contents in one filesystem step.
//
// ⛔⛔ IT EXISTS BECAUSE A KILLED SWEEP EMPTIED A SOURCE FILE.
//
// Measured 2026-11-21: a mutsweep run was killed (exit 137 — SIGKILL) while
// sweeping go-fleettools/prwait, and left quota.go at ZERO BYTES. Not mutated,
// not half-written: 434 lines gone, and `wc -l` answered 0. The file happened
// to be committed, so nothing was lost; had it been an hour of uncommitted
// work, the tool whose whole purpose is to put a file back would have been the
// thing that destroyed it.
//
// The cause is that os.WriteFile TRUNCATES AND THEN WRITES. Between those two
// steps the file is empty on disk, and a process that dies in that window —
// SIGKILL, an OOM kill, a panic in another goroutine, the machine losing power
// — leaves it empty. mutate already restores on a signal (see the handler in
// cmd mutate), but SIGKILL CANNOT BE TRAPPED, so no handler can cover this.
// The window has to stop existing instead.
//
// ⚠ The pattern was already in this repository, in mutsweep/record.go, which
// writes its RECORD with CreateTemp + Rename. The ledger was written
// atomically and the user's source code was not.
package atomicwrite

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// tempFile is the part of *os.File that Write uses.
//
// ⛔ IT IS AN INTERFACE, AND createTemp AND chmod ARE VARIABLES, FOR ONE
// REASON: so that a test can make each step fail. No arrangement of a real
// filesystem that a test is allowed to build makes tmp.Write, tmp.Sync,
// tmp.Close, or a chmod of a file this very process just created, return an
// error — and mutsweep answered SURVIVED for all four of those guards plus the
// CreateTemp one, which only went red by PANICKING on a nil file. A guard no
// test can reach is a guard that is not there: the next edit removes it and
// nothing says so.
//
// ⚠ The RENAME is deliberately NOT behind a seam. Renaming onto an existing
// directory fails for real, so that guard is held by the filesystem itself,
// and a real failure is worth more than an injected one.
type tempFile interface {
	Write(p []byte) (int, error)
	Sync() error
	Close() error
	Name() string
}

// unusable stands in for a temporary file that could not be created.
//
// ⛔ A NIL FILE IS NOT AN ANSWER, and handing one back turned a missing guard
// into a crash. os.CreateTemp returns a nil *os.File beside its error, and
// (*os.File).Name DEREFERENCES its receiver — Write, Sync and Close all answer
// ErrInvalid on a nil file, Name alone does not. So with the create guard
// deleted this package CRASHED instead of answering wrongly, and mutsweep is
// right that a crash is luck: it goes red because the next line happens to
// dereference, and the first edit that moves that line leaves nothing holding
// the guard at all. With a stand-in, the guard's absence is a WRONG ANSWER —
// the create error replaced by a later one — which a test can assert about.
type unusable struct{ err error }

func (u unusable) Write([]byte) (int, error) { return 0, u.err }
func (u unusable) Sync() error               { return u.err }
func (u unusable) Close() error              { return u.err }
func (u unusable) Name() string              { return "" }

var (
	createTemp = func(dir, pattern string) (tempFile, error) {
		f, err := os.CreateTemp(dir, pattern)
		// On nil, not on the error: the nil is what would be dereferenced.
		if f == nil {
			return unusable{err: err}, err
		}
		return f, err
	}
	chmod = os.Chmod
)

// Write replaces path's contents with data, keeping the mode path already has.
// permIfNew is used only when path does not exist yet.
//
// The new bytes are written to a temporary file in path's OWN directory and
// then renamed over it. A rename within one filesystem is atomic, so at every
// instant path holds either all of its old contents or all of the new ones:
// there is no moment at which it is empty or short. A reader always sees one
// or the other, and a kill at any point leaves one or the other.
//
// ⛔ THE TEMPORARY FILE MUST SHARE THE DIRECTORY. Renaming across filesystems
// is not atomic — it is a copy and an unlink — so a temporary in the system
// temp directory would reintroduce exactly the window this removes, while
// looking like it had closed it.
//
// ⛔ A SYMLINK STAYS A SYMLINK. When path is a link, the bytes go to the file it
// resolves to (renamed over THAT name, in ITS directory) and the link is left as
// it is; renaming over the link's name would replace the link by a regular file.
// A link that cannot be resolved (dangling) is replaced, as any name is.
//
// ⛔ THE MODE IS A PROPERTY OF THE FILE, AND IT IS READ HERE RATHER THAN ASKED
// OF THE CALLER: every caller wants the file back exactly as it was, and a stat
// that fails after the bytes were read is a race no test can arrange. The mode
// is the one the resolved file has now; permIfNew when there is none.
func Write(path string, data []byte, permIfNew fs.FileMode) error {
	target := Resolve(path)
	perm := permIfNew
	if fi, err := os.Stat(target); err == nil {
		perm = fi.Mode().Perm()
	}
	name, err := stage(target, data, perm)
	if err != nil {
		return err
	}
	// After a successful rename this removes nothing (the name is gone).
	defer os.Remove(name)
	if err := os.Rename(name, target); err != nil {
		return fmt.Errorf("atomicwrite %s: %w", path, err)
	}
	return nil
}

// Resolve answers the file path names once its symlinks are followed: path
// itself when it is not a link or cannot be resolved (missing, dangling, a loop).
func Resolve(path string) string {
	if fi, err := os.Lstat(path); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		return path
	}
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}
	return path
}

// OrigSuffix names the copy of a file's original bytes kept beside it when the
// file was changed by someone else while a mutation was applied.
const OrigSuffix = ".mutsweep-orig"

// WriteNew is Write for a path that must NOT exist yet: it never replaces a file.
// The bytes are staged exactly as Write stages them and then LINKED to path, and
// a link, unlike a rename, fails when the name is taken -- atomically, with no
// window between a check and a write.
func WriteNew(path string, data []byte, perm fs.FileMode) error {
	name, err := stage(path, data, perm)
	if err != nil {
		return err
	}
	defer os.Remove(name)
	err = link(name, path)
	if err != nil && !errors.Is(err, fs.ErrExist) && linkUnsupported(err) {
		// The filesystem has no hard links (FAT, exFAT, some network volumes).
		// O_EXCL still refuses a taken name atomically; what it gives up is
		// that the content appears in one step, so a failure removes the file.
		err = createExcl(path, data, perm)
	}
	if err != nil {
		return fmt.Errorf("atomicwrite %s: %w", path, err)
	}
	return nil
}

// link is os.Link behind a name, so a test can make links unsupported.
var link = os.Link

// linkUnsupported reports whether err says the filesystem cannot make the
// link at all, as opposed to the name being taken or the directory unwritable.
func linkUnsupported(err error) bool {
	if errors.Is(err, errors.ErrUnsupported) {
		return true
	}
	var no syscall.Errno
	if errors.As(err, &no) {
		// EPERM is what Linux answers for link(2) on FAT and some SMB mounts.
		return no == syscall.EPERM || no == syscall.ENOSYS || no == syscall.ENOTSUP || no == syscall.EOPNOTSUPP
	}
	return false
}

// createExcl creates path with O_EXCL (it fails with ErrExist when the name is
// taken), writes data and sets perm. A failure removes what it created.
func createExcl(path string, data []byte, perm fs.FileMode) (err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(path)
		}
	}()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		// OpenFile applied perm through the umask; chmod carries it exactly, as stage does.
		err = chmod(path, perm)
	}
	return err
}

// SaveBeside keeps original beside path and says where. It never overwrites: a
// file already at path+OrigSuffix is an earlier save of something, and replacing
// it could destroy the one copy that matters. If it already holds exactly these
// bytes (the same save, made by the other half of the tool) that is the answer;
// if it holds other bytes, or cannot be read, the original goes to a UNIQUE name
// (path+OrigSuffix+"."+n, created with O_EXCL) so it is always saved, and the
// returned path names where.
//
// ⛔ THE COPY NEVER HAS A WIDER MODE THAN THE FILE THE BYTES CAME FROM. It holds
// the full contents, so a private file (0600) must not leave a world-readable
// copy. perm is the mode recorded when original was READ: whatever sits at path
// now is, by the very reason for this call, not that file (another writer
// replaced it), so its mode is only a further narrowing, taken with Lstat so a
// symlink is not followed to a public file. When path cannot be inspected, only
// the owner bits of perm are used.
func SaveBeside(path string, original []byte, perm fs.FileMode) (string, error) {
	perm = perm.Perm()
	if fi, err := os.Lstat(path); err == nil {
		// The owner keeps what the ORIGINAL had: a file made unreadable (0000) by
		// the other writer must not make the only copy of the original unreadable.
		perm = perm&fi.Mode().Perm() | perm&0o600
	} else {
		perm &= 0o600
	}
	side := path + OrigSuffix
	err := WriteNew(side, original, perm)
	if !errors.Is(err, fs.ErrExist) {
		return side, err
	}
	if have, rerr := ReadBounded(side, len(original)); rerr == nil && bytes.Equal(have, original) {
		return side, nil
	}
	for n := 1; n <= maxUnique; n++ {
		alt := fmt.Sprintf("%s.%d", side, n)
		err := WriteNew(alt, original, perm)
		if errors.Is(err, fs.ErrExist) {
			// Taken: the same save already made there is the answer, else try the next name.
			if have, rerr := ReadBounded(alt, len(original)); rerr == nil && bytes.Equal(have, original) {
				return alt, nil
			}
			continue
		}
		return alt, err // saved (nil), or a hard error
	}
	return side, fmt.Errorf("atomicwrite %s: %d earlier copies already exist: %w", path, maxUnique, fs.ErrExist)
}

// ErrNotRegular is answered by ReadBounded for a path that is not a regular
// file (a symlink, a FIFO, a device, a directory).
var ErrNotRegular = errors.New("not a regular file")

// ErrTooLong is answered by ReadBounded for a file longer than the limit.
var ErrTooLong = errors.New("longer than expected")

// ReadBounded reads path for a COMPARISON against contents of at most limit
// bytes. It Lstats first and refuses anything that is not a regular file: a
// FIFO blocks a reader for ever (holding the caller's lock), and a symlink
// answers with the bytes of whatever it points to. It reads at most limit+1
// bytes, so a longer file comes back one byte too long -- unequal to anything of
// limit bytes -- instead of being read whole.
func ReadBounded(path string, limit int) ([]byte, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: %w (%v)", path, ErrNotRegular, fi.Mode().Type())
	}
	if fi.Size() > int64(limit) {
		// Longer than anything it is compared with: unequal, and not read.
		return nil, fmt.Errorf("%s: %w (%d bytes, at most %d expected)", path, ErrTooLong, fi.Size(), limit)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, int64(limit)+1))
}

// maxUnique bounds the search for a free copy name.
// A variable so a test can shrink it.
var maxUnique = 1000

// stage writes data to a temporary file in path's own directory, carrying the
// mode path has, and returns its name. On an error the temporary is already
// gone; on success the caller owns it and must rename or link it, then remove it.
//
// perm is the mode of the staged file, exactly: stage never looks at what sits
// at path. (It used to, for every caller; for a copy name that can only widen
// the mode, so only Write reads it, from the file it is about to replace.)
func stage(path string, data []byte, perm fs.FileMode) (_ string, err error) {
	dir := filepath.Dir(path)
	tmp, err := createTemp(dir, "."+filepath.Base(path)+".atomicwrite-*")
	if err != nil {
		// ⛔ RETURNED, NOT WORKED AROUND. An unwritable directory means this
		// write cannot be made safely, and falling back to a truncating
		// write would be choosing the data loss this package exists to
		// prevent. The caller is told; path keeps what it had.
		return "", fmt.Errorf("atomicwrite %s: %w", path, err)
	}
	// A local, not the result: `return "", err` blanks the result before the
	// deferred removal runs, and the temporary would stay.
	temp := tmp.Name()
	// On every failure path the temporary goes with it, so a refused write does
	// not litter the directory it refused to touch.
	defer func() {
		if err != nil {
			os.Remove(temp)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", fmt.Errorf("atomicwrite %s: %w", path, err)
	}
	// ⚠ Sync before the rename, because a rename is atomic with respect to
	// the NAME and says nothing about the DATA having reached the disk. Without
	// it, a machine that loses power just after the rename can bring the name
	// back pointing at a file whose blocks were never written — the empty file
	// again, by a longer road. It costs one fsync per mutation, which is not
	// measurable beside the `go test` run each mutation exists to drive.
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return "", fmt.Errorf("atomicwrite %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		// ⚠ The target is untouched either way. What a failing Close can leave
		// behind is the TEMPORARY: on Windows an open file cannot be deleted,
		// so a Close that fails without releasing the handle would defeat the
		// deferred removal. A stray dotfile beside the target is the whole
		// cost, and it is not worth a second Close to chase.
		return "", fmt.Errorf("atomicwrite %s: %w", path, err)
	}
	// ⛔ THE MODE HAS TO BE CARRIED DELIBERATELY NOW, and it did not before.
	// os.WriteFile passes perm to OpenFile, which APPLIES IT ONLY WHEN
	// CREATING the file — so writing over an existing file left its mode
	// alone, and the old call sites' hardcoded 0o644 was inert. A rename
	// installs a NEW inode, which carries the temporary file's own mode:
	// CreateTemp makes that 0o600, so without this chmod every file a sweep
	// touched would come back private. Set before the rename, so path is
	// never visible with the wrong permissions.
	if err := chmod(temp, perm); err != nil {
		return "", fmt.Errorf("atomicwrite %s: %w", path, err)
	}
	return temp, nil
}
