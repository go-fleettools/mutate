package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ⛔ gitBlobs trusts nothing git prints: fewer answers than ids, a size that is not
// a number, is negative, or reaches past the output are each an error (a refusal of
// the push), never a short or empty package read as "no guard here".
func TestGitBlobsRefusesAnOutputThatIsNotWhatWasAsked(t *testing.T) {
	id := strings.Repeat("a", 40)
	id2 := strings.Repeat("b", 40)
	for _, c := range []struct {
		name, out, want string
		ids             []string
	}{
		{"no output at all", "", "output ends before", []string{id}},
		{"the second answer is missing", id + " blob 2\nab\n", "output ends before", []string{id, id2}},
		{"a size past the output", id + " blob 99\nab\n", "does not fit its output", []string{id}},
		{"a size that is the whole output", id + " blob 2\nab", "does not fit its output", []string{id}},
		{"a size that is not a number", id + " blob x\nab\n", "does not fit its output", []string{id}},
		{"a negative size", id + " blob -1\nab\n", "does not fit its output", []string{id}},
		{"another object", id2 + " blob 2\nab\n", "object " + id, []string{id}},
		{"a tree", id + " tree 2\nab\n", "object " + id, []string{id}},
		// The byte after a blob must be git's newline: a wrong size on the LAST blob
		// would otherwise return a truncated file without an error.
		{"no newline after the last blob", id + " blob 2\nabX", "not followed by a newline", []string{id}},
		{"a size one short, the last blob", id + " blob 1\nab\n", "not followed by a newline", []string{id}},
		{"bytes after the last object", id + " blob 2\nab\nextra", "after the last object", []string{id}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeGit(t, c.out)
			// A guard removed makes gitBlobs index past its output and panic: say it
			// as a failed assertion, not a crash of the whole test binary.
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("gitBlobs panicked on %q: %v, want an error containing %q", c.out, r, c.want)
				}
			}()
			got, err := gitBlobs(t.TempDir(), c.ids)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("gitBlobs = %q, %v, want an error containing %q", got, err, c.want)
			}
		})
	}
	t.Run("the exact answer is read", func(t *testing.T) {
		fakeGit(t, id+" blob 2\nab\n"+id2+" blob 0\n\n")
		got, err := gitBlobs(t.TempDir(), []string{id, id2})
		if err != nil || len(got) != 2 || string(got[0]) != "ab" || len(got[1]) != 0 {
			t.Fatalf("gitBlobs = %q, %v, want ab and an empty blob", got, err)
		}
		// Each blob owns its capacity: an append to one never reaches the next.
		if cap(got[0]) != len(got[0]) {
			t.Errorf("cap(blob 0) = %d, want %d: it aliases the shared buffer", cap(got[0]), len(got[0]))
		}
		_ = append(got[0], 'Z', 'Z', 'Z')
		if len(got[1]) != 0 {
			t.Errorf("an append to blob 0 changed blob 1: %q", got[1])
		}
	})
}

// The memo is for a ref, which is a fixed thing. The working tree is not: a file
// edited between two reads must show in the second.
func TestTheMemoNeverKeepsTheWorkingTree(t *testing.T) {
	root := t.TempDir()
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(root, "a.go"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(guarded(1, true))
	memo := pkgMemo{}
	first, err := memo.pkgOf(source{root: root}, ".")
	if err != nil {
		t.Fatal(err)
	}
	write(guarded(1, false))
	second, err := memo.pkgOf(source{root: root}, ".")
	if err != nil {
		t.Fatal(err)
	}
	if len(memo) != 0 {
		t.Errorf("the memo holds %d entries for the working tree, want none", len(memo))
	}
	if string(first.src["a.go"]) == string(second.src["a.go"]) {
		t.Errorf("the second read is the first: the edit of the working tree was not seen")
	}
}

// ⛔ A shallow clone that holds no base to compare with is refused, not judged as
// "nothing changed": the push is not let through on a base the clone lacks.
func TestAShallowCloneWithoutTheBaseIsRefused(t *testing.T) {
	work := removalRepo(t,
		map[string]string{"a.go": guarded(1, true)},
		map[string]string{"a.go": guarded(1, false)})
	origin := strings.TrimSpace(gitIn(t, work, "remote", "get-url", "origin"))
	gitIn(t, work, "push", "origin", "feature")
	shallow := filepath.Join(t.TempDir(), "shallow")
	gitIn(t, filepath.Dir(shallow), "clone", "--depth", "1", "--single-branch", "-b", "feature", "file://"+origin, shallow)
	gitIn(t, shallow, "update-ref", "-d", "refs/remotes/origin/HEAD")
	if got := strings.TrimSpace(gitIn(t, shallow, "rev-parse", "--is-shallow-repository")); got != "true" {
		t.Fatalf("the fixture is not shallow: %q", got)
	}
	top := strings.TrimSpace(gitIn(t, shallow, "rev-parse", "--show-toplevel"))
	want := top + " is a shallow clone: its merge base with the remote is the cut of the history, not the fork point, so what the push adds cannot be told (run `git fetch --unshallow`)"
	_, err := judge(shallow, "")
	if err == nil || err.Error() != want {
		t.Fatalf("judge on a shallow clone = %v, want exactly %q", err, want)
	}
}

// A repository (not shallow) that remembers none of origin/HEAD, origin/main,
// origin/master has no base for the offline sweep side either: refused, naming them.
func TestARepositoryWithoutAnyOriginRefHasNoBase(t *testing.T) {
	work := removalRepo(t,
		map[string]string{"a.go": guarded(1, true)},
		map[string]string{"a.go": guarded(1, false)})
	for _, ref := range []string{"refs/remotes/origin/HEAD", "refs/remotes/origin/main", "refs/remotes/origin/master"} {
		gitIn(t, work, "update-ref", "-d", ref)
	}
	top := strings.TrimSpace(gitIn(t, work, "rev-parse", "--show-toplevel"))
	_, base, err := baseOf(work)
	want := "no origin/HEAD, origin/main or origin/master in " + top + " to compare HEAD with"
	if err == nil || err.Error() != want || base != "" {
		t.Fatalf("baseOf = %q, %v, want a refusal exactly %q", base, err, want)
	}
}
