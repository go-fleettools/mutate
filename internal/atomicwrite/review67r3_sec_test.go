//go:build unix

package atomicwrite

// Security review, round 3, of PR #67 at 8e3dd34304b0d02fb82c4693a6241e40977af217.
//
// R3-F1: SaveBeside narrows perm to the mode the original was read from, and
// WriteNew then hands it to stage, which REPLACES it with the mode of whatever
// already sits at the name it is about to create (os.Stat, through a symlink
// too). For a name that must not exist yet that stat can only ever widen: when
// an earlier copy is there with 0644 (one written by the tool before the F1
// fix, or one planted), the private original is staged in a 0644 file. The
// link is then refused, so the wide file lives only until the deferred remove
// -- unless the taken name goes away between the stat and the link, in which
// case the wide file IS the copy.
//
// Both tests FAIL at the head above. They pass once WriteNew stages with the
// mode it was given and never consults the name it must not find.

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// r3Setup makes a 0644 file "changed by someone else" and a stale 0644 copy of
// other bytes at the side name. It returns the path.
func r3Setup(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "p.go")
	for name, body := range map[string]string{path: "their edit\n", path + OrigSuffix: "an earlier save\n"} {
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(name, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// No race: every file that holds the private original, the staged one
// included, is observed at the moment it is linked.
func TestR3SecThePrivateOriginalIsNeverStagedWiderThanItWasRead(t *testing.T) {
	path := r3Setup(t)
	var staged []fs.FileMode
	real := link
	link = func(oldname, newname string) error {
		fi, err := os.Lstat(oldname)
		if err != nil {
			t.Errorf("control: the staged file is not there: %v", err)
		} else {
			staged = append(staged, fi.Mode().Perm())
		}
		return real(oldname, newname)
	}
	t.Cleanup(func() { link = real })

	side, err := SaveBeside(path, []byte("private original\n"), 0o600)
	if err != nil {
		t.Fatalf("control: the original was not saved: %v", err)
	}
	if side != path+OrigSuffix+".1" {
		t.Fatalf("control: saved in %s, the unique name was expected", side)
	}
	if len(staged) != 2 {
		t.Fatalf("control: %d links were tried, want 2", len(staged))
	}
	for i, perm := range staged {
		if perm&^0o600 != 0 {
			t.Errorf("link %d: the original was read from a 0600 file and is staged with mode %v: readable by others", i+1, perm)
		}
	}
}

// The race, arranged through the link seam: the stale copy is removed after
// stage has taken its mode and before the link.
func TestR3SecACopyNameFreedBeforeTheLinkDoesNotWidenTheCopy(t *testing.T) {
	path := r3Setup(t)
	side := path + OrigSuffix
	real := link
	link = func(oldname, newname string) error {
		if newname == side {
			if err := os.Remove(side); err != nil {
				t.Errorf("control: %v", err)
			}
		}
		return real(oldname, newname)
	}
	t.Cleanup(func() { link = real })

	got, err := SaveBeside(path, []byte("private original\n"), 0o600)
	if err != nil || got != side {
		t.Fatalf("control: saved in %q, %v", got, err)
	}
	fi, err := os.Lstat(side)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm&^0o600 != 0 {
		t.Fatalf("the original was read from a 0600 file and its copy %s is %v: readable by others", side, perm)
	}
}
