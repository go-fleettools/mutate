package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const typeGuarded = "package g\n\nfunc F(a int) int {\n\tif a < 0 {\n\t\treturn 0\n\t}\n\treturn a\n}\n"

// ⛔ A Go file that becomes a symlink (120000) or a submodule (160000) is a type
// change, status T of git-diff(1): it was not listed with M and D, and goTree reads
// blobs only, so the guards of the file were gone and nothing was compared. Each of
// the four variants is a refusal naming the file and the guard.
func TestAGoFileThatChangesTypeLosesItsGuards(t *testing.T) {
	for _, mode := range []string{"160000", "120000"} {
		for _, sibling := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s sibling=%v", mode, sibling), func(t *testing.T) {
				head := map[string]string{"README.md": "r\n"}
				if sibling {
					head["p/s.go"] = "package g\n\nvar S = 1\n\n// c\n"
				}
				work := removalRepo(t, map[string]string{"p/x.go": typeGuarded, "p/s.go": "package g\n\nvar S = 1\n"}, head)
				id := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
				if mode == "120000" {
					id = strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD:README.md"))
				}
				gitIn(t, work, "update-index", "--cacheinfo", mode+","+id+",p/x.go")
				gitIn(t, work, "commit", "-m", "type change")
				v := judged(t, work)
				if len(v.failed)+len(v.broken)+len(v.unread) != 0 {
					t.Fatalf("not judged: failed %q broken %q unread %q", v.failed, v.broken, v.unread)
				}
				if len(v.removed) != 1 || v.removed[0].file != "p/x.go" || v.removed[0].fn != "F" {
					t.Errorf("removed = %v, want the guard of F in p/x.go", v.removed)
				}
			})
		}
	}
}

// The same in the working tree, the side a push after a commit of its own command
// meets: `git diff` lists the replaced file with T there too (judgeRemoved's second
// filter), so a symlink to a Go file without the guard is a removal and not nothing.
func TestAGoFileReplacedByASymlinkInTheWorkingTreeLosesItsGuards(t *testing.T) {
	work := removalRepo(t, map[string]string{"p/x.go": typeGuarded, "p/s.go": "package g\n\nvar S = 1\n"}, map[string]string{"README.md": "r\n"})
	x := filepath.Join(work, "p", "x.go")
	if err := os.Remove(x); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("s.go", x); err != nil {
		t.Skip(err)
	}
	v, err := judgeRemovals(work, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(v.failed)+len(v.broken)+len(v.unread) != 0 {
		t.Fatalf("not judged: failed %q broken %q unread %q", v.failed, v.broken, v.unread)
	}
	if len(v.removed) != 1 || v.removed[0].file != "p/x.go" || v.removed[0].fn != "F" {
		t.Errorf("removed = %v, want the guard of F in p/x.go", v.removed)
	}
}

// ⛔ A directory that becomes a submodule on one side is listed by `git ls-tree -- p/`
// as the entry p itself (a file or a symlink named p is not listed at all). It holds no Go file: the guards that were
// in it are gone, which is the `removed` answer, not an error that the waiver passes.
func TestADirectoryThatBecomesANonTreeLosesItsGuards(t *testing.T) {
	for _, mode := range []string{"100644", "120000", "160000"} {
		t.Run(mode, func(t *testing.T) {
			work := typeChangedDir(t, mode)
			v := judged(t, work)
			if len(v.failed)+len(v.broken)+len(v.unread) != 0 {
				t.Fatalf("not judged: failed %q broken %q unread %q", v.failed, v.broken, v.unread)
			}
			if len(v.removed) != 1 || v.removed[0].file != "p/x.go" || v.removed[0].fn != "F" {
				t.Errorf("removed = %v, want the guard of F in p/x.go", v.removed)
			}
		})
	}
}

// The trailer is read as on main: a Refusal-Removed line in the pushed commits answers
// the removal of a directory that became a file. A unit test of the reading of the
// trailer, on a commit of a fixture.
func TestARemovalTrailerAnswersADirectoryThatBecameAFile(t *testing.T) {
	work := removalRepo(t, map[string]string{"p/x.go": typeGuarded}, map[string]string{"README.md": "r\n"},
		"--trailer", "Refusal-Removed: p/x.go:F: a < 0: the directory is a file now")
	retype(t, work, "160000", "p") // the only kind git ls-tree lists as the entry p for `p/`
	v := judged(t, work)
	if len(v.removed) != 0 || len(v.allowed) != 1 || len(v.failed) != 0 {
		t.Errorf("removed %v allowed %q failed %q, want the trailer to answer", v.removed, v.allowed, v.failed)
	}
}

// Every other entry that is not in the directory asked for is still refused, the
// directory itself as a TREE included (that is a listing of its content, not of it).
func TestAForeignLsTreeEntryIsStillRefused(t *testing.T) {
	for _, ent := range []string{"100644 blob aaaa\tother", "100644 blob aaaa\tp/q/x.go", "040000 tree aaaa\tp"} {
		t.Run(ent, func(t *testing.T) {
			withGit(t, func(args []string) ([]byte, error, bool) {
				if args[0] == "ls-tree" {
					return []byte(ent + "\x00"), nil, true
				}
				return nil, nil, false
			})
			_, _, err := source{root: "/nowhere", ref: "HEAD"}.goTree("p")
			if err == nil || !strings.Contains(err.Error(), "is not in") {
				t.Errorf("err = %v, want the foreign entry refused", err)
			}
		})
	}
}

// typeChangedDir is a repository whose p/x.go (guarded) is, in the last commit, no
// directory but the entry p of the given mode.
func typeChangedDir(t *testing.T, mode string) string {
	t.Helper()
	work := removalRepo(t, map[string]string{"p/x.go": typeGuarded}, map[string]string{"README.md": "r\n"})
	retype(t, work, mode, "p")
	return work
}

func retype(t *testing.T, work, mode, name string) {
	t.Helper()
	id := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD:README.md"))
	if mode == "160000" {
		id = strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	}
	gitIn(t, work, "update-index", "--force-remove", "p/x.go")
	gitIn(t, work, "update-index", "--add", "--cacheinfo", mode+","+id+","+name)
	gitIn(t, work, "commit", "-m", "directory becomes an entry")
}

// ls-tree -z ends with a NUL, so the last element of the split is empty and only
// that one is skipped: an empty entry BETWEEN two NULs is a malformed listing.
func TestAnEmptyLsTreeEntryBetweenTwoNULsIsRefused(t *testing.T) {
	withGit(t, func(args []string) ([]byte, error, bool) {
		if args[0] == "ls-tree" {
			return []byte("100644 blob aaaa\tg/a.go\x00\x00100644 blob bbbb\tg/b.go\x00"), nil, true
		}
		return nil, nil, false
	})
	_, _, err := source{root: "/nowhere", ref: "HEAD"}.goTree("g")
	if err == nil || !strings.Contains(err.Error(), `entry "" is not`) {
		t.Errorf("err = %v, want the empty entry refused", err)
	}
}
