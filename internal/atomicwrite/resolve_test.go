//go:build unix

package atomicwrite

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveFollowsALinkAndOnlyALink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "sub", "real.txt")
	if err := os.Mkdir(filepath.Dir(real), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(filepath.Join("sub", "real.txt"), link); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(dir, "dangling.txt")
	if err := os.Symlink("nowhere", dangling); err != nil {
		t.Fatal(err)
	}
	// A regular file reached through a symlinked DIRECTORY is not a link itself:
	// it is returned as spelled, not rewritten to the directory's target.
	dirLink := filepath.Join(dir, "dirlink")
	if err := os.Symlink("sub", dirLink); err != nil {
		t.Fatal(err)
	}
	viaDir := filepath.Join(dirLink, "real.txt")
	want, _ := filepath.EvalSymlinks(real)
	for path, expect := range map[string]string{
		link:                          want,
		real:                          real,                          // not a link: as given
		viaDir:                        viaDir,                        // not a link: as given
		dangling:                      dangling,                      // unresolvable: as given
		filepath.Join(dir, "missing"): filepath.Join(dir, "missing"), // absent: as given
	} {
		if got := Resolve(path); got != expect {
			t.Errorf("Resolve(%s) = %s, want %s", path, got, expect)
		}
	}
}

// A write through a link lands in the target's directory and mode, and the link survives.
func TestWriteThroughALinkKeepsTheLinkAndTheTargetsMode(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real.txt"), filepath.Join(dir, "link.txt")
	if err := os.WriteFile(real, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(real, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.txt", link); err != nil {
		t.Fatal(err)
	}
	if err := Write(link, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the link is now %v (%v)", fi, err)
	}
	fi, _ := os.Stat(real)
	if got, _ := os.ReadFile(real); string(got) != "new" || fi.Mode().Perm() != 0o640 {
		t.Errorf("target holds %q with mode %v", got, fi.Mode().Perm())
	}
}
