package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// -diff <base-ref>: the refusals a change touches, not every refusal of its files.

func writeAll(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// diffRepo is a repository with a base commit (guardedTwo: guards on lines 7
// and 10) and a second commit that moves the bound of the SECOND guard only.
func diffRepo(t *testing.T) (work string) {
	t.Helper()
	work = t.TempDir()
	gitIn(t, work, "init", "-b", "main")
	writeAll(t, work, map[string]string{"go.mod": "module example.com/g\n\ngo 1.27\n", "g.go": guardedTwo, "g_test.go": heldTest})
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "two guards")
	writeAll(t, work, map[string]string{"g.go": strings.Replace(guardedTwo, "n > 100", "n > 99", 1)})
	gitIn(t, work, "commit", "-am", "move the second bound")
	return work
}

func runOut(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func shaOf(t *testing.T, work, rev string) string {
	t.Helper()
	return strings.TrimSpace(gitIn(t, work, "rev-parse", rev))
}

func mustContain(t *testing.T, what, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("%s does not say %q:\n%s", what, w, got)
		}
	}
}

// An edited guard is in the diff; an untouched one in the same file is not. The
// tally says so per file, and states its scope with both commits.
func TestTallyOfADiffCountsTheEditedGuardAgainstTheWholeFile(t *testing.T) {
	work := diffRepo(t)
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	scope := "scope: diff " + shaOf(t, work, "HEAD~1")[:12] + ".." + shaOf(t, work, "HEAD")[:12] +
		", 1 of 2 refusals in the swept files"
	mustContain(t, "the tally", out, scope, "1 refusals in the diff, of 2 in 1 file(s)", "    1 of     2  g.go")
}

// Every record states its scope: the whole-file tally and sweep too.
func TestAWholeFileTallyStatesItsScope(t *testing.T) {
	work := diffRepo(t)
	code, out, _ := runOut("-dir", work, "-tally")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	mustContain(t, "the tally", out, "2 refusals in 1 file(s)", "scope: whole files")
	if strings.Contains(out, "diff") {
		t.Errorf("a whole-file tally mentions a diff:\n%s", out)
	}
}

// The sweep itself sweeps the edited guard alone, says so in the header and
// after the summary, and files a record the gate cannot mistake for a sweep.
func TestADiffSweepRunsOnlyTheEditedGuard(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := diffRepo(t)
	bin := buildMutate(t)
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-mutate-bin", bin, "--", "go", "test", "./...")
	if code != 0 {
		t.Fatalf("exit %d:\n%s\n%s", code, out, errOut)
	}
	scope := "scope: diff " + shaOf(t, work, "HEAD~1")[:12] + ".." + shaOf(t, work, "HEAD")[:12] +
		", 1 of 2 refusals in the swept files"
	mustContain(t, "the sweep", out, "mutsweep: 1 refusals,", "g.go:10", "\n1 mutations: 1 caught", scope)
	if strings.Contains(out, "g.go:7") {
		t.Errorf("an untouched guard was swept:\n%s", out)
	}
	if strings.Count(out, scope) != 2 {
		t.Errorf("the scope is stated %d times, want the header and the summary:\n%s", strings.Count(out, scope), out)
	}
}

// ⛔ THE GATE: a record of a diff sweep covers the diff's lines and nothing else,
// even when the push changed more. Base for the sweep is the previous commit, the
// gate's base is origin/main, so the gate sees BOTH guards changed.
func TestADiffRecordDoesNotSatisfyTheGateForRefusalsOutsideTheDiff(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t) // main: guard on 7; feature adds the guard on 10
	bin := buildMutate(t)
	writeAll(t, work, map[string]string{"g.go": strings.Replace(guardedTwo, "n < 0", "n < 1", 1)})
	gitIn(t, work, "commit", "-am", "move the first bound too")
	if code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-mutate-bin", bin, "--", "go", "test", "./..."); code != 0 {
		t.Fatalf("exit %d:\n%s\n%s", code, out, errOut)
	}
	code, _, why := hookOn(t, work, "gitpush")
	if code != 2 || !strings.Contains(why, "never swept as committed: g.go:10") || strings.Contains(why, "g.go:7") {
		t.Fatalf("a record of the diff's line 7 vouched for line 10 (exit %d):\n%s", code, why)
	}
	// The control: sweeping from origin/main's side covers both, and the gate lets it by.
	if code, out, errOut := runOut("-dir", work, "-diff", "origin/main", "-mutate-bin", bin, "--", "go", "test", "./..."); code != 0 {
		t.Fatalf("exit %d:\n%s\n%s", code, out, errOut)
	}
	if code, msg, why := hookOn(t, work, "gitpush"); code != 0 || msg != "" || why != "" {
		t.Fatalf("both guards swept through -diff origin/main, but the push is not allowed in silence: exit %d, %q, %q", code, msg, why)
	}
}

// A file the diff adds is wholly in it.
func TestAGuardInANewFileIsInTheDiff(t *testing.T) {
	work := diffRepo(t)
	writeAll(t, work, map[string]string{"h.go": strings.Replace(guardedOne, "Check", "Other", 1)})
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "a new file")
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	mustContain(t, "the tally", out, "scope: diff", ", 1 of 3 refusals", "    1 of     1  h.go", "    0 of     2  g.go")
}

const deletionBase = `package g

import "errors"

func Check(n int) error {
	n++
	n--
	if n < 0 {
		return errors.New("negative")
	}
	n++
	return nil
}
`

// A deleted line NEXT to a guard does not make it changed: only a line removed
// from inside its span does.
func TestADeletedLineNextToAGuardDoesNotPutItInTheDiff(t *testing.T) {
	work := t.TempDir()
	gitIn(t, work, "init", "-b", "main")
	writeAll(t, work, map[string]string{"g.go": deletionBase})
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "base")
	// Drop the line just before the guard, and the one just after it.
	edited := strings.Replace(strings.Replace(deletionBase, "\tn--\n", "", 1), "\tn++\n\treturn", "\treturn", 1)
	writeAll(t, work, map[string]string{"g.go": edited})
	gitIn(t, work, "commit", "-am", "delete both neighbours")
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	mustContain(t, "the tally", out, "0 refusals in the diff, of 1", "    0 of     1  g.go")

	// A line removed from INSIDE the guard's span does.
	inside := strings.Replace(deletionBase, "\t\treturn errors.New(\"negative\")\n", "\t\tn = 0\n\t\treturn errors.New(\"negative\")\n", 1)
	writeAll(t, work, map[string]string{"g.go": inside})
	gitIn(t, work, "commit", "-am", "a line inside")
	writeAll(t, work, map[string]string{"g.go": deletionBase})
	gitIn(t, work, "commit", "-am", "and removed again")
	code, out, errOut = runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	mustContain(t, "the tally", out, "1 refusals in the diff, of 1", "    1 of     1  g.go")
}

// A change in the BODY of a guard, its condition untouched, still puts it in the
// diff: any line of the span counts.
func TestAChangeInsideTheSpanPutsTheGuardInTheDiff(t *testing.T) {
	work := diffRepo(t)
	writeAll(t, work, map[string]string{"g.go": strings.Replace(guardedTwo, `"big"`, `"too big"`, 1)})
	gitIn(t, work, "commit", "-am", "reword the message")
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	mustContain(t, "the tally", out, "1 refusals in the diff, of 2")
}

// A diff holding no refusal sweeps nothing, says so, exits 0, and runs no command.
func TestAZeroRefusalDiffSaysSoAndSweepsNothing(t *testing.T) {
	store := t.TempDir()
	t.Setenv(recordsEnv, store)
	work := diffRepo(t)
	writeAll(t, work, map[string]string{"g.go": strings.Replace(strings.Replace(guardedTwo, "n > 100", "n > 99", 1),
		"anything over a hundred", "anything above", 1)})
	gitIn(t, work, "commit", "-am", "a comment")
	// The command would fail if it ran.
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-mutate-bin", "does-not-exist", "--", "false")
	if code != 0 {
		t.Fatalf("exit %d:\n%s\n%s", code, out, errOut)
	}
	mustContain(t, "the output", out, "0 refusals in diff", "NOT a sweep of the files", ", 0 of 2 refusals in the swept files")
	if es, _ := os.ReadDir(store); len(es) != 0 {
		t.Errorf("a sweep of nothing filed %d record(s)", len(es))
	}
}

func TestADiffRefIsResolvedAndRefusedWhenItIsNotACommit(t *testing.T) {
	work := diffRepo(t)
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"unknown ref", []string{"-diff", "no-such-ref", "-tally"}, "not a commit this repository holds"},
		{"empty ref", []string{"-diff", "", "-tally"}, "does not start with -"},
		{"an option for git", []string{"-diff=--output=/x", "-tally"}, "does not start with -"},
		{"with -only", []string{"-diff", "HEAD~1", "-only", "g.go:7", "-tally"}, "contradict"},
	} {
		code, out, errOut := runOut(append([]string{"-dir", work}, tc.args...)...)
		if code != 2 || out != "" || !strings.Contains(errOut, tc.want) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q; want exit 2 saying %q", tc.name, code, out, errOut, tc.want)
		}
	}
	// Not a repository at all.
	plain := t.TempDir()
	writeAll(t, plain, map[string]string{"g.go": guardedOne})
	if code, _, errOut := runOut("-dir", plain, "-diff", "HEAD", "-tally"); code != 2 || !strings.Contains(errOut, "needs a git repository") {
		t.Errorf("a directory outside git: exit %d, %q", code, errOut)
	}
	// A repository with no commit has no HEAD.
	empty := t.TempDir()
	gitIn(t, empty, "init", "-b", "main")
	writeAll(t, empty, map[string]string{"g.go": guardedOne})
	if code, _, errOut := runOut("-dir", empty, "-diff", "HEAD", "-tally"); code != 2 || !strings.Contains(errOut, "is not a commit") {
		t.Errorf("a repository without a commit: exit %d, %q", code, errOut)
	}
}

// An uncommitted edit makes the file's lines differ from the diff's.
func TestADiffOfAFileWithUncommittedEditsIsRefused(t *testing.T) {
	work := diffRepo(t)
	writeAll(t, work, map[string]string{"g.go": guardedTwo + "\n// edited\n"})
	code, out, errOut := runOut("-dir", work, "-diff", "HEAD~1", "-tally")
	if code != 2 || out != "" || !strings.Contains(errOut, "g.go has changes that are not committed") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

// -diff combines with -files, -mutate and -sites, and -dir may be below the root.
func TestADiffCombinesWithFilesMutateAndASubdirectory(t *testing.T) {
	work := t.TempDir()
	gitIn(t, work, "init", "-b", "main")
	writeAll(t, work, map[string]string{"pkg/g.go": guardedTwo, "pkg/h.go": guardedOne})
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "base")
	writeAll(t, work, map[string]string{
		"pkg/g.go": strings.Replace(guardedTwo, "n > 100", "n > 99", 1),
		"pkg/h.go": strings.Replace(guardedOne, "n < 0", "n < 1", 1),
	})
	gitIn(t, work, "commit", "-am", "edit both files")
	dir := filepath.Join(work, "pkg")

	code, out, errOut := runOut("-dir", dir, "-diff", "HEAD~1", "-files", "g.go", "-tally")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	mustContain(t, "-files", out, ", 1 of 2 refusals", "    1 of     2  g.go")
	if strings.Contains(out, "h.go") {
		t.Errorf("-files g.go listed h.go:\n%s", out)
	}

	code, out, errOut = runOut("-dir", dir, "-diff", "HEAD~1", "-mutate", "boundary", "-tally")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	// Boundary sites are the comparisons: three of them, two on edited lines.
	mustContain(t, "-mutate boundary", out, ", 2 of 3 comparisons in the swept files")

	code, out, errOut = runOut("-dir", dir, "-diff", "HEAD~1", "-sites", "all", "-tally")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	mustContain(t, "-sites all", out, "refusals in the swept files")
}

func TestHelpDocumentsEveryExitCodeAndFailfast(t *testing.T) {
	_, _, errOut := runOut("-h")
	mustContain(t, "--help", errOut, "-diff", "exit codes:", "  0  ", "  1  ", "  2  ", "  3  ", "  4  ", "  5  ", "-failfast", "NOT JUDGED")
}

func TestHunkTouchesASpanOnlyFromInside(t *testing.T) {
	for _, tc := range []struct {
		h        hunk
		from, to int
		want     bool
	}{
		{hunk{5, 1}, 5, 8, true},  // the first line
		{hunk{8, 1}, 5, 8, true},  // the last line
		{hunk{4, 1}, 5, 8, false}, // just before
		{hunk{9, 1}, 5, 8, false}, // just after
		{hunk{3, 4}, 5, 8, true},  // overlaps the start
		{hunk{8, 4}, 5, 8, true},  // overlaps the end
		{hunk{3, 2}, 5, 8, false}, // ends just before
		{hunk{4, 0}, 5, 8, false}, // removed just before the span
		{hunk{5, 0}, 5, 8, true},  // removed after its first line
		{hunk{7, 0}, 5, 8, true},  // removed before its last line
		{hunk{8, 0}, 5, 8, false}, // removed just after its last line
	} {
		if got := tc.h.touches(tc.from, tc.to); got != tc.want {
			t.Errorf("%+v touches %d..%d = %v, want %v", tc.h, tc.from, tc.to, got, tc.want)
		}
	}
}

func TestScopeLineAndShortShas(t *testing.T) {
	// A nil scope that panicked would read as a red suite whatever it printed:
	// recover, so the verdict is the assertion's and not the crash's.
	nilLine := func() (got string) {
		defer func() {
			if r := recover(); r != nil {
				got = "a crash on a nil scope"
			}
		}()
		return (*diffScope)(nil).line("refusals")
	}
	if got := nilLine(); got != "scope: whole files" {
		t.Errorf("no scope reads %q", got)
	}
	s := &diffScope{base: "0123456789abcdef", head: "short", kept: 1, total: 4}
	if got, want := s.line("refusals"), "scope: diff 0123456789ab..short, 1 of 4 refusals in the swept files"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := sha12("0123456789ab"); got != "0123456789ab" {
		t.Errorf("a 12-character id was cut: %q", got)
	}
	if g := (guard{line: 4}); g.last() != 4 {
		t.Error("a guard with no end spans its line")
	}
	if g := (guard{line: 4, end: 6}); g.last() != 6 {
		t.Error("a guard spans to its end")
	}
}
