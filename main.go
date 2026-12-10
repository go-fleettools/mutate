// Command mutate proves that a test can fail.
//
// # WHY THIS EXISTS
//
// A green test says nothing on its own. It says something once you have
// seen it go red for the reason it claims to guard — and the only way to
// see that is to break the code on purpose and watch. I had been doing
// that by hand, with a throwaway `perl -0pi -e` per mutation, roughly
// twenty-five times in one session: each one an ad-hoc regex, an ad-hoc
// restore, and no record afterwards of which mutations were actually
// tried.
//
// Three things went wrong in those twenty-five, and each is now impossible
// here rather than a matter of care:
//
//	the regex did not match      and the "mutation" ran against unchanged
//	                             code, so the test passed and I read that
//	                             as the test being weak
//	the mutant did not compile   which is not a failing test, it is no test
//	                             at all, and reads identically in a grep
//	                             for FAIL
//	the restore was forgotten    leaving a deliberate defect in a tree I
//	                             then committed from
//
// # WHAT IT DOES
//
//	mutate -file X.go -from "<exact text>" -to "<exact text>" -- go test -run Y ./...
//
// It replaces exact text (never a pattern: a regex that half-matches is
// the first failure above), runs the command, and restores the file
// whatever happens — including on SIGINT, because the window where a
// source file holds a deliberate defect must not outlive the process.
//
// It exits 0 only when the command FAILED, which is the point: a mutation
// the tests survive is a hole, and this says so in those words.
//
// "Failed" means a status in -caught-exit (default 1, `go test`'s). Any other
// non-zero status -- a remote runner's 71-77, a signal, an unknown 99 -- is
// UNREAD: exit 5, never a kill. See -unread-exit.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"strings"
	"sync"
	"syscall"

	"github.com/go-fleettools/mutate/internal/atomicwrite"
	"github.com/go-fleettools/mutate/internal/exitset"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(argv []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mutate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("file", "", "the source file to mutate")
	from := fs.String("from", "", "exact text to replace (not a pattern)")
	to := fs.String("to", "", "what to replace it with")
	name := fs.String("name", "", "what this mutation is, for the report")
	echo := fs.Bool("echo", false,
		"on a caught mutation, print the command's output to stdout. For mutsweep, which reads it to tell an assertion from a panic")
	wantPass := fs.Bool("expect-pass", false,
		"invert: succeed when the command still PASSES. For a mutation that must NOT matter")
	unreadList := fs.String("unread-exit", exitset.DefaultUnread,
		"exit statuses of the command that say NOTHING about the mutation (a remote runner's host-unreachable,\n"+
			"overloaded, protocol failure): exit 5 instead of 0 or 1. LIST is `71-77,99`")
	caughtList := fs.String("caught-exit", exitset.DefaultCaught,
		"exit statuses that mean a test FAILED (go test: 1). Any other non-zero status is unread")
	if err := fs.Parse(argv); err != nil {
		return 2
	}
	unread, uerr := exitset.Parse(*unreadList, exitset.DefaultUnread)
	caught, cerr := exitset.Parse(*caughtList, exitset.DefaultCaught)
	if err := errors.Join(uerr, cerr); err != nil {
		fmt.Fprintln(stderr, "mutate:", err)
		return 2
	}
	if n := exitset.Overlap(caught, unread); n != 0 {
		fmt.Fprintf(stderr, "mutate: exit status %d is in both -caught-exit and -unread-exit\n", n)
		return 2
	}
	cmd := fs.Args()
	if *file == "" || *from == "" || len(cmd) == 0 {
		fmt.Fprintln(stderr, "usage: mutate -file F -from TEXT -to TEXT [-name N] -- command...")
		return 2
	}

	m, err := newMutation(*file, *from, *to, *name, stderr)
	if err != nil {
		fmt.Fprintln(stderr, "mutate:", err)
		return 2
	}
	defer m.restore()
	// A deliberate defect in a source file must not outlive this process,
	// and ^C during a slow `go test` is exactly when it would.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go stopOn(sig, m)

	if err := m.apply(); err != nil {
		// 3, not 2: 2 is "this mutation is the wrong shape", a statement about
		// the mutation. A write that failed (a full disk) is about the machine, and
		// mutsweep read it as "not a mutant" for 414 mutants on 2026-11-27.
		fmt.Fprintln(stderr, "mutate: ENVIRONMENT FAILURE, the mutation was not applied:", err)
		return exitEnvironment
	}

	c := exec.Command(cmd[0], cmd[1:]...)
	// The output is bounded: a suite that floods under a mutant must not take
	// mutate down (and read as a crash). The head and the tail are kept.
	buf := &exitset.Capped{Head: outputHead, Tail: outputTail}
	c.Stdout, c.Stderr = buf, buf
	runErr := c.Run()
	out := buf.Bytes()
	if err := m.restore(); err != nil {
		// 4: the file still holds the mutation, whatever the command said.
		return exitRestore
	}

	// ⛔ A NON-ZERO STATUS IS NOT YET "THE TEST FAILED". A remote runner exits
	// 71-77 when its host is unreachable or overloaded, a killed command has no
	// status at all, and read as failures they are kills: a false green sweep.
	// Only a status the caller names as a test failure (default 1, go test's)
	// counts; anything else is UNREAD, and says so with its own exit status.
	// Read FIRST, before the output: the status is the authority, and text the
	// command printed (a suite that mentions a compile error) must not outrank it.
	unreadAnswer := func(why string) int {
		fmt.Fprintf(stderr, "mutate: %s — UNREAD: the command %s, which is not a test failure (-caught-exit %s); "+
			"this says nothing about the mutation\n", m.label(), why, *caughtList)
		fmt.Fprint(stderr, indent(lastLines(string(out), 5)))
		return exitUnread
	}
	if runErr != nil {
		if why := unreadReason(cmd, runErr, out, buf, caught, unread); why != "" {
			return unreadAnswer(why)
		}
	}

	// A mutant that does not COMPILE is not a failing test, it is no test
	// at all — and in a grep for FAIL the two look the same. Told apart
	// here, because a compile error means the mutation was the wrong
	// shape and has to be rewritten, not that the suite is sound.
	// ⛔ Not when the binary was killed or timed out: a suite that printed
	// `[build failed]` or an unindented `x.go:3:7: undefined: x` then died of
	// SIGKILL would read as a mutation to rewrite, and says nothing instead.
	if runErr != nil && exitset.Sub(cmd) == "test" && buf.EndedBySignal() {
		return unreadAnswer("was ended by a signal or a -timeout expiry (its output says so, and shows no failed test)")
	}
	if runErr != nil && looksLikeBuildFailure(string(out)) {
		fmt.Fprintf(stderr, "mutate: %s DID NOT COMPILE — rewrite the mutation, this proves nothing\n", m.label())
		fmt.Fprint(stderr, indent(string(out)))
		return 2
	}

	// ⛔ Status 1 from `go test` is a verdict only with a failed test or a panic
	// to show for it: a test binary killed by SIGKILL exits 1 too.
	if runErr != nil && noEvidence(cmd, buf) {
		return unreadAnswer(fmt.Sprintf("exited with status %d but its output shows no failed test, no panic, no fatal error "+
			"and no package FAIL line without a signal (a killed test binary)", exitCode(runErr)))
	}

	passed := runErr == nil
	if passed == *wantPass {
		if *echo {
			fmt.Fprint(stdout, string(out))
		}
		fmt.Fprintf(stdout, "mutate: %s — %s\n", m.label(), verdict(*wantPass))
		return 0
	}
	if *wantPass {
		fmt.Fprintf(stderr, "mutate: %s — the suite FAILED on a change that should not matter\n", m.label())
	} else {
		fmt.Fprintf(stderr, "mutate: %s — THE SUITE SURVIVED IT. Nothing covers this.\n", m.label())
	}
	fmt.Fprint(stderr, indent(string(out)))
	return 1
}

// osExit is os.Exit behind a name, so a test can stop here without ending itself.
var osExit = os.Exit

// stopOn restores and exits when a signal arrives. 130 is the conventional status
// of an interrupt, and it must not hide a restore that was refused or failed: that
// one is exitRestore, the status that says the file is not as it was.
func stopOn(sig <-chan os.Signal, m *mutation) {
	<-sig
	code := 130
	if m.restore() != nil {
		code = exitRestore
	}
	osExit(code)
}

// sourcePerm is only ever used for a file that is not there, which cannot
// happen on this path: newMutation has already read it. atomicwrite keeps the
// mode the file has.
const sourcePerm = fs.FileMode(0o644)

func verdict(wantPass bool) string {
	if wantPass {
		return "the suite still passes, as it should"
	}
	return "caught"
}

// mutation holds the original bytes, so a restore cannot depend on being
// able to reverse the edit.
//
// ⚠ The mode of the restored file is NOT held here: atomicwrite reads it off the
// target and hands it back, because a rename installs a new inode that would
// otherwise carry the temporary file's 0o600. What IS held (perm) is the mode the
// original was READ from, for one use only: the copy kept beside a file someone
// else changed is never wider than it, and by then the file at path is not the
// one that was read.
// ⛔ IT HOLDS THE WRITER IT COMPLAINS TO. A failed restore leaves a deliberate
// defect in a source file, so it is said as loudly as possible — and a message
// sent straight to os.Stderr is one no test can read, which is how that line
// came to be the only refusal here that nothing held.
type mutation struct {
	path, from, to, name string
	original             []byte
	perm                 fs.FileMode // the mode the original was read from, kept for the copy beside it
	mutant               []byte      // the last bytes this process wrote to path
	applied              bool
	restoreErr           error // the first restore's outcome, returned by every later call
	stderr               io.Writer
	// ⛔ ONE LOCK ACROSS EVERY WRITE. The signal handler restores on its own
	// goroutine and then exits; the main goroutine restores when the command
	// ends -- and a sweep's timeout kills the whole process group, so BOTH run at
	// once. Without the lock the loser saw applied==false, returned at once and
	// os.Exit(130) ended the process while the winner was between its temporary
	// file and its rename: the source stayed MUTATED and a
	// .name.atomicwrite-* file was left beside it (measured on a HUNG mutant,
	// 2026-11-23). Held through apply too, so a signal that lands mid-apply
	// waits for applied to be true instead of skipping the restore.
	mu    sync.Mutex
	write func(path string, data []byte, perm fs.FileMode) error
}

func newMutation(path, from, to, name string, stderr io.Writer) (*mutation, error) {
	// A symlinked source is mutated AT THE FILE IT POINTS TO, and the link is left
	// alone. Resolved once, here: the restore's bounded read refuses a link, so
	// one planted at this name later is still refused.
	path = atomicwrite.Resolve(path)
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	n := strings.Count(string(b), from)
	switch n {
	case 0:
		// THE FIRST FAILURE this tool exists to stop: a mutation that
		// matches nothing runs against unchanged code, the tests pass,
		// and the reading is "the test is weak" when the truth is "the
		// mutation never happened".
		return nil, fmt.Errorf("%s: the text to replace is not there — this mutation would be a no-op", path)
	case 1:
	default:
		// Replacing all of them is a different, larger mutation than the
		// one being described, and the report would name the small one.
		return nil, fmt.Errorf("%s: the text to replace appears %d times — make it unique", path, n)
	}
	return &mutation{path: path, from: from, to: to, name: name, original: b, perm: fi.Mode().Perm(), stderr: stderr, write: writeFile}, nil
}

// writeFile is how a mutation and its restore reach the disk. A variable so a test
// can make a write fail the way a full disk does.
var writeFile = atomicwrite.Write

func (m *mutation) label() string {
	if m.name != "" {
		return m.name
	}
	return strings.TrimSpace(firstLine(m.from))
}

func (m *mutation) apply() error {
	out := strings.Replace(string(m.original), m.from, m.to, 1)
	// ⛔ ATOMICALLY: os.WriteFile truncates and then writes, and a kill in
	// that window leaves the file EMPTY. Measured 2026-11-21 on
	// go-fleettools/prwait — a killed sweep left a 434-line source file at
	// zero bytes. See internal/atomicwrite.
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.write(m.path, []byte(out), sourcePerm); err != nil {
		return err
	}
	m.mutant = []byte(out)
	m.applied = true
	return nil
}

// How much of the command's output is kept: the first and the last MiB.
const (
	outputHead = 1 << 20
	outputTail = 1 << 20
)

// Exit codes that say the MACHINE failed, apart from 1 (the suite survived) and
// 2 (the mutation or the command line is wrong). mutsweep reads them.
const (
	exitEnvironment = 3 // the mutation could not be written
	exitRestore     = 4 // the file could not be put back and still holds the mutation
	exitUnread      = 5 // the command exited with a status that is not a test failure
)

func exitCode(err error) int {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode() // -1 when a signal ended it
	}
	return -1 // it never started
}

// unreadReason returns why the command's failure is not a test failure, or ""
// when it is one.
//
// ⛔ Status alone is not enough for the go command, which collapses statuses:
// `go run` exits 1 for any non-zero child and states the child's own status in
// `exit status N`, which is the one classified; `go test` exits 1 when its test
// binary is killed by a signal, so status 1 needs a failed test or a panic in the
// output before it is a verdict about the code.
func unreadReason(cmd []string, runErr error, out []byte, buf *exitset.Capped, caught, unread exitset.Set) string {
	code := exitCode(runErr)
	if exitset.Sub(cmd) == "run" && code == 1 {
		if child, ok := exitset.ChildStatus(out); ok {
			code = child
			// ⛔ A wrapper's own `exit status 1` is a verdict of the wrapper, not of a
			// test: a build error or a crash of the wrapper exits 1 too. Like
			// `go test`, it needs the output of a failed run to be a failure.
			if code == 1 && !buf.ShowsFailure() {
				return "exited with status 1 behind go run, and its output shows no failed test, no panic, " +
					"no fatal error and no package FAIL line without a signal"
			}
		} else if !looksLikeBuildFailure(string(out)) {
			// ⛔ go run exits 1 for a child ended by a signal too, and then prints
			// `signal: killed`, not `exit status N`. No status line, no build
			// failure of the wrapper (the next step reads that): no verdict.
			return "exited with status 1 behind go run, which printed no `exit status N` line for its child " +
				"(a child ended by a signal, or a failure that is not its own)"
		}
	}
	if exitset.Classify(code, caught, unread) == exitset.Unread {
		if code != exitCode(runErr) {
			return fmt.Sprintf("exited with status %d behind go run (go run itself exited %d)", code, exitCode(runErr))
		}
		return describeExit(runErr)
	}
	return ""
}

// noEvidence says that a `go test` failure shows neither a failed test nor a
// panic, so its status 1 is not known to be a verdict about the code.
func noEvidence(cmd []string, buf *exitset.Capped) bool {
	return exitset.Sub(cmd) == "test" && !buf.ShowsFailure()
}

func describeExit(err error) string {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return "could not be started: " + err.Error()
	}
	if ee.ExitCode() < 0 {
		return "was ended by a signal (" + ee.ProcessState.String() + ")"
	}
	return fmt.Sprintf("exited with status %d", ee.ExitCode())
}

// lastLines is the last n lines of s.
func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func (m *mutation) restore() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.applied {
		// ⛔ A LATER CALL ANSWERS WITH THE FIRST ONE'S ERROR. The signal handler
		// can take the lock after the main goroutine's restore was refused; it
		// finds applied false and used to return nil, so a refused restore left
		// the process exiting 130 ("interrupted, file back") instead of 4.
		return m.restoreErr
	}
	m.applied = false
	m.restoreErr = m.restoreLocked()
	return m.restoreErr
}

// restoreLocked is the one restore; the caller holds the lock and has cleared applied.
func (m *mutation) restoreLocked() error {
	// ⛔ ONLY OVER WHAT THIS PROCESS WROTE. The file can be edited by someone
	// else while the command runs (an editor, another session, a formatter), and
	// writing the saved original back would silently erase that edit. If the
	// file no longer holds the mutant, the original is kept BESIDE it and the
	// file is left as the other writer made it. That file MAY STILL HOLD THE
	// MUTATION: an edit made on top of the mutant (a formatter, a reloaded
	// editor) carries the defect along, so the message says so.
	// Read bounded and only a regular file: a FIFO or symlink put at the path
	// would block here holding the lock, or answer with another file's bytes.
	if now, err := atomicwrite.ReadBounded(m.path, max(len(m.mutant), len(m.original))); err != nil || !bytes.Equal(now, m.mutant) {
		if err == nil && bytes.Equal(now, m.original) {
			return nil // someone put it back already
		}
		return m.keepApart(err)
	}
	if err := m.write(m.path, m.original, sourcePerm); err != nil {
		// Said as loudly as possible: the tree now holds a deliberate
		// defect and the next commit would carry it.
		fmt.Fprintf(m.stderr, "mutate: COULD NOT RESTORE %s: %v\n", m.path, err)
		fmt.Fprintf(m.stderr, "mutate: LEFT MUTATED: %s\n", m.path)
		return err
	}
	return nil
}

// errChangedUnderneath is a restore refused because the file was changed by
// another writer while the mutation was applied.
var errChangedUnderneath = errors.New("the file was changed while the mutation was applied")

// keepApart saves the original beside the file, never over an existing copy,
// and says so. The caller holds the lock.
func (m *mutation) keepApart(readErr error) error {
	why := "it no longer holds the mutation this process wrote"
	if readErr != nil {
		why = "it cannot be read: " + readErr.Error()
	}
	side, err := atomicwrite.SaveBeside(m.path, m.original, m.perm)
	if err != nil {
		fmt.Fprintf(m.stderr, "mutate: %s CHANGED WHILE MUTATED (%s): NOT RESTORED (it may still hold the mutation), and the original could NOT be saved: %v\n", m.path, why, err)
		return errors.Join(errChangedUnderneath, err)
	}
	fmt.Fprintf(m.stderr, "mutate: %s CHANGED WHILE MUTATED (%s): NOT RESTORED, and it MAY STILL HOLD THE MUTATION. Its original bytes are in %s\n", m.path, why, side)
	return errChangedUnderneath
}

// compilerSays are phrases the Go toolchain prints when a package will not
// build. Every one of them is also a phrase a TEST may print, which is the
// whole difficulty.
var compilerSays = []string{
	"build constraints exclude", "undefined:", "syntax error",
	"declared and not used", "cannot use", "not enough arguments",
	"too many arguments", "imported and not used",
}

// looksLikeBuildFailure distinguishes "the test failed" from "nothing ran".
//
// ⛔ It looks at WHERE the phrase appears, not merely whether it appears.
// Searching the whole output got this wrong in the direction that costs most:
// a go-odf test failed with
//
//	limits_test.go:85: it was refused by *xml.SyntaxError (XML syntax error …)
//
// and "syntax error" matched. A mutation the suite had CAUGHT — three tests
// failed on it — was reported as "DID NOT COMPILE … this proves nothing",
// which invites rewriting a mutation that was already working, or concluding a
// guard is untested when it is not.
//
// The rule is the shape of the output rather than its words. `go test` prints
// compiler errors UNINDENTED, under a "# package" header, before the summary;
// everything a test itself says is indented, or carried on a line beginning
// ---, ===, ok, PASS or FAIL. So a phrase only counts when it is on a line the
// COMPILER could have written.
//
// "[build failed]" stays decisive wherever it is: it is the test runner's own
// word for this, and it appears on a FAIL summary line.
func looksLikeBuildFailure(out string) bool {
	if strings.Contains(out, "[build failed]") {
		return true
	}
	for _, line := range strings.Split(out, "\n") {
		if !compilerCouldHaveWritten(line) {
			continue
		}
		if !isDiagnosticLine(line) {
			continue
		}
		for _, s := range compilerSays {
			if strings.Contains(line, s) {
				return true
			}
		}
	}
	return false
}

// diagnosticShape is how the toolchain starts a diagnostic: file.go:LINE[:COL]:.
var diagnosticShape = regexp.MustCompile(`^[^\s:]+\.go:\d+(:\d+)?: `)

// isDiagnosticLine says whether an unindented line is shaped like something
// the toolchain writes, rather than prose the command under test PRINTED (a
// --help text is unindented too, because go test forwards stdout verbatim).
// A diagnostic names a file and a line; the one phrase without a position is
// the package loader's "build constraints exclude all Go files".
func isDiagnosticLine(line string) bool {
	return diagnosticShape.MatchString(line) ||
		strings.Contains(line, "build constraints exclude")
}

// compilerCouldHaveWritten says whether a line is the toolchain speaking
// rather than a test. Indented lines are a test's own output; the rest are the
// runner's summary lines, which are recognisable by how they begin.
func compilerCouldHaveWritten(line string) bool {
	if line == "" || line[0] == ' ' || line[0] == '\t' {
		return false
	}
	for _, p := range []string{"--- ", "=== ", "ok ", "ok\t", "PASS", "FAIL", "? ", "?\t"} {
		if strings.HasPrefix(line, p) {
			return false
		}
	}
	return true
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func indent(s string) string {
	var b strings.Builder
	for _, line := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		b.WriteString("    " + line + "\n")
	}
	return b.String()
}
