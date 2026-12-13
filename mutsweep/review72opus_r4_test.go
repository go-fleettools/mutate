package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Review of #72 round 4 (opus), not committed. Each test states a property of
// the gate or of -diff; RED means the property does not hold at the head.

// pushRepo: main holds files base, pushed to origin; branch feature then
// applies edit (which writes files and runs git) and commits everything.
func pushRepo(t *testing.T, base map[string]string, edit func(work string)) string {
	t.Helper()
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	work := filepath.Join(root, "work")
	gitIn(t, root, "init", "--bare", "-b", "main", origin)
	gitIn(t, root, "init", "-b", "main", work)
	files := map[string]string{"go.mod": "module example.com/g\n\ngo 1.27\n"}
	for k, v := range base {
		files[k] = v
	}
	writeAll(t, work, files)
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "base")
	gitIn(t, work, "remote", "add", "origin", origin)
	gitIn(t, work, "push", "origin", "main")
	gitIn(t, work, "checkout", "-b", "feature")
	edit(work)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-m", "feature")
	return work
}

func mustRefuse(t *testing.T, work, what string) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	code, msg, why := hookOn(t, work, "gitpush")
	t.Logf("%s: exit %d\nstdout %.400q\nstderr %.400q", what, code, msg, why)
	if code != 2 {
		t.Errorf("%s: an unswept changed refusal was allowed (exit %d)", what, code)
	}
}

const multiLine = `package g

import "errors"

func Check(n int) error {
	if n < 0 ||
		n > 100 ||
		n == 42 {
		return errors.New("bad")
	}
	return nil
}
`

// W1: the push rewrites the SECOND line of a refusal's condition.
func TestReview72R4GateSeesAnEditOnTheSecondLineOfACondition(t *testing.T) {
	work := pushRepo(t, map[string]string{"g.go": multiLine}, func(w string) {
		writeAll(t, w, map[string]string{"g.go": strings.Replace(multiLine, "n > 100", "n > 1000", 1)})
	})
	mustRefuse(t, work, "second-line edit")
	// -diff, for comparison, keeps it (any line of the span).
	code, out, errOut := runOut("-dir", work, "-diff", "main", "-tally")
	t.Logf("-diff: exit %d\n%s%s", code, out, errOut)
}

// W2: the push deletes a disjunct of the condition: a pure deletion.
func TestReview72R4GateSeesADeletedDisjunct(t *testing.T) {
	work := pushRepo(t, map[string]string{"g.go": multiLine}, func(w string) {
		writeAll(t, w, map[string]string{"g.go": strings.Replace(multiLine, "\t\tn > 100 ||\n", "", 1)})
	})
	mustRefuse(t, work, "deleted disjunct")
	code, out, errOut := runOut("-dir", work, "-diff", "main", "-tally")
	t.Logf("-diff: exit %d\n%s%s", code, out, errOut)
	if !strings.Contains(out, "1 refusals in the diff") {
		t.Errorf("-diff dropped the refusal whose condition lost a line")
	}
}

// W3: CRLF line endings.
func TestReview72R4CRLF(t *testing.T) {
	crlf := strings.ReplaceAll(guardedTwo, "\n", "\r\n")
	work := pushRepo(t, map[string]string{"g.go": crlf, ".gitattributes": "* -text\n"}, func(w string) {
		writeAll(t, w, map[string]string{"g.go": strings.Replace(crlf, "n > 100", "n > 99", 1)})
	})
	mustRefuse(t, work, "crlf")
	code, out, errOut := runOut("-dir", work, "-diff", "main", "-tally")
	t.Logf("-diff: exit %d\n%s%s", code, out, errOut)
	if !strings.Contains(out, "    1 of     2  g.go") {
		t.Errorf("-diff lost the CRLF edit")
	}
}

// W4: no newline at end of file, the edited refusal on the last lines.
func TestReview72R4NoNewlineAtEOF(t *testing.T) {
	src := "package g\n\nimport \"errors\"\n\nfunc Check(n int) error {\n\tif n > 100 { return errors.New(\"big\") }; return nil }"
	work := pushRepo(t, map[string]string{"g.go": src}, func(w string) {
		writeAll(t, w, map[string]string{"g.go": strings.Replace(src, "n > 100", "n > 99", 1)})
	})
	mustRefuse(t, work, "no newline")
	code, out, errOut := runOut("-dir", work, "-diff", "main", "-tally")
	t.Logf("-diff: exit %d\n%s%s", code, out, errOut)
	if !strings.Contains(out, "1 refusals in the diff") {
		t.Errorf("-diff lost the edit at EOF")
	}
}

// W5: a mode change alone touches no line (informative), and a mode change
// with an edit still sees the edit.
func TestReview72R4ModeChange(t *testing.T) {
	work := pushRepo(t, map[string]string{"g.go": guardedTwo}, func(w string) {
		writeAll(t, w, map[string]string{"g.go": strings.Replace(guardedTwo, "n > 100", "n > 99", 1)})
		if err := os.Chmod(filepath.Join(w, "g.go"), 0o755); err != nil {
			t.Fatal(err)
		}
	})
	mustRefuse(t, work, "mode+edit")
	hs, err := hunksOf(work, "main", "g.go")
	t.Logf("hunks %v %v", hs, err)
}

// W6: rename with an edit. Must refuse; informative: how many refusals the
// gate asks about (the untouched one too means it over-requires).
func TestReview72R4RenameWithEdit(t *testing.T) {
	work := pushRepo(t, map[string]string{"a.go": guardedTwo}, func(w string) {
		gitIn(t, w, "mv", "a.go", "b.go")
		writeAll(t, w, map[string]string{"b.go": strings.Replace(guardedTwo, "n > 100", "n > 99", 1)})
	})
	mustRefuse(t, work, "rename+edit")
	v, err := judge(work)
	t.Logf("only %v refused %v unjudged %v err %v", v.only, v.refused, v.unjudged, err)
	if len(v.only["b.go"]) != 1 {
		t.Errorf("the rename asks about %v, want only the edited refusal b.go:9", v.only["b.go"])
	}
}

// W7: a file name git quotes (non-ASCII) in `diff --name-only`.
func TestReview72R4QuotedFileName(t *testing.T) {
	work := pushRepo(t, map[string]string{"é.go": guardedTwo}, func(w string) {
		writeAll(t, w, map[string]string{"é.go": strings.Replace(guardedTwo, "n > 100", "n > 99", 1)})
	})
	mustRefuse(t, work, "quoted name")
	v, _ := judge(work)
	t.Logf("only %v unjudged %v", v.only, v.unjudged)
}

// W8: diff.renames=copies (a legitimate user config): a new file detected as
// a COPY has status C, which --diff-filter=AMR leaves out of the judgement.
func TestReview72R4CopyDetectionHidesANewFile(t *testing.T) {
	work := pushRepo(t, map[string]string{"a.go": guardedTwo}, func(w string) {
		gitIn(t, w, "config", "diff.renames", "copies")
		writeAll(t, w, map[string]string{
			"a.go": strings.Replace(guardedTwo, "anything over", "anything above", 1),
			"b.go": strings.Replace(strings.Replace(guardedTwo, "Check", "Check2", -1), "n > 100", "n > 99", 1),
		})
	})
	t.Logf("name-status: %s", gitIn(t, work, "diff", "--name-status", "main", "HEAD"))
	mustRefuse(t, work, "copy")
	v, _ := judge(work)
	t.Logf("only %v unjudged %v", v.only, v.unjudged)
}

// W9: -diff with a two-dot base that moved on: the hook judges against the
// merge base, -diff against the ref. Informative.
func TestReview72R4DiffAgainstAMovedBase(t *testing.T) {
	work := pushRepo(t, map[string]string{"g.go": guardedTwo}, func(w string) {
		writeAll(t, w, map[string]string{"g.go": strings.Replace(guardedTwo, "n > 100", "n > 99", 1)})
	})
	gitIn(t, work, "checkout", "main")
	writeAll(t, work, map[string]string{"g.go": strings.Replace(guardedTwo, "n > 100", "n > 99", 1)})
	gitIn(t, work, "commit", "-am", "main takes the same edit")
	gitIn(t, work, "checkout", "feature")
	code, out, errOut := runOut("-dir", work, "-diff", "main", "-tally")
	t.Logf("-diff main: exit %d\n%s%s", code, out, errOut)
}
