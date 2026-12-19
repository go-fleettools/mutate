package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// treeOf commits files (repo-relative name -> body) to a fresh repository WITHOUT
// a working tree, through plumbing, so a name no checkout could hold (a directory
// named `:`) is still a tree entry. It returns the repository and the commit.
func treeOf(t *testing.T, files map[string]string) (string, string) {
	t.Helper()
	repo, blobs := t.TempDir(), t.TempDir()
	gitIn(t, repo, "init", "-b", "main")
	i := 0
	for name, body := range files {
		i++
		f := filepath.Join(blobs, string(rune('a'+i)))
		if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		id := strings.TrimSpace(gitIn(t, repo, "hash-object", "-w", f))
		gitIn(t, repo, "update-index", "--add", "--cacheinfo", "100644,"+id+","+name)
	}
	tree := strings.TrimSpace(gitIn(t, repo, "write-tree"))
	commit := strings.TrimSpace(gitIn(t, repo, "commit-tree", "-m", "tree", tree))
	return repo, commit
}

// ⛔ A directory is a LITERAL pathspec: `:` is the top-of-repository magic and
// `:(top)x` is `x`, so, read as magic, the package `:` was the repository root and a
// guard removed in `:/g.go` was never seen (fail-open). A NTFS name cannot hold a
// colon, so such a tree cannot exist on Windows (git refuses the path there) and the test does not apply.
func TestADirectoryNamedLikePathspecMagicIsReadLiterally(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a directory named `:` cannot exist on NTFS; the tree cannot be built there")
	}
	repo, commit := treeOf(t, map[string]string{
		":/g.go":        guarded(1, true),
		"x/x.go":        guarded(2, true),
		":(top)x/h.go":  guarded(3, true),
		":(top)x/ok.md": "not go",
	})
	s := source{root: repo, ref: commit}
	for dir, want := range map[string][]string{
		":":       {":/g.go"},
		":(top)x": {":(top)x/h.go"},
		"x":       {"x/x.go"},
	} {
		names, ids, err := s.goTree(dir)
		if err != nil || !reflect.DeepEqual(names, want) || len(ids) != len(want) {
			t.Errorf("goTree(%q) = %q, %v, %v, want %q", dir, names, ids, err, want)
		}
		all, err := s.names(dir)
		if err != nil || len(all) < len(want) || all[0] != want[0] {
			t.Errorf("names(%q) = %q, %v, want it to start with %q", dir, all, err, want[0])
		}
		for _, n := range all {
			if !strings.HasPrefix(n, dir+"/") {
				t.Errorf("names(%q) lists %q, which is not in that directory", dir, n)
			}
		}
	}
	// And the package read as the hook reads it sees the file, so its guard counts.
	pkg, err := pkgMemo{}.pkgOf(s, ":")
	if err != nil || len(pkg.src) != 1 || pkg.src[":/g.go"] == nil {
		t.Fatalf("pkgOf(:) = %v, %v, want :/g.go read", pkg.src, err)
	}
}

// ⛔ goTree refuses an ls-tree entry it cannot parse, or one outside the directory:
// a skipped entry is a missing file on the base side, which is "nothing to lose".
func TestGoTreeRefusesWhatLsTreePrintsUnparsed(t *testing.T) {
	id := strings.Repeat("a", 40)
	for name, c := range map[string]struct{ out, dir, want string }{
		"no tab":               {"garbage", ".", "is not"},
		"a meta of two fields": {"100644 " + id + "\ta.go", ".", "is not"},
		"a meta of four":       {"100644 blob " + id + " x\ta.go", ".", "is not"},
		"an empty entry first": {"", ".", ""},
		"outside the dir":      {"100644 blob " + id + "\tother/a.go", "sub", "not in"},
	} {
		t.Run(name, func(t *testing.T) {
			fakeGit(t, c.out)
			names, _, err := (source{root: t.TempDir(), ref: "main"}).goTree(c.dir)
			if c.want == "" {
				if err != nil || len(names) != 0 {
					t.Fatalf("goTree = %q, %v, want nothing and no error for no output", names, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("goTree = %q, %v, want an error containing %q", names, err, c.want)
			}
		})
	}
	t.Run("a well-formed entry is read", func(t *testing.T) {
		fakeGit(t, "100644 blob "+id+"\ta.go")
		names, ids, err := (source{root: t.TempDir(), ref: "main"}).goTree(".")
		if err != nil || !reflect.DeepEqual(names, []string{"a.go"}) || !reflect.DeepEqual(ids, []string{id}) {
			t.Fatalf("goTree = %q, %q, %v, want a.go", names, ids, err)
		}
	})
}

// A name the directory lists but that cannot be statted (a dangling symlink) is an error,
// not a file silently left out of the judgement: a source nobody read is fail-open.
func TestAWorkingTreeEntryThatCannotBeStattedIsRefused(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte(guarded(1, true)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "missing-target"), filepath.Join(root, "x.go")); err != nil {
		t.Skipf("cannot create a symlink here (%v): the case needs one", err)
	}
	names, _, err := (source{root: root}).goTree(".")
	if err == nil {
		t.Fatalf("goTree = %q, nil, want an error for the dangling x.go", names)
	}
}

// goBlobs: the working tree is read file by file and git is never asked; from a ref a
// failed cat-file is that error, not a read of nothing. Each is asserted, so a guard
// removed fails an assertion instead of crashing the code after it.
func TestGoBlobsReadsTheWorkingTreeAndPassesAGitErrorOn(t *testing.T) {
	old := gitBlobs
	t.Cleanup(func() { gitBlobs = old })
	calls := 0
	gitBlobs = func(string, []string) ([][]byte, error) {
		calls++
		return nil, errors.New("boom from cat-file")
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := (source{root: root}).goBlobs([]string{"a.go"}, nil)
	if err != nil || calls != 0 || string(got["a.go"]) != "package a\n" {
		t.Fatalf("working tree: goBlobs = %q, %v after %d git calls, want a.go read without git", got, err, calls)
	}

	got, err = (source{root: root, ref: "main"}).goBlobs([]string{"a.go"}, []string{"abc"})
	if err == nil || err.Error() != "boom from cat-file" || got != nil {
		t.Fatalf("ref: goBlobs = %q, %v, want the cat-file error and no files", got, err)
	}

	gitBlobs = func(string, []string) ([][]byte, error) { return nil, nil }
	if got, err = (source{root: root, ref: "main"}).goBlobs([]string{"a.go"}, []string{"abc"}); err == nil || got != nil {
		t.Fatalf("ref, no blob for a name: goBlobs = %q, %v, want an error", got, err)
	}
}

// The working-tree side skips a directory named x.go too, as the ref side does: reading
// it as a file refused an honest push.
func TestAWorkingTreeDirectoryNamedLikeAGoFileIsNotReadAsASourceFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "x.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.go"), []byte(guarded(1, true)), 0o644); err != nil {
		t.Fatal(err)
	}
	s := source{root: root}
	names, _, err := s.goTree(".")
	if err != nil || !reflect.DeepEqual(names, []string{"a.go"}) {
		t.Fatalf("goTree = %q, %v, want [a.go]", names, err)
	}
	if _, err := (pkgMemo{}).pkgOf(s, "."); err != nil {
		t.Fatalf("pkgOf = %v, want the directory x.go skipped, not refused", err)
	}
}
