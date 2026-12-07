package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestHelperExits is not a test: it is the fake test command the tests below run.
// It prints $MUTATE_SAY and exits with $MUTATE_EXIT, the shape of a `go test` that
// failed (1), of a remote runner that could not run it (71-77) and of anything else.
func TestHelperExits(t *testing.T) {
	code := os.Getenv("MUTATE_EXIT")
	if code == "" {
		t.Skip("not a test: the subprocess for the exit-status tests")
	}
	fmt.Println(os.Getenv("MUTATE_SAY"))
	n, _ := strconv.Atoi(code)
	os.Exit(n)
}

// runWithStatus runs mutate over a fake command that exits with status.
func runWithStatus(t *testing.T, status int, extra ...string) (int, string, string, string) {
	t.Helper()
	const body = "package x\n\nconst A = 1\n"
	dir := t.TempDir()
	p := write(t, dir, "x.go", body)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MUTATE_EXIT", strconv.Itoa(status))
	t.Setenv("MUTATE_SAY", "dial tcp: host unreachable")
	args := append(append([]string{"-file", p, "-from", "A = 1", "-to", "A = 2"}, extra...),
		"--", self, "-test.run", "TestHelperExits")
	code, out, errb := runMutate(t, args...)
	if b, _ := os.ReadFile(p); string(b) != body {
		t.Errorf("the file was not restored: %q", b)
	}
	return code, out, errb, p
}

// A non-zero status is CAUGHT only when it is one the caller names as a test
// failure (default 1); a remote runner's 64-78, and anything unknown, is UNREAD.
func TestTheExitStatusOfTheCommandDecidesWhatTheMutantIs(t *testing.T) {
	for _, tt := range []struct {
		status int
		want   int
		said   string
	}{
		{0, 1, "SURVIVED"},
		{1, 0, "caught"},
		{2, 5, "UNREAD"},
		{64, 5, "UNREAD"},
		{72, 5, "UNREAD"},
		{78, 5, "UNREAD"},
		{99, 5, "UNREAD"},
		{137, 5, "UNREAD"},
	} {
		t.Run(strconv.Itoa(tt.status), func(t *testing.T) {
			code, out, errb, _ := runWithStatus(t, tt.status)
			if code != tt.want || !strings.Contains(out+errb, tt.said) {
				t.Fatalf("status %d: exit %d, want %d (%q); stdout %q stderr %q", tt.status, code, tt.want, tt.said, out, errb)
			}
			if tt.want == 5 && (!strings.Contains(errb, "status "+strconv.Itoa(tt.status)) ||
				!strings.Contains(errb, "host unreachable")) {
				t.Errorf("the UNREAD line does not say the status and what the command printed: %q", errb)
			}
		})
	}
}

// A command that cannot be started, or is killed, has no status at all: unread.
func TestACommandThatNeverRanIsUnreadToo(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("mutate panicked on a command that could not be started: %v", r)
		}
	}()
	dir := t.TempDir()
	p := write(t, dir, "x.go", "package x\n\nconst A = 1\n")
	code, _, errb := runMutate(t, "-file", p, "-from", "A = 1", "-to", "A = 2", "--", "/nonexistent/command")
	if code != 5 || !strings.Contains(errb, "UNREAD") || !strings.Contains(errb, "could not be started") {
		t.Errorf("exit %d: %q", code, errb)
	}
}

// -unread-exit EXTENDS the set, -caught-exit moves what counts as a test failure.
func TestTheListsCanBeChanged(t *testing.T) {
	if code, _, errb, _ := runWithStatus(t, 99, "-unread-exit", "99"); code != 5 {
		t.Errorf("99 listed as unread: exit %d: %q", code, errb)
	}
	if code, _, errb, _ := runWithStatus(t, 99, "-caught-exit", "1,99"); code != 0 {
		t.Errorf("99 listed as a failure: exit %d: %q", code, errb)
	}
	// Narrowing the unread set puts 72 back among the unknown statuses: still unread.
	if code, _, errb, _ := runWithStatus(t, 72, "-unread-exit", "64"); code != 5 {
		t.Errorf("72 with a narrowed set: exit %d: %q", code, errb)
	}
	// The unread set wins, in mutate as in the sweep, only when the sets do not overlap.
	if code, _, errb, _ := runWithStatus(t, 72, "-caught-exit", "1,72"); code != 2 ||
		!strings.Contains(errb, "both") {
		t.Errorf("an overlap: exit %d: %q", code, errb)
	}
	if code, _, errb, _ := runWithStatus(t, 1, "-unread-exit", "x"); code != 2 || !strings.Contains(errb, "not an exit status") {
		t.Errorf("a malformed list: exit %d: %q", code, errb)
	}
}

// -expect-pass reads the same way: an unread status is not "the suite failed".
func TestExpectPassDoesNotReadAnUnreadStatusAsAFailure(t *testing.T) {
	if code, _, errb, _ := runWithStatus(t, 72, "-expect-pass"); code != 5 {
		t.Errorf("exit %d: %q", code, errb)
	}
}

func TestDescribeExit(t *testing.T) {
	// A panic here is the guard gone, so it is reported as the assertion it is.
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("describeExit of an error that is not an ExitError panicked: %v", r)
		}
	}()
	if got := describeExit(fmt.Errorf("could not start")); !strings.Contains(got, "could not be started") ||
		!strings.Contains(got, "could not start") {
		t.Errorf("describeExit = %q", got)
	}
	if got := lastLines("a\nb\nc\n", 2); got != "b\nc" {
		t.Errorf("lastLines = %q", got)
	}
	if got := lastLines("a\n", 5); got != "a" {
		t.Errorf("lastLines = %q", got)
	}
}
