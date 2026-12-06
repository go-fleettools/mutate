package exitset

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Status 1 is not proof that a test failed.
//
// ⛔ The go command collapses statuses. `go run ./wrapper` exits 1 when its child
// exits 75 (it prints `exit status 75` and exits 1), and `go test` exits 1 when
// the test binary is ended by SIGKILL (an OOM killer on a loaded machine: it
// prints `signal: killed`). Read by status alone, both are a failed test, and a
// runner that could not run anything certifies every mutant.
//
// So, for the `go` command only, the output is read for what the status cannot
// say: `go test` must show a failed test or a panic before status 1 is a failure,
// and `go run` states its child's own status, which is the one classified.

// Sub returns the go subcommand of cmd ("test", "run"), or "" when cmd is not
// the go command.
//
// ⛔ It fails CLOSED. The go command is looked for at ANY position, so a wrapper in
// front of it (`env go test`, `nice`, `time`) is still read, and go's global flag
// `-C dir` is skipped to reach the subcommand. A versioned `go1.27.4` is the go
// command; `gotest` is `go test` under another name.
func Sub(cmd []string) string {
	for i, a := range cmd {
		// ⛔ `GOPATH=$HOME/go` is an assignment, not the go command: its base name
		// is "go" and it hid the real one behind it.
		if assignment.MatchString(a) {
			continue
		}
		kind := isGoCommand(a)
		if kind == 2 {
			return "test"
		}
		if kind == 0 {
			continue
		}
		for j := i + 1; j < len(cmd); j++ {
			switch s := cmd[j]; {
			case s == "-C":
				j++ // its directory
			case strings.HasPrefix(s, "-"):
				// another leading flag
			case goSubcommands[s]:
				return s
			}
			// ⛔ Any other word is not a go subcommand: `/go` was a path given to a
			// wrapper (`docker run -v /src:/go golang:1.27 go test`), and the real go
			// command is further on. The scan goes on, and the outer loop reaches it.
		}
	}
	return ""
}

// goSubcommands are the commands of `go help`, the words that can follow a go
// command and its flags.
var goSubcommands = map[string]bool{
	"bug": true, "build": true, "clean": true, "doc": true, "env": true, "fix": true,
	"fmt": true, "generate": true, "get": true, "install": true, "list": true,
	"mod": true, "work": true, "run": true, "telemetry": true, "test": true,
	"tool": true, "version": true, "vet": true,
}

var assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// isGoCommand is 1 for go and a versioned go, 2 for gotest, 0 for anything else.
func isGoCommand(w string) int {
	// Case-insensitive, whatever the platform: GO.EXE on Windows, and a false match
	// only asks for evidence.
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(w)), ".exe")
	switch {
	case base == "gotest":
		return 2
	case base == "go", base == "gotip", goVersioned.MatchString(base):
		return 1
	}
	return 0
}

// go1.27, go1.27.4, go1.28rc1, go1.28beta2.
var goVersioned = regexp.MustCompile(`^go1\.[0-9]+(\.[0-9]+)?((rc|beta)[0-9]+)?$`)

// Capped is a writer that keeps the first Head and the last Tail bytes written to
// it and counts the rest, so a suite that floods its output cannot take the
// process down. It is for exec's Stdout and Stderr, which share one writer.
type Capped struct {
	Head, Tail int
	head, tail []byte
	skipped    int
}

// Write implements io.Writer; it never fails.
func (c *Capped) Write(p []byte) (int, error) {
	n := len(p)
	if room := c.Head - len(c.head); room > 0 {
		k := min(room, len(p))
		c.head = append(c.head, p[:k]...)
		p = p[k:]
	}
	c.tail = append(c.tail, p...)
	if over := len(c.tail) - c.Tail; over > 0 {
		c.skipped += over
		c.tail = append(c.tail[:0], c.tail[over:]...)
	}
	return n, nil
}

// Bytes returns the head, a marker naming how many bytes were dropped, and the tail.
func (c *Capped) Bytes() []byte {
	out := append([]byte(nil), c.head...)
	if c.skipped > 0 {
		out = append(out, "\n[... "+strconv.Itoa(c.skipped)+" bytes of output dropped ...] "...)
		// ⛔ No newline after the marker: the tail starts mid-line, a fragment of
		// a line cut in the middle, and at column 0 it could read as `panic: ` or
		// `--- FAIL: `.
	}
	return append(out, c.tail...)
}

var (
	// A failed test: `--- FAIL:` of a test or subtest, or its -json event. A
	// package-level `FAIL` line is NOT evidence: a killed test binary prints it.
	failedTest = regexp.MustCompile(`(?m)^\s*--- FAIL: |"Action":"fail","Package":"[^"]*","Test":`)
	// The printed `--- FAIL:` line, in text or in a -json output event.
	failedOutput = regexp.MustCompile(`(?m)^\s*--- FAIL: |"Output":"\s*--- FAIL: `)
	// A panic, at column 0 as the runtime prints it, or inside a -json event.
	panicLine = regexp.MustCompile(`(?m)^panic: |"Output":"panic: `)
	// A runtime crash that is not a panic: `fatal error: stack overflow` (a deleted
	// base case), concurrent map writes, all goroutines asleep, out of memory.
	fatalLine = regexp.MustCompile(`(?m)^fatal error: |"Output":"fatal error: `)
	// The package verdict `FAIL<TAB>pkg<TAB>0.123s`, plain or inside a -json
	// event. It has a duration: `FAIL pkg [build failed]` and `[setup failed]` do
	// not, so a package that never ran a test is not matched.
	pkgFail = regexp.MustCompile(`(?m)(?:^|"Output":")FAIL(?:\t|\\t)\S+(?:\t|\\t)[0-9.]+s`)
	// The line go prints when the test binary was ended by a signal (SIGKILL).
	//
	// ⛔ Unanchored: a test that printed a partial line first (`fmt.Print("...")`)
	// puts the text after it on the same line. Matching more only withdraws
	// evidence, so a false match fails closed. SIGQUIT is go test's own kill of a
	// binary that outlives its -timeout, and a CI cancel; it prints `SIGQUIT: quit`
	// and goes on to `FAIL pkg`, with no `signal:` line.
	signalLine = regexp.MustCompile(`signal: [a-z]|SIGQUIT: |\*\*\* Test killed`)
	// ⛔ Unanchored, for the same reason, in text and in -json.
	timedOut = regexp.MustCompile(`panic: test timed out after `)
	// The marker Capped.Bytes leaves where it dropped output. A forged one only
	// withdraws evidence.
	droppedMarker = regexp.MustCompile(`(?m)^\[\.\.\. [0-9]+ bytes of output dropped \.\.\.\]`)
	// go run's report of its child.
	childStatus = regexp.MustCompile(`(?m)^exit status (\d+)\s*$`)
)

// ShowsFailure says whether the output of `go test` shows a failure of the code
// under test -- the positive evidence that status 1 was a verdict about it: a
// failed test, a panic, a runtime `fatal error:`, or a package FAIL line that ran
// (code that calls log.Fatal or os.Exit(1) prints only that) with no `signal:`
// line, because a killed test binary prints the same FAIL line.
func ShowsFailure(out []byte) bool {
	// ⛔ `go test -timeout` expiring is a slow suite, not a held guard: it prints a
	// panic, and a slow machine would read as a mutant killed. It is no evidence.
	//
	// ⛔ But a test that FAILED before the timeout is a verdict: the mutant broke an
	// assertion and hung another test, and reading it UNREAD would repeat on every run
	// (no record is ever filed). The text `--- FAIL:` is the proof, not a -json fail
	// event, which test2json also emits for a test that was running when the binary died.
	if failedOutput.Match(out) {
		return true
	}
	if timedOut.Match(out) {
		return false
	}
	if failedTest.Match(out) || panicLine.Match(out) || fatalLine.Match(out) {
		return true
	}
	// ⛔ This rule rests on lines being ABSENT (`signal:`, the timeout panic), and
	// a capped stream dropped its middle: the `panic: test timed out` line sits
	// before a goroutine dump that can exceed the tail. On a truncated stream only
	// positive evidence counts.
	return pkgFail.Match(out) && !signalLine.Match(out) && !droppedMarker.Match(out)
}

// EndedBySignal says whether the output shows the test binary was ended by a
// signal or a -timeout expiry rather than failing on its own: such a run says
// nothing about the code, whatever else (a `[build failed]` line) it printed.
func EndedBySignal(out []byte) bool {
	return (signalLine.Match(out) || timedOut.Match(out)) && !failedTest.Match(out)
}

// ChildStatus reads the status `go run` reports for its child, the last `exit
// status N` line of the output. ok is false when it printed none.
func ChildStatus(out []byte) (code int, ok bool) {
	var last []byte // empty when there is no such line, which Atoi refuses
	for _, m := range childStatus.FindAllSubmatch(out, -1) {
		last = m[1]
	}
	n, err := strconv.Atoi(string(last))
	if err != nil {
		return 0, false
	}
	return n, true
}

// Suspect reports whether a runner uses status n for something other than a failed
// test: sysexits 64-78 (a runner's usage, host or temporary failures), and 126 and
// above (a shell's "cannot execute" and "not found", and 128+signal).
func Suspect(n int) bool { return (n >= 64 && n <= 78) || n >= 126 }
