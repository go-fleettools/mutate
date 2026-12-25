package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shortRef cuts a full object id and nothing else.
func TestShortRefCutsOnlyAFullObjectID(t *testing.T) {
	full := "0123456789abcdef0123456789abcdef01234567"
	upper := "0123456789ABCDEF0123456789ABCDEF01234567"
	for in, want := range map[string]string{
		full:                    full[:12],
		"main":                  "main",
		strings.Repeat("g", 40): strings.Repeat("g", 40), // 40 long, not hex
		full[:39]:               full[:39],
		upper:                   upper,
	} {
		if got := shortRef(in); got != want {
			t.Errorf("shortRef(%q) = %q, want %q", in, got, want)
		}
	}
}

// goTree and goBlobs, one side each: the names the ref lists with their blob ids, the
// working tree's files read in place; a failed read is an error, not an empty package.
func TestGoTreeAndGoBlobsReadBothSides(t *testing.T) {
	work := removalRepo(t,
		map[string]string{"a.go": guarded(1, true), "a_test.go": "package g\n", "n.txt": "x", "sub/s.go": guarded(9, true)},
		map[string]string{"b.go": guarded(2, true)})
	for name, s := range map[string]source{"working tree": {root: work}, "a ref": {root: work, ref: "HEAD"}} {
		names, ids, err := s.goTree(".")
		if err != nil {
			t.Fatalf("%s: goTree: %v", name, err)
		}
		if strings.Join(names, ",") != "a.go,b.go" {
			t.Errorf("%s: names = %v, want a.go,b.go (no test file, no .txt, no subdirectory)", name, names)
		}
		if (s.ref != "") != (len(ids) == len(names)) {
			t.Errorf("%s: %d ids for %d names", name, len(ids), len(names))
		}
		all, err := s.goBlobs(names, ids)
		if err != nil || string(all["a.go"]) != guarded(1, true) || string(all["b.go"]) != guarded(2, true) {
			t.Errorf("%s: goBlobs = %q, %v", name, all, err)
		}
	}
	if _, err := (source{root: work}).goBlobs([]string{"gone.go"}, nil); err == nil {
		t.Error("a working-tree file that cannot be read: goBlobs returned no error")
	}
	if _, err := (source{root: work, ref: "HEAD"}).goBlobs([]string{"a.go"}, []string{strings.Repeat("0", 40)}); err == nil {
		t.Error("a missing blob: goBlobs returned no error")
	}
	if _, _, err := (source{root: work, ref: "no-such-ref"}).goTree("."); err == nil {
		t.Error("an unknown ref: goTree returned no error")
	}
}

// A push of a few commits (the fast-forward go-authn measured at 25 s under load) is
// the same few git processes as one commit: the memo reads each package once per side
// however many of the commits touch it, and nothing grows with the files of the package.
func TestAFastForwardOfFourCommitsReadsThePackageOncePerSide(t *testing.T) {
	counts := map[int][3]int{}
	for _, n := range []int{12, 150} {
		base := map[string]string{}
		for i := 0; i < n; i++ {
			base[fmt.Sprintf("f%03d.go", i)] = guarded(i, true)
		}
		work := removalRepo(t, base, map[string]string{"f000.go": guarded(0, false)})
		for c := 1; c <= 3; c++ { // three more commits, each dropping another guard
			p := filepath.Join(work, fmt.Sprintf("f%03d.go", c))
			if err := os.WriteFile(p, []byte(guarded(c, false)), 0o644); err != nil {
				t.Fatal(err)
			}
			gitIn(t, work, "add", "-A")
			gitIn(t, work, "commit", "-m", fmt.Sprintf("commit %d", c+1))
		}
		var shows, catFiles, procs int
		realBlobs := gitBlobs
		t.Cleanup(func() { gitBlobs = realBlobs })
		gitBlobs = func(dir string, ids []string) ([][]byte, error) {
			catFiles++
			return realBlobs(dir, ids)
		}
		withGit(t, func(args []string) ([]byte, error, bool) {
			procs++
			if len(args) > 0 && args[0] == "show" {
				shows++
			}
			return nil, nil, false
		})
		v := judged(t, work)
		if got := len(v.removed); got != 4 {
			t.Fatalf("%d files: %d refusals removed, want the 4 the commits drop: %v", n, got, removedOf(v))
		}
		if catFiles != 2 {
			t.Errorf("%d files: cat-file --batch ran %d times, want 2", n, catFiles)
		}
		counts[n] = [3]int{catFiles, shows, procs}
	}
	if counts[12] != counts[150] {
		t.Errorf("git processes (cat-files, shows, all) grew with the package: 12 files %v, 150 files %v", counts[12], counts[150])
	}
}
