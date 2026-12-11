package main

import (
	"strings"
	"testing"
)

// Review of #72 round 3 (opus). guard.line and guard.end come from
// fset.Position, which go/token ADJUSTS for `//line` directives; the hunks come
// from git, which counts physical lines. In a file holding a `//line`
// directive, the two numberings differ, so the refusal an edit touches is not
// the one -diff keeps.

// lineDirectiveBase: the second guard sits on PHYSICAL line 10, which the
// directive on line 5 makes logical line 5.
const lineDirectiveBase = `package g

import "errors"

//line g.go:1
func Check(n int) error {
	if n < 0 {
		return errors.New("negative")
	}
	if n > 100 {
		return errors.New("big")
	}
	return nil
}
`

func lineDirectiveRepo(t *testing.T) string {
	t.Helper()
	work := t.TempDir()
	gitIn(t, work, "init", "-b", "main")
	writeAll(t, work, map[string]string{"go.mod": "module example.com/g\n\ngo 1.27\n", "g.go": lineDirectiveBase})
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "two guards under a line directive")
	writeAll(t, work, map[string]string{"g.go": strings.Replace(lineDirectiveBase, "n > 100", "n > 99", 1)})
	gitIn(t, work, "commit", "-am", "move the second bound")
	return work
}

// The edit rewrites the condition of the second refusal: -diff must keep it.
func TestReview72R3ALineDirectiveDoesNotHideTheEditedRefusal(t *testing.T) {
	work := lineDirectiveRepo(t)
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	mustContain(t, "the tally", out, "1 refusals in the diff, of 2", "    1 of     2  g.go")
}

// The -diff help promises "ANY line of its span (the whole if statement)". In
// boundary mode a comparison's span is the operator's line to the expression's
// end, so an edit to its left operand on an earlier line of the condition
// leaves its boundary mutant out.
const boundaryBase = `package g

func limit(n, m int) int { return n + m }

func Check(n int) bool {
	if limit(n,
		1) > 100 {
		return false
	}
	return true
}
`

func TestReview72R3ABoundaryOfAnEditedConditionIsInTheDiff(t *testing.T) {
	work := t.TempDir()
	gitIn(t, work, "init", "-b", "main")
	writeAll(t, work, map[string]string{"go.mod": "module example.com/g\n\ngo 1.27\n", "g.go": boundaryBase})
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "a guard over two lines")
	writeAll(t, work, map[string]string{"g.go": strings.Replace(boundaryBase, "if limit(n,", "if limit(-n,", 1)})
	gitIn(t, work, "commit", "-am", "edit the left operand")
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-mutate", "boundary", "-tally")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	mustContain(t, "the tally", out, "    1 of     1  g.go")
}

// The push gate shares the numbering: the guard whose condition the push
// rewrote must be on a changed line (pre-existing on main, reached by the same
// helpers -diff now shares).
func TestReview72R3TheGateSeesTheRewrittenConditionUnderALineDirective(t *testing.T) {
	work := lineDirectiveRepo(t)
	src := []byte(gitIn(t, work, "show", "HEAD:g.go"))
	gs, err := guardsIn(work, "g.go", src, false)
	if err != nil || len(gs) != 2 {
		t.Fatalf("guards %v, %v", gs, err)
	}
	changed, err := changedLines(work, "HEAD~1", "g.go")
	if err != nil {
		t.Fatal(err)
	}
	if !changed[gs[1].line] {
		t.Errorf("the rewritten refusal (reported at line %d) is not on a changed line %v: the gate does not ask about it", gs[1].line, changed)
	}
}
