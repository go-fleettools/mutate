package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// guarded is one file of a big package: one function, one guard.
func guarded(i int, withGuard bool) string {
	body := "\treturn a\n"
	if withGuard {
		body = "\tif a < 0 {\n\t\treturn 0\n\t}\n" + body
	}
	return fmt.Sprintf("package g\n\nfunc F%d(a int) int {\n%s}\n", i, body)
}

// #96: the hook's time went to `git show` once per file of the package, per side.
// The reads of a package are now a count that does not grow with the package: two
// git processes (ls-tree, cat-file --batch) per side, and a package read once per
// side for as many of its files as the push changes. Counts, not seconds: the
// seconds are the machine's.
func TestAPackageIsReadInAFixedNumberOfGitProcesses(t *testing.T) {
	for _, n := range []int{12, 150} {
		t.Run(fmt.Sprintf("%d files", n), func(t *testing.T) {
			base, head := map[string]string{}, map[string]string{}
			for i := 0; i < n; i++ {
				base[fmt.Sprintf("f%03d.go", i)] = guarded(i, true)
			}
			for i := 0; i < 3; i++ { // the push drops the guard of three files
				head[fmt.Sprintf("f%03d.go", i)] = guarded(i, false)
			}
			work := removalRepo(t, base, head)

			var shows, catFiles, blobsRead int
			realBlobs := gitBlobs
			t.Cleanup(func() { gitBlobs = realBlobs })
			gitBlobs = func(dir string, ids []string) ([][]byte, error) {
				catFiles++
				blobsRead += len(ids)
				return realBlobs(dir, ids)
			}
			withGit(t, func(args []string) ([]byte, error, bool) {
				if len(args) > 0 && args[0] == "show" && strings.Contains(args[len(args)-1], ":f") {
					shows++ // a package file read one process at a time
				}
				return nil, nil, false
			})

			v := judged(t, work)
			if got := len(v.removed); got != 3 {
				t.Fatalf("%d refusals removed, want the 3 the push drops: %v", got, removedOf(v))
			}
			if catFiles != 2 {
				t.Errorf("cat-file --batch ran %d times, want 2 (the base's package once, HEAD's once), whatever the %d files", catFiles, n)
			}
			if blobsRead != 2*n+0 {
				t.Errorf("%d blobs read, want %d: every file of the package, on both sides, none skipped", blobsRead, 2*n)
			}
			// The only `git show` left are the pushed files' own (judgeFile, markerAdded):
			// two per changed file, 3 files, never one per file of the package.
			if shows > 2*3 {
				t.Errorf("%d `git show` of a package file, want at most 6: one process per file is what took 25 s", shows)
			}
		})
	}
}

// failBlobsFrom makes the nth and later batch reads fail with msg (1 = the first
// side read, 2 = the second): a real missing blob fails `show` and `cat-file` alike.
func failBlobsFrom(t *testing.T, nth int, msg string) {
	t.Helper()
	real := gitBlobs
	t.Cleanup(func() { gitBlobs = real })
	calls := 0
	gitBlobs = func(dir string, ids []string) ([][]byte, error) {
		calls++
		if calls >= nth {
			return nil, errors.New(msg)
		}
		return real(dir, ids)
	}
}

// ⛔ Fail closed: a read of the package that fails is a refusal of the push, not an
// empty package (which would show every guard as kept).
func TestAFailedBatchReadRefusesThePush(t *testing.T) {
	work := removalRepo(t,
		map[string]string{"a.go": guarded(1, true)},
		map[string]string{"a.go": guarded(1, false)})
	real := gitBlobs
	t.Cleanup(func() { gitBlobs = real })
	gitBlobs = func(string, []string) ([][]byte, error) { return nil, errors.New("boom") }
	v := judged(t, work)
	if len(v.failed) == 0 || !strings.Contains(strings.Join(v.failed, "\n"), "boom") {
		t.Errorf("failed = %v, want the read error to refuse the push", v.failed)
	}
}

// gitBlobs itself refuses what is not exactly the blob asked for.
func TestGitBlobsRefusesAnythingButTheBlobsAsked(t *testing.T) {
	work := removalRepo(t, map[string]string{"a.go": guarded(1, true), "b.go": guarded(2, true)}, map[string]string{"c.go": guarded(3, true)})
	ids := strings.Fields(gitIn(t, work, "rev-parse", "HEAD:a.go", "HEAD:b.go"))
	got, err := gitBlobs(work, ids)
	if err != nil || len(got) != 2 || string(got[0]) != guarded(1, true) || string(got[1]) != guarded(2, true) {
		t.Fatalf("gitBlobs = %q, %v, want both files in order", got, err)
	}
	if got, err := gitBlobs(work, nil); err != nil || got != nil {
		t.Errorf("no ids = %v, %v, want nothing and no process", got, err)
	}
	tree := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD^{tree}"))
	for name, bad := range map[string][]string{
		"a missing object": {ids[0], strings.Repeat("0", 40)},
		"a tree":           {tree},
	} {
		if got, err := gitBlobs(work, bad); err == nil {
			t.Errorf("%s: gitBlobs = %q, want an error", name, got)
		}
	}
	old := maxGitOut
	maxGitOut = 10
	t.Cleanup(func() { maxGitOut = old })
	if got, err := gitBlobs(work, ids); err == nil || !strings.Contains(err.Error(), "output over 10 bytes") {
		t.Errorf("over the output bound: gitBlobs = %q, %v, want the bound named", got, err)
	}
	maxGitOut = old
	// git itself failing is said as git's own failure, not as a short output.
	if got, err := gitBlobs(t.TempDir(), ids); err == nil || !strings.Contains(err.Error(), "exit status") || strings.Contains(err.Error(), "ends before") {
		t.Errorf("outside a repository: gitBlobs = %q, %v, want git's failure", got, err)
	}
}
