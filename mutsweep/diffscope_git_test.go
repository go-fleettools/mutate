package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A hunk header git printed that is not one is an error, not a file with no hunk.
func TestAMalformedHunkHeaderIsAnErrorNotAnEmptyDiff(t *testing.T) {
	work := diffRepo(t)
	withGit(t, func(args []string) ([]byte, error, bool) {
		if args[0] == "diff" {
			return []byte("@@ bogus @@\n"), nil, true
		}
		return nil, nil, false
	})
	if hs, err := hunksOf(work, "HEAD~1", "g.go"); err == nil || hs != nil {
		t.Errorf("hunks %v, error %v: a header that is not one was skipped", hs, err)
	}
}

// A file the working tree does not hold, or one HEAD does not, is not the file
// HEAD's diff describes; one that is the same blob is.
func TestHeadHoldsOnlyTheFileItHolds(t *testing.T) {
	work := diffRepo(t)
	s, err := resolveDiff(work, "HEAD~1")
	if err != nil {
		t.Fatal(err)
	}
	if err := headHolds(s, "g.go"); err != nil {
		t.Errorf("g.go is HEAD's own file: %v", err)
	}
	if err := headHolds(s, "missing.go"); err == nil {
		t.Error("a file the tree does not hold was read as HEAD's")
	}
	// A file HEAD does not hold says so, whatever its bytes hash to.
	if err := os.WriteFile(filepath.Join(work, "new.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := headHolds(s, "new.go"); err == nil || !strings.Contains(err.Error(), "not held by HEAD") {
		t.Errorf("an untracked file: %v, want 'not held by HEAD'", err)
	}
	// A symlink HEAD holds as such is still not a regular file.
	if err := os.Symlink("g.go", filepath.Join(work, "ln.go")); err != nil {
		t.Skip("no symlinks here")
	}
	gitIn(t, work, "add", "ln.go")
	gitIn(t, work, "commit", "-q", "-m", "link")
	s, err = resolveDiff(work, "HEAD~1")
	if err != nil {
		t.Fatal(err)
	}
	if err := headHolds(s, "ln.go"); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("a committed symlink: %v, want 'not a regular file'", err)
	}
}

// A clean filter does not make the file another one: with `git stripspace` as
// the filter, the edited guard stays in the diff and the untouched one stays out,
// and a file whose bytes a filter would hide from HEAD's blob is refused by name.
func TestACleanFilterDoesNotMoveTheDiffScope(t *testing.T) {
	work := diffRepo(t)
	gitIn(t, work, "config", "filter.strip.clean", "git stripspace")
	if err := os.WriteFile(filepath.Join(work, ".git", "info", "attributes"), []byte("g.go filter=strip\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	if code != 0 || !strings.Contains(out, "    1 of     2  g.go") {
		t.Errorf("exit %d, want 0 and the one edited guard of two:\n%s%s", code, out, errOut)
	}
	// A filter that turns any bytes into HEAD's blob does not make them HEAD's.
	gitIn(t, work, "config", "filter.strip.clean", "git show HEAD:g.go")
	if err := os.WriteFile(filepath.Join(work, "g.go"), []byte(guardedTwo+"\n// other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := resolveDiff(work, "HEAD~1")
	if err != nil {
		t.Fatal(err)
	}
	if err := headHolds(s, "g.go"); err == nil || !strings.Contains(err.Error(), "not the file HEAD holds") {
		t.Errorf("other bytes read as HEAD's through a filter: %v", err)
	}
}

// A diff line over the bound is an error, not a line that is skipped.
func TestADiffLineOverTheBoundIsRefused(t *testing.T) {
	work := diffRepo(t)
	old := maxDiffLine
	maxDiffLine = 8
	defer func() { maxDiffLine = old }()
	if hs, err := hunksOf(work, "HEAD~1", "g.go"); err == nil || hs != nil {
		t.Errorf("hunks %v, error %v: a line over the bound was read", hs, err)
	}
}

// The environment git inherits does not change what it reads.
func TestGitEnvDropsWhatChangesWhatGitReads(t *testing.T) {
	for _, n := range []string{"GIT_LITERAL_PATHSPECS", "GIT_REPLACE_REF_BASE", "GIT_DIR", "GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_3"} {
		if !gitEnvDropped(n) {
			t.Errorf("%s reaches git", n)
		}
	}
	for _, n := range []string{"PATH", "HOME", "GIT_CONFIG_GLOBAL", "GIT_CONFIG"} {
		if gitEnvDropped(n) {
			t.Errorf("%s is dropped", n)
		}
	}
}

// The lines a push changes are the hunk's new side and nothing past it: the
// line after the edited one is not "changed".
func TestChangedLinesAreTheNewSideOfTheHunkOnly(t *testing.T) {
	work := diffRepo(t)
	got, err := changedLines(work, "HEAD~1", "g.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got[10] {
		t.Errorf("changed lines %v, want only line 10", got)
	}
}

// Both sides of the "no command" refusal in parse: a sweep without one exits 2
// and its usage names -diff; -tally needs none and exits 0, its scope the LAST
// line, after whatever the tally says about the sites it leaves out.
func TestNoCommandIsRefusedForASweepAndAcceptedForATally(t *testing.T) {
	work := diffRepo(t)
	code, _, errOut := runOut("-dir", work)
	if code != 2 {
		t.Errorf("a sweep with no command exited %d, want 2", code)
	}
	mustContain(t, "the usage", errOut, "usage: mutsweep", "[-diff base-ref]")
	code, out, errOut := runOut("-dir", work, "-tally")
	if code != 0 {
		t.Fatalf("-tally with no command exited %d: %s", code, errOut)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if last := lines[len(lines)-1]; last != "scope: whole files" {
		t.Errorf("the last line of the tally is %q, want its scope:\n%s", last, out)
	}
}

// -tally -diff lists the files holding most refusals in the diff first, and a
// file with fewer in the diff never above one with more, whatever its name.
func TestTallyOfADiffOrdersByRefusalsInTheDiffThenName(t *testing.T) {
	all := []guard{{file: "a.go"}, {file: "b.go"}, {file: "b.go"}, {file: "c.go"}, {file: "c.go"}}
	kept := []guard{{file: "b.go"}, {file: "c.go"}}
	var out bytes.Buffer
	tallyDiff(all, kept, config{dir: "d", scope: &diffScope{base: "1", head: "2", kept: 2, total: 5}}, &out)
	want := "      1 of     2  b.go\n      1 of     2  c.go\n      0 of     1  a.go\n"
	if !strings.HasSuffix(out.String(), want) {
		t.Errorf("order wrong:\n%s", out.String())
	}
}

// diffscope.go: where git cannot answer, -diff refuses and says so; it never
// reads a failed answer as "nothing changed".
func TestADiffGitCannotAnswerIsRefused(t *testing.T) {
	work := diffRepo(t)
	resolve := func() error { _, err := resolveDiff(work, "HEAD~1"); return err }
	// A real head: headHolds reads HEAD's blob, never the index entry.
	scope, err := resolveDiff(work, "HEAD~1")
	if err != nil {
		t.Fatal(err)
	}
	apply := func() error {
		_, err := applyDiff(config{scope: scope}, []guard{{file: "g.go", line: 1}})
		return err
	}
	cases := []struct {
		name string
		fail func(a []string) bool
		call func() error
	}{
		{"the prefix", func(a []string) bool { return a[0] == "rev-parse" && a[1] == "--show-prefix" }, resolve},
		{"HEAD", func(a []string) bool { return a[0] == "rev-parse" && a[len(a)-1] == "HEAD^{commit}" }, resolve},
		{"the status of a file", func(a []string) bool { return a[0] == "status" }, apply},
		{"the diff of a file", func(a []string) bool { return a[0] == "diff" }, apply},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withGit(t, func(args []string) ([]byte, error, bool) {
				if c.fail(args) {
					return nil, errors.New("git failed"), true
				}
				return nil, nil, false
			})
			if err := c.call(); err == nil || !strings.Contains(err.Error(), "git failed") {
				t.Errorf("git could not answer %s and the error was %v", c.name, err)
			}
		})
	}
}
