package main

import (
	"strings"
	"testing"
)

// Review of #72 (opus). hunksOf runs a porcelain `git diff`, which honours
// .gitattributes: a `-diff` (or `binary`) attribute makes git print
// "Binary files ... differ" and NO hunk header, so every refusal of the file
// reads as untouched. -diff then says "0 refusals in diff" and exits 0, and
// the gate's changedLines (which now shares hunksOf) sees no changed line.

// A new file under `*.go -diff` is not "wholly in the diff", as the flag's
// help and the package doc promise.
func TestReview72ANewFileMarkedMinusDiffIsStillInTheDiff(t *testing.T) {
	work := diffRepo(t)
	writeAll(t, work, map[string]string{
		".gitattributes": "*.go -diff\n",
		"h.go":           strings.Replace(guardedOne, "Check", "Other", 1),
	})
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "a new file, diff attribute unset")
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	mustContain(t, "the tally", out, "    1 of     1  h.go")
}

// An edited refusal in a file whose diff attribute is unset escapes both the
// -diff selection and the push gate.
func TestReview72AnEditedRefusalUnderMinusDiffIsChanged(t *testing.T) {
	work := diffRepo(t) // HEAD edits the guard on line 10 of g.go
	writeAll(t, work, map[string]string{".gitattributes": "*.go -diff\n"})
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "diff attribute unset")
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~2", "-tally")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	mustContain(t, "the tally", out, "    1 of     2  g.go")
	got, err := changedLines(work, "HEAD~2", "g.go")
	if err != nil {
		t.Fatal(err)
	}
	if !got[10] {
		t.Errorf("the gate's changed lines are %v: line 10 was edited and the gate will not ask about it", got)
	}
}
