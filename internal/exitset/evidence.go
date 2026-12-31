package exitset

import (
	"bytes"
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
	var sawTest, sawRun bool
	for i, a := range cmd {
		// ⛔ `GOPATH=$HOME/go` is an assignment, not the go command: its base name
		// is "go" and it hid the real one behind it.
		if assignment.MatchString(a) {
			continue
		}
		kind := isGoCommand(a)
		if kind == 2 {
			sawTest = true
			continue
		}
		if kind == 0 {
			continue
		}
		// ⛔ Each go-like word answers for itself, by the first word that is not a
		// flag after it, and NO word answers for a later one: `/go` in
		// `docker run -v /src:/go IMG env CGO_ENABLED=0 go test` is followed by
		// `env`, and `--name build` and `-u go env` put a subcommand-named word
		// before the real command. A word that is no subcommand (`golang:1.27`)
		// says nothing, and the real go command is further on.
	scan:
		for j := i + 1; j < len(cmd); j++ {
			switch s := cmd[j]; {
			case s == "-C":
				j++ // its directory
			case strings.HasPrefix(s, "-"):
				// another leading flag
			case s == "test":
				sawTest = true
				break scan
			case s == "run":
				sawRun = true
				break scan
			case goSubcommands[s]:
				break scan
			default:
				// Not a subcommand: a flag's value (`-test.run X`) or a wrapper's
				// word. `test` or `run` further on still counts, and `test` wins:
				// only a later word, never an earlier one, can be the real command.
				for _, w := range cmd[j+1:] {
					switch w {
					case "test":
						sawTest = true
					case "run":
						sawRun = true
					}
				}
				break scan
			}
		}
	}
	switch {
	case sawTest:
		return "test"
	case sawRun:
		return "run"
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
//
// ⛔ The evidence is read while the output STREAMS, not from the kept bytes: the
// `--- FAIL:` line of a suite that prints more than the cap sits in the dropped
// middle, and reading only the truncated buffer made every such failure UNREAD on
// every run. ShowsFailure and EndedBySignal answer from what passed through.
type Capped struct {
	Head, Tail int
	// Runner says whether `exit status N`, printed right before a package FAIL
	// line, is the -exec runner's (see RunnerStatus). nil: none is. A `fork/exec`
	// start error before the FAIL line is a runner's whatever Runner says.
	Runner     func(status int) bool
	head, tail []byte
	skipped    int
	seen       seen
	// carry is the last line or two of the stream, the context a match that
	// crosses a chunk boundary needs. It starts at a line start, or with a NUL
	// when the stream was cut mid-line, so a fragment is never read as column 0.
	carry []byte
}

// maxCarry bounds carry: a line longer than this keeps its last maxCarry bytes
// (and a NUL in front), so the end of the line is always read; only a match that
// STARTS more than maxCarry bytes before a write boundary is lost.
const maxCarry = 64 << 10

// seen is what the output has shown so far.
type seen struct {
	failedOutput, failedTest, panic, fatal, timedOut, pkgFail, signal bool
	// runner is what the -exec runner's failure looked like (`exit status 75`, or a
	// `fork/exec` start error) on the line right before a package FAIL line; empty
	// when no package FAIL line had one. Such a FAIL line is not in pkgFail.
	runner string
}

// feed reads b. Only the package FAIL lines that END after from are classified:
// the bytes before it were read by an earlier call (the carry of Capped), and a
// FAIL line seen again without the line that preceded it would read as an ordinary
// one. isRunner says whether `exit status N` is a runner's status; nil says none.
func (s *seen) feed(b []byte, from int, isRunner func(int) bool) {
	s.failedOutput = s.failedOutput || failedOutput.Match(b)
	s.failedTest = s.failedTest || failedTest.Match(b)
	s.panic = s.panic || panicLine.Match(b)
	s.fatal = s.fatal || fatalLine.Match(b)
	s.timedOut = s.timedOut || timedOut.Match(b)
	s.signal = s.signal || signalLine.Match(b)
	for _, m := range pkgFail.FindAllIndex(b, -1) {
		if m[1] <= from {
			continue
		}
		if what := runnerLineBefore(b, m[0], isRunner); what != "" {
			s.runner = what
		} else {
			s.pkgFail = true
		}
	}
}

// runnerLineBefore returns the runner failure printed on the line directly before
// the line that holds the match at i, or "".
//
// ⛔ cmd/go prints it itself (cmd/go/internal/test/test.go, runTestActor, the else
// branch after the run: `fmt.Fprintf(cmd.Stdout, "%s\n", err)` when the error is
// not an *exec.ExitError, not Exited(), or the test printed nothing, then
// `FAIL\t<pkg>\t<time>`). With `-exec lost.sh` exiting 75 that is
// `exit status 75`; with an -exec file that cannot be started it is
// `fork/exec PATH: permission denied`. Both stand for a test binary that never
// reported anything: the FAIL line says nothing about the code.
func runnerLineBefore(b []byte, i int, isRunner func(int) bool) string {
	ls := bytes.LastIndexByte(b[:i], '\n') + 1 // start of the line holding the match
	if ls == 0 {
		return ""
	}
	end := ls - 1 // the '\n' that ends the line before
	line := b[bytes.LastIndexByte(b[:end], '\n')+1 : end]
	line = bytes.TrimSuffix(line, []byte("\r"))
	m := runnerLine.FindSubmatch(line)
	if m == nil {
		return ""
	}
	if len(m[1]) == 0 { // a start error
		return string(m[2])
	}
	n, err := strconv.Atoi(string(m[1]))
	if err != nil || isRunner == nil || !isRunner(n) {
		return ""
	}
	return "exit status " + string(m[1])
}

// RunnerStatus says whether `exit status n`, printed by go test right before a
// package FAIL line, is the -exec runner's and not the test binary's: n is in the
// unread set, or is a status a runner uses for something else than a failed test
// (Suspect) and no -caught-exit names it.
//
// ⚠ A test binary can exit with such a status itself (a TestMain that calls
// os.Exit(75)) and print nothing, which is the only case cmd/go prints `exit
// status N` for. That is read UNREAD as well, the safe direction: an UNREAD answer
// never certifies a guard, and the sweep records it as a survivor to look at.
func RunnerStatus(n int, caught, unread Set) bool {
	return unread[n] || (Suspect(n) && !caught[n])
}

func (s *seen) showsFailure() bool {
	// ⛔ `go test -timeout` expiring is a slow suite, not a held guard: it prints a
	// panic, and a slow machine would read as a mutant killed. It is no evidence.
	//
	// ⛔ But a test that FAILED before the timeout is a verdict: the mutant broke an
	// assertion and hung another test, and reading it UNREAD would repeat on every run
	// (no record is ever filed). The text `--- FAIL:` is the proof, not a -json fail
	// event, which test2json also emits for a test that was running when the binary died.
	if s.failedOutput {
		return true
	}
	if s.timedOut {
		return false
	}
	if s.failedTest || s.panic || s.fatal {
		return true
	}
	return s.pkgFail && !s.signal
}

func (s *seen) endedBySignal() bool { return (s.signal || s.timedOut) && !s.failedTest }

// ShowsFailure is ShowsFailure of the whole stream written, dropped bytes included.
func (c *Capped) ShowsFailure() bool {
	s := c.seen
	s.signal = s.signal || signalAtEnd.Match(c.carry)
	return s.showsFailure()
}

// RunnerFailure returns the -exec runner failure that stood right before a package
// FAIL line (`exit status 75`, `fork/exec PATH: permission denied`), the last one,
// or "" when there was none.
func (c *Capped) RunnerFailure() string { return c.seen.runner }

// EndedBySignal is EndedBySignal of the whole stream written.
func (c *Capped) EndedBySignal() bool {
	s := c.seen
	s.signal = s.signal || signalAtEnd.Match(c.carry)
	return s.endedBySignal()
}

func (c *Capped) scan(p []byte) {
	buf := append(append(make([]byte, 0, len(c.carry)+len(p)), c.carry...), p...)
	c.seen.feed(buf, len(c.carry), c.Runner)
	// New carry: the incomplete last line and the complete line before it.
	last := bytes.LastIndexByte(buf, '\n') + 1 // start of the incomplete line
	prev := 0
	if last > 0 {
		prev = bytes.LastIndexByte(buf[:last-1], '\n') + 1
	}
	if len(buf)-prev <= maxCarry {
		c.carry = append(c.carry[:0], buf[prev:]...)
	} else {
		// ⛔ A line longer than the bound: keep its LAST maxCarry bytes, never less.
		// The kill line (`signal: killed\n`) can be the end of that very line, and
		// its `FAIL pkg` line arrives in the next write; dropping the context
		// there made the streamed verdict "caught" where the whole stream's was
		// not. The NUL in front keeps the fragment from reading as column 0.
		c.carry = append(append(c.carry[:0], 0), buf[max(0, len(buf)-maxCarry):]...)
	}
	// prev == 0 and the first byte is not a line start only when buf began with a
	// NUL sentinel, which stays in front.
}

// Write implements io.Writer; it never fails.
func (c *Capped) Write(p []byte) (int, error) {
	n := len(p)
	c.scan(p)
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

// DroppedOpen and DroppedClose surround the number of bytes Bytes drops: the
// marker is "\n" + DroppedOpen + N + DroppedClose + " ", and a reader of a capped
// output (mutsweep) matches on these, so the two cannot drift apart.
const (
	DroppedOpen  = "[... "
	DroppedClose = " bytes of output dropped ...]"
)

// Bytes returns the head, a marker naming how many bytes were dropped, and the tail.
func (c *Capped) Bytes() []byte {
	out := append([]byte(nil), c.head...)
	if c.skipped > 0 {
		out = append(out, "\n"+DroppedOpen+strconv.Itoa(c.skipped)+DroppedClose+" "...)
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
	// The line go test prints about a failed -exec runner, in text or in a -json
	// event: `exit status N` (1) or a `fork/exec PATH: reason` start error (2).
	runnerLine = regexp.MustCompile(`(?:^|"Output":")(?:exit status ([0-9]+)|(fork/exec [^\n]+?: [^\n]+?))(?:\\n"(?:,"[A-Za-z]+":[^,}]+)*\})?$`)
	// The line go prints when the test binary was ended by a signal (SIGKILL).
	//
	// ⛔ The text is the exec.ExitError of the test binary, which go test prints on a
	// line of its own, then its `FAIL pkg` line (testing.go and test.go are the
	// producers). Not at column 0: a test that printed a partial line first
	// (`fmt.Print("...")`) puts it after that text. But it must END its line and be
	// followed at once by the FAIL line (or end the output): a suite that printed
	// `got signal: hangup` and then called log.Fatal has `exit status 1` between.
	// In -json the FAIL line is the next event. SIGQUIT is go test's own kill of a
	// binary that outlives its -timeout, and a CI cancel; it prints `SIGQUIT: quit`
	// and goes on to `FAIL pkg`, with no `signal:` line.
	//
	// ⛔ A pty (`script`, `docker run -t`) writes \r\n: both patterns take \r?\n. The
	// runtime's `SIGxxx: text` line is followed by its `PC=` line; a program that
	// merely printed `SIGHUP: received` and then called log.Fatal is not a kill.
	signalLine = regexp.MustCompile(`(?m)signal: [a-z][a-z ]*(?: \(core dumped\))?` +
		`(?:\r?\n[ \t]*FAIL\t|\\n"\}\r?\n[^\n]*"Output":"FAIL\\t)` +
		`|(?:^|[^ ]|[^l] )SIG[A-Z0-9]+: [a-z][^\n]*?(?:\r?\n|\\n"\}\r?\n[^\n]*"Output":")PC=|\*\*\* Test killed`)
	// The same line when it is the last of the output. Kept apart from signalLine:
	// a streamed chunk ends anywhere, and `got signal: hangup` at the end of one is
	// not the end of the output.
	signalAtEnd = regexp.MustCompile(`signal: [a-z][a-z ]*(?: \(core dumped\))?(?:\r?\n?|\\n"\}\r?\n?)\z`)
	// ⛔ Unanchored, for the same reason, in text and in -json.
	// The runtime writes `panic: ` and its value separately, so another goroutine's
	// line can land between them: the value alone, at a line start, counts too.
	timedOut = regexp.MustCompile(`panic: test timed out after |(?m:^|"Output":")test timed out after [0-9]`)
	// go run's report of its child.
	childStatus = regexp.MustCompile(`(?m)^exit status (\d+)\s*$`)
)

// ShowsFailure says whether the output of `go test` shows a failure of the code
// under test -- the positive evidence that status 1 was a verdict about it: a
// failed test, a panic, a runtime `fatal error:`, or a package FAIL line that ran
// (code that calls log.Fatal or os.Exit(1) prints only that) with no `signal:`
// line, because a killed test binary prints the same FAIL line.
//
// For a stream that went through Capped, use Capped.ShowsFailure: this reads only
// the bytes it is given.
func ShowsFailure(out []byte) bool { return ShowsFailureWith(out, nil) }

// ShowsFailureWith is ShowsFailure for a reader that knows which `exit status N`
// lines are a runner's (see RunnerStatus): a package FAIL line right after one is
// no evidence. It is what Capped.ShowsFailure answers for the same bytes.
func ShowsFailureWith(out []byte, isRunner func(int) bool) bool {
	var s seen
	s.feed(out, 0, isRunner)
	s.signal = s.signal || signalAtEnd.Match(out)
	return s.showsFailure()
}

// RunnerFailureIn is Capped.RunnerFailure of the bytes it is given.
func RunnerFailureIn(out []byte, isRunner func(int) bool) string {
	var s seen
	s.feed(out, 0, isRunner)
	return s.runner
}

// EndedBySignal says whether the output shows the test binary was ended by a
// signal or a -timeout expiry rather than failing on its own: such a run says
// nothing about the code, whatever else (a `[build failed]` line) it printed.
func EndedBySignal(out []byte) bool {
	var s seen
	s.feed(out, 0, nil)
	s.signal = s.signal || signalAtEnd.Match(out)
	return s.endedBySignal()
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
