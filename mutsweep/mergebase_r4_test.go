package main

import (
	"errors"
	"strings"
	"testing"
)

// R4-6: main has moved past the fork point. The change is what the topic added
// since it left main, so -diff main judges against the merge base: the guard
// main's own commit moved is not the topic's, and the one the topic moved is.
func TestDiffJudgesAgainstTheMergeBaseWhenTheRefMovedOn(t *testing.T) {
	work := diffRepo(t) // main: A (two guards), B (second bound moved)
	fork := shaOf(t, work, "HEAD~1")
	gitIn(t, work, "checkout", "-q", "-b", "topic", fork)
	writeAll(t, work, map[string]string{"g.go": strings.Replace(guardedTwo, "n < 0", "n < 1", 1)})
	gitIn(t, work, "commit", "-q", "-am", "move the first bound")

	s, err := resolveDiff(work, "main")
	if err != nil {
		t.Fatal(err)
	}
	if s.base != fork {
		t.Errorf("base %s, want the merge base %s, not main's tip %s", s.base, fork, shaOf(t, work, "main"))
	}
	code, out, errOut := runOut("-dir", work, "-diff", "main", "-tally")
	if code != 0 || !strings.Contains(out, "    1 of     2  g.go") {
		t.Errorf("exit %d, want the one guard the topic moved, of two:\n%s%s", code, out, errOut)
	}
}

// A merge base the gate cannot read is a refusal, not a diff against the tip.
func TestDiffRefusesWhenTheMergeBaseCannotBeRead(t *testing.T) {
	work := diffRepo(t)
	// The message is part of the check: a git failure that carried on would still
	// be refused later, by the id test, and say another thing.
	for name, c := range map[string]struct {
		reply func() ([]byte, error, bool)
		want  string
	}{
		"git fails":  {func() ([]byte, error, bool) { return nil, errors.New("boom"), true }, "no merge base with HEAD: boom"},
		"not an id":  {func() ([]byte, error, bool) { return []byte("^abc\n"), nil, true }, "the merge base is not a commit id"},
		"empty line": {func() ([]byte, error, bool) { return []byte("\n"), nil, true }, "the merge base is not a commit id"},
	} {
		withGit(t, func(args []string) ([]byte, error, bool) {
			if args[0] == "merge-base" {
				return c.reply()
			}
			return nil, nil, false
		})
		s, err := resolveDiff(work, "HEAD~1")
		if err == nil || s != nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: scope %v, error %v, want a refusal saying %q", name, s, err, c.want)
		}
	}
}
