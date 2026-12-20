package exitset

import (
	"fmt"
	"strings"
	"testing"
)

// The lines `go test -exec RUNNER` prints when RUNNER fails. cmd/go prints the
// error itself, then the package's FAIL line (cmd/go/internal/test/test.go, in
// runTestActor: the `fmt.Fprintf(cmd.Stdout, "%s\n", err)` when the error is not an
// *exec.ExitError, not Exited(), or the test printed nothing; then
// `fmt.Fprintf(cmd.Stdout, "%sFAIL\t%s\t%s\n", ...)`). The text samples are the
// captured output of go1.27.5; the -json ones are the same run under -json.
const (
	lost75Text = "exit status 75\nFAIL\texample.invalid/toy/pkg\t0.132s\nFAIL\n"
	lost75JSON = `{"Time":"2026-12-20T02:12:46.613652+01:00","Action":"start","Package":"example.invalid/toy/pkg"}` + "\n" +
		`{"Time":"2026-12-20T02:12:46.66609+01:00","Action":"output","Package":"example.invalid/toy/pkg","Output":"exit status 75\n"}` + "\n" +
		`{"Time":"2026-12-20T02:12:46.666149+01:00","Action":"output","Package":"example.invalid/toy/pkg","Output":"FAIL\texample.invalid/toy/pkg\t0.051s\n","OutputType":"frame"}` + "\n" +
		`{"Time":"2026-12-20T02:12:46.666167+01:00","Action":"fail","Package":"example.invalid/toy/pkg","Elapsed":0.053}` + "\n"
	noExecText = "fork/exec /work/noexec.sh: permission denied\nFAIL\texample.invalid/toy/pkg\t0.001s\nFAIL\n"
	noExecJSON = `{"Time":"2026-12-20T02:12:40.799+01:00","Action":"start","Package":"example.invalid/toy/pkg"}` + "\n" +
		`{"Time":"2026-12-20T02:12:40.803+01:00","Action":"output","Package":"example.invalid/toy/pkg","Output":"fork/exec /work/noexec.sh: permission denied\n"}` + "\n" +
		`{"Time":"2026-12-20T02:12:40.803+01:00","Action":"output","Package":"example.invalid/toy/pkg","Output":"FAIL\texample.invalid/toy/pkg\t0.003s\n","OutputType":"frame"}` + "\n" +
		`{"Time":"2026-12-20T02:12:40.803+01:00","Action":"fail","Package":"example.invalid/toy/pkg","Elapsed":0.004}` + "\n"
)

// runnerSet is the default: -unread-exit 64-78, -caught-exit 1.
func runnerSet(t testing.TB) func(int) bool {
	t.Helper()
	caught, err := Parse("", DefaultCaught)
	if err != nil {
		t.Fatal(err)
	}
	unread, err := Parse("", DefaultUnread)
	if err != nil {
		t.Fatal(err)
	}
	return func(n int) bool { return RunnerStatus(n, caught, unread) }
}

func TestRunnerStatus(t *testing.T) {
	set := func(s string) Set {
		v, err := Parse(s, "1")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, tt := range []struct {
		n              int
		caught, unread string
		want           bool
	}{
		{75, "1", "64-78", true},
		{64, "1", "64-78", true},
		{78, "1", "64-78", true},
		{1, "1", "64-78", false},
		{2, "1", "64-78", false},   // a flag error of the test binary: a verdict
		{100, "1", "64-78", false}, // neither listed nor suspect
		{126, "1", "64-78", true},  // suspect: a shell's cannot-execute
		{130, "1", "64-78", true},
		{130, "1,130", "64-78", false}, // named a test failure
		{99, "1", "99", true},          // in the set given
		{75, "1", "71-74", true},       // suspect, and no -caught-exit names it
		{75, "1,75", "71-74", false},   // named a test failure, and not in the unread set
		{65, "1", "70-77", true},       // suspect (64-78)
	} {
		if got := RunnerStatus(tt.n, set(tt.caught), set(tt.unread)); got != tt.want {
			t.Errorf("RunnerStatus(%d, caught %s, unread %s) = %v, want %v", tt.n, tt.caught, tt.unread, got, tt.want)
		}
	}
}

// samples is every output the rule is about, with what must be read from it.
var samples = []struct {
	name   string
	out    string
	shows  bool   // ShowsFailure: is there evidence of a failure of the code
	runner string // RunnerFailure
}{
	{"runner exit 75, text", lost75Text, false, "exit status 75"},
	{"runner exit 75, json", lost75JSON, false, "exit status 75"},
	{"runner exit 75, CRLF", strings.ReplaceAll(lost75Text, "\n", "\r\n"), false, "exit status 75"},
	{"runner exit 75, json CRLF", strings.ReplaceAll(lost75JSON, "\n", "\r\n"), false, "exit status 75"},
	{"runner exit 75, last lines, no final newline", "exit status 75\nFAIL\texample.invalid/toy/pkg\t0.132s", false, "exit status 75"},
	{"runner exit 64", "exit status 64\nFAIL\tx\t0.1s\n", false, "exit status 64"},
	{"runner exit 78", "exit status 78\nFAIL\tx\t0.1s\n", false, "exit status 78"},
	{"runner exit 126 (suspect)", "exit status 126\nFAIL\tx\t0.1s\n", false, "exit status 126"},
	{"runner exit 255 (suspect)", "exit status 255\nFAIL\tx\t0.1s\n", false, "exit status 255"},
	{"start error, text", noExecText, false, "fork/exec /work/noexec.sh: permission denied"},
	{"start error, json", noExecJSON, false, "fork/exec /work/noexec.sh: permission denied"},
	{"start error, CRLF", strings.ReplaceAll(noExecText, "\n", "\r\n"), false, "fork/exec /work/noexec.sh: permission denied"},
	{"start error, no such file", "fork/exec /work/gone.sh: no such file or directory\nFAIL\tx\t0.1s\nFAIL\n", false, "fork/exec /work/gone.sh: no such file or directory"},
	{"start error, exec format", "fork/exec /work/r: exec format error\nFAIL\tx\t0.1s\nFAIL\n", false, "fork/exec /work/r: exec format error"},

	// What stays a verdict.
	{"ordinary status 1", "exit status 1\nFAIL\tx\t0.1s\nFAIL\n", true, ""},
	{"ordinary status 1, json", `{"Action":"output","Package":"x","Output":"exit status 1\n"}` + "\n" +
		`{"Action":"output","Package":"x","Output":"FAIL\tx\t0.1s\n"}` + "\n", true, ""},
	{"status 2 (a flag error of the binary)", "exit status 2\nFAIL\tx\t0.1s\nFAIL\n", true, ""},
	{"status 100, neither listed nor suspect", "exit status 100\nFAIL\tx\t0.1s\nFAIL\n", true, ""},
	{"no line before the FAIL line", "FAIL\tx\t0.1s\nFAIL\n", true, ""},
	{"a blank line between", "exit status 75\n\nFAIL\tx\t0.1s\nFAIL\n", true, ""},
	{"another line between", "exit status 75\nnote\nFAIL\tx\t0.1s\nFAIL\n", true, ""},
	{"text that only ends like a status", "the exit status 75\nFAIL\tx\t0.1s\nFAIL\n", true, ""},
	{"a printed failed test beside the runner failure", "--- FAIL: TestA (0.00s)\n    a_test.go:3: no\nexit status 75\nFAIL\tx\t0.1s\nFAIL\n", true, "exit status 75"},
	{"a panic beside the runner failure", "panic: boom\n\ngoroutine 1 [running]:\nexit status 75\nFAIL\tx\t0.1s\nFAIL\n", true, "exit status 75"},
	{"another package failed ordinarily",
		"exit status 75\nFAIL\ta\t0.1s\nexit status 1\nFAIL\tb\t0.2s\nFAIL\n", true, "exit status 75"},
	{"another package failed ordinarily, first",
		"exit status 1\nFAIL\tb\t0.2s\nexit status 75\nFAIL\ta\t0.1s\nFAIL\n", true, "exit status 75"},
	{"another package failed with no status line",
		"exit status 75\nFAIL\ta\t0.1s\nFAIL\tb\t0.2s\nFAIL\n", true, "exit status 75"},
	{"two packages, both the runner's",
		"exit status 75\nFAIL\ta\t0.1s\nexit status 69\nFAIL\tb\t0.2s\nFAIL\n", false, "exit status 69"},
	{"a runner failure is not a build failure", "exit status 75\nFAIL\tx [build failed]\nFAIL\n", false, ""},
}

func TestRunnerFailureBeforeAPackageFailLine(t *testing.T) {
	is := runnerSet(t)
	for _, tt := range samples {
		t.Run(tt.name, func(t *testing.T) {
			if got := ShowsFailureWith([]byte(tt.out), is); got != tt.shows {
				t.Errorf("ShowsFailureWith = %v, want %v\n%q", got, tt.shows, tt.out)
			}
			if got := RunnerFailureIn([]byte(tt.out), is); got != tt.runner {
				t.Errorf("RunnerFailureIn = %q, want %q\n%q", got, tt.runner, tt.out)
			}
		})
	}
}

// Without a set that says which statuses are the runner's, only the start error is.
func TestWithoutASetOnlyAStartErrorIsTheRunners(t *testing.T) {
	if !ShowsFailure([]byte(lost75Text)) {
		t.Error("`exit status 75` with no set must stay what it always was: a package FAIL line")
	}
	if ShowsFailure([]byte(noExecText)) {
		t.Error("a fork/exec start error is the runner's whatever the set")
	}
}

// The set in force decides: a status the caller names a test failure is a verdict.
func TestTheSetInForceDecidesWhichStatusIsTheRunners(t *testing.T) {
	caught, _ := Parse("1,75", "1")
	unread, _ := Parse("71-74", "64-78")
	is := func(n int) bool { return RunnerStatus(n, caught, unread) }
	if !ShowsFailureWith([]byte(lost75Text), is) {
		t.Error("75 named in -caught-exit and not in -unread-exit is a test's status")
	}
	unread, _ = Parse("71-77", "64-78")
	if ShowsFailureWith([]byte(lost75Text), is) {
		t.Error("75 in -unread-exit is the runner's even when -caught-exit names it")
	}
}

// ⛔ The streamed verdict and the whole buffer's agree, at every split position, in
// two chunks and in single bytes, with the chunk-by-chunk carry in between.
func TestAStreamedRunnerFailureReadsAsTheWholeBufferDoes(t *testing.T) {
	is := runnerSet(t)
	for _, tt := range samples {
		t.Run(tt.name, func(t *testing.T) {
			check := func(c *Capped, how string) {
				t.Helper()
				if got := c.ShowsFailure(); got != tt.shows {
					t.Fatalf("%s: streamed ShowsFailure = %v, want %v", how, got, tt.shows)
				}
				if got := c.RunnerFailure(); got != tt.runner {
					t.Fatalf("%s: streamed RunnerFailure = %q, want %q", how, got, tt.runner)
				}
			}
			for cut := 0; cut <= len(tt.out); cut++ {
				c := &Capped{Head: 16, Tail: 16, Runner: is}
				c.Write([]byte(tt.out[:cut]))
				c.Write([]byte(tt.out[cut:]))
				check(c, fmt.Sprintf("split at %d", cut))
			}
			c := &Capped{Head: 16, Tail: 16, Runner: is}
			for i := range len(tt.out) {
				c.Write([]byte{tt.out[i]})
			}
			check(c, "byte by byte")
		})
	}
}

// Three chunks, the two cuts inside the pair.
func TestARunnerFailureCutTwiceIsStillRead(t *testing.T) {
	is := runnerSet(t)
	out := lost75Text
	for i := 0; i <= len(out); i++ {
		for j := i; j <= len(out); j += 3 {
			c := &Capped{Head: 8, Tail: 8, Runner: is}
			c.Write([]byte(out[:i]))
			c.Write([]byte(out[i:j]))
			c.Write([]byte(out[j:]))
			if c.ShowsFailure() || c.RunnerFailure() != "exit status 75" {
				t.Fatalf("cuts %d,%d: shows %v, runner %q", i, j, c.ShowsFailure(), c.RunnerFailure())
			}
		}
	}
}

// A FAIL line that arrives with the previous line cut away by the carry bound must
// not be read as an ordinary one: the status line is short, but a long line before
// it must not push it out of the carry.
func TestARunnerFailureAfterALongLineIsStillRead(t *testing.T) {
	is := runnerSet(t)
	for _, n := range []int{10, maxCarry - 3, maxCarry + 10, 3 * maxCarry} {
		c := &Capped{Head: 8, Tail: 8, Runner: is}
		c.Write([]byte(strings.Repeat(".", n) + "\n"))
		c.Write([]byte("exit status 75\n"))
		c.Write([]byte("FAIL\tx\t0.1s\n"))
		if c.ShowsFailure() || c.RunnerFailure() != "exit status 75" {
			t.Errorf("line of %d bytes before: shows %v, runner %q", n, c.ShowsFailure(), c.RunnerFailure())
		}
	}
}

// A package FAIL line read twice (once as the end of a chunk, once inside the carry)
// must not turn into an ordinary one the second time, with the line before it gone.
func TestAFailLineSeenAgainInTheCarryKeepsItsClass(t *testing.T) {
	is := runnerSet(t)
	c := &Capped{Head: 8, Tail: 8, Runner: is}
	c.Write([]byte("exit status 75\nFAIL\tx\t0.1s\n"))
	c.Write([]byte("more\n"))
	c.Write([]byte("lines\n"))
	if c.ShowsFailure() || c.RunnerFailure() != "exit status 75" {
		t.Errorf("shows %v, runner %q", c.ShowsFailure(), c.RunnerFailure())
	}
}

func FuzzRunnerFailureStreamsAsTheWholeDoes(f *testing.F) {
	for _, tt := range samples {
		f.Add([]byte(tt.out), uint16(len(tt.out)/2), uint16(3))
	}
	f.Add([]byte("exit status 75\r\nFAIL\tx\t0.1s\r\n"), uint16(5), uint16(1))
	f.Add([]byte("exit status 75"), uint16(0), uint16(0))
	f.Fuzz(func(t *testing.T, out []byte, cut, step uint16) {
		is := runnerSet(t)
		whole := &seen{}
		whole.feed(out, 0, is)
		c := &Capped{Head: 32, Tail: 32, Runner: is}
		k := int(cut) % (len(out) + 1)
		c.Write(out[:k])
		rest := out[k:]
		for len(rest) > 0 {
			n := int(step)%7 + 1
			n = min(n, len(rest))
			c.Write(rest[:n])
			rest = rest[n:]
		}
		// Only the lines this feature adds are compared: the streamed state reads the
		// same package FAIL lines, with the same class, as the whole buffer.
		if c.seen.pkgFail != whole.pkgFail || c.seen.runner != whole.runner {
			t.Fatalf("streamed (ordinary %v, runner %q) != whole (ordinary %v, runner %q) for %q",
				c.seen.pkgFail, c.seen.runner, whole.pkgFail, whole.runner, out)
		}
	})
}
