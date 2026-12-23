package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Mutate#103, fourth review: the units behind the behaviour tests of
// pushreview4_test.go.

func TestDropRedirectionsRemovesTheShellsWords(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"origin HEAD", "origin HEAD"},
		{"origin HEAD </dev/null", "origin HEAD"},
		{"origin HEAD 2>&1", "origin HEAD"},
		{"origin HEAD >out.log", "origin HEAD"},
		{"origin HEAD > out.log", "origin HEAD"},
		{"origin HEAD >> out.log", "origin HEAD"},
		{"origin HEAD < in.txt x", "origin HEAD x"},
		{"origin HEAD 2> err.log", "origin HEAD"},
		{"origin HEAD &> all.log", "origin HEAD"},
		{"origin HEAD &>>all.log", "origin HEAD"},
		{"origin HEAD >&2", "origin HEAD"},
		{"origin HEAD <&0", "origin HEAD"},
		{"origin HEAD <<EOF", "origin HEAD"},
		{"origin HEAD 1>&2 x", "origin HEAD x"},
		{"origin a>b", "origin a>b"}, // not an operator at the start of the word
	} {
		got := dropRedirections(strings.Fields(c.in))
		if strings.Join(got, " ") != c.want {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
	}
}

func TestRefMoverSeesTheGitCommandsThatMoveARef(t *testing.T) {
	for _, c := range []struct {
		cmd  string
		want bool
	}{
		{"git tag -f v0 C", true},
		{"git tag v1", true},
		{"git tag -d x", true},
		{"git branch -f x C", true},
		{"git -C d fetch", true},
		{"git -c a=b update-ref refs/heads/x C", true},
		{"git symbolic-ref HEAD refs/heads/x", true},
		{"git replace a b", true},
		{"/usr/bin/git fetch", true},
		{"git --no-pager fetch", true},
		{"git branch --show-current", false},
		{"git tag -l", false},
		{"git tag", false},
		{"git branch", false},
		{"git status", false},
		{"git -C", false},
		{"ls tag", false},
		{"ls fetch", false},
		{"echo git fetch", false},
		{"", false},
	} {
		if got := refMover(strings.Fields(c.cmd)); got != c.want {
			t.Errorf("%q: %v, want %v", c.cmd, got, c.want)
		}
	}
}

func TestPushesInFlagsARefMovedEarlierInTheLine(t *testing.T) {
	for _, c := range []struct {
		cmd  string
		want []bool
	}{
		{"git tag -f v0 C && gitpush origin v0", []bool{true}},
		{"git status && gitpush", []bool{false}},
		{"gitpush a && git fetch && gitpush b", []bool{false, true}},
		{"gitpush a && git tag x y && gitpush b && gitpush c", []bool{false, true, true}},
	} {
		var got []bool
		for _, p := range pushesIn(c.cmd, "/d") {
			got = append(got, p.refsMoved)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: %v, want %v", c.cmd, got, c.want)
		}
	}
}

// A push naming no refspec sends what git's configuration says: every ref is
// logged. A ref moved earlier in the line makes the push blind.
func TestRecordPushWithNoRefspecLogsEveryRefAndAMovedRefIsBlind(t *testing.T) {
	work := sweptNewAs(t, caught)
	common := logBegunLongAgo(t, work)
	gitIn(t, work, "tag", "v0")
	old := strings.TrimSpace(gitIn(t, work, "rev-parse", "v0"))
	commitNew(t, work, newUnguarded, "--amend")
	if err := recordPush(work, []string{"origin"}, false); err != nil {
		t.Fatal(err)
	}
	since, tips, err := readPushLog(common)
	if err != nil || since != 1 || !slices.Contains(tips, old) {
		t.Errorf("no refspec: since %d tips %q err %v, want since 1 and %s", since, tips, err, old)
	}
	if err := recordPush(work, []string{"origin", "feature"}, true); err != nil {
		t.Fatal(err)
	}
	if since, _, err = readPushLog(common); err != nil || since <= 1 {
		t.Errorf("a ref moved earlier in the line: since %d err %v", since, err)
	}
}

func TestAppendPushLogSaysItCouldNotBeginTheLog(t *testing.T) {
	err := appendPushLog(filepath.Join(t.TempDir(), "missing"), nil, false)
	if err == nil || !strings.Contains(err.Error(), "begin the push log") || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a directory that is not there: %v", err)
	}
}

// Which error comes back is the assertion: the write of the start line fails, and
// the link is never tried.
func TestBeginPushLogReturnsTheWriteThatFailed(t *testing.T) {
	err := beginPushLog(filepath.Join(t.TempDir(), "missing"))
	var pe *fs.PathError
	if !errors.As(err, &pe) || pe.Op != "open" {
		t.Errorf("a directory that is not there: %v", err)
	}
}

func TestAppendPushLogSaysItCouldNotOpenTheLog(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(pushLogAt(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	err := appendPushLog(dir, nil, false)
	if err == nil || !strings.Contains(err.Error(), "open the push log") {
		t.Errorf("a log that is a directory: %v", err)
	}
}

func TestBeginPushLogLeavesALogThatIsThere(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(pushLogAt(dir), []byte("since 7\ntip "+strings.Repeat("a", 40)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := beginPushLog(dir); err != nil {
		t.Fatal(err)
	}
	since, tips, err := readPushLog(dir)
	if err != nil || since != 7 || len(tips) != 1 {
		t.Errorf("the log was changed: since %d tips %q err %v", since, tips, err)
	}
	if names, _ := filepath.Glob(filepath.Join(dir, "mutsweep-pushes-*")); len(names) != 0 {
		t.Errorf("temporary files left: %q", names)
	}
}
