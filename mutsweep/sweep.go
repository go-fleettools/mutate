package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-fleettools/mutate/internal/atomicwrite"
	"github.com/go-fleettools/mutate/internal/exitset"
)

// verdict is what one deleted guard did to the suite.
type verdict string

const (
	caught   verdict = "caught"   // the suite went red: the guard is held
	survived verdict = "SURVIVED" // the suite stayed green: nothing holds it
	noBuild  verdict = "not a mutant"
	// noVerdict: no mutation of the guard compiles, so nothing says whether a test
	// holds it. A verdict of its own, never a prefix of a note: the record files it
	// as needing a reading and the push gate refuses it like a survivor (#91).
	noVerdict verdict = "NOT JUDGED"
	unrun     verdict = "NOT RUN" // mutate itself could not be started
	hung      verdict = "HUNG"    // no answer in time: held, but only by a timeout
	// unread: the command exited with a status that is not a test failure (a
	// remote runner's host unreachable, a signal, an unknown code). Neither caught
	// nor survived; the sweep is incomplete, exits 5 and files no record.
	unread verdict = "UNREAD"
	// caughtByPanic is red, but only through a runtime panic: no test failed by
	// an assertion. It is counted apart from caught and read like SURVIVED.
	caughtByPanic verdict = "caught by PANIC"
)

type result struct {
	guard
	verdict verdict
	took    time.Duration
	note    string
	// compileFail: the mutant did not compile (as opposed to any other reason for
	// noBuild), the one case worth retrying with the other mutation.
	compileFail bool
	// mfrom and mto are the mutation that was actually run (the retry's, when the
	// deletion did not compile), which is what triage must apply again.
	mfrom, mto string
	// triage is what measuring a survivor said (triage.go); empty for the others.
	triage string
}

// marginOverBaseline is how much longer than the unmutated suite the timeout has
// to be before a HUNG verdict means anything.
//
// Three, measured against the two campaigns behind the numbers in the README. On
// go-crdt/crdt the suite took 14s under a 4m timeout -- seventeen times over --
// and its one HUNG was real: the guard bounded a walk over 2^62. On
// go-crdt/collab the suite took 60s under a 5m timeout, five times over, and SIX
// mutants came back HUNG. Two of those were then CAUGHT in seconds by their own
// targeted test, so nothing was hanging: the suite was finishing late, and a
// legitimate survivor in the same run took 4m22s of the 5m allowed. Three is
// what the thin case needed and what the roomy case had many times over.
const marginOverBaseline = 3

// sweep deletes each guard in turn and reports what the suite did about it.
func sweep(cfg config, guards []guard, cmd []string, stdout, stderr io.Writer) int {
	if err := refuseStale(cfg); err != nil {
		fmt.Fprintln(stderr, "mutsweep:", err)
		return 2
	}
	if err := shown(supportsEcho(cfg.mutate)); err != nil {
		fmt.Fprintln(stderr, "mutsweep:", err)
		return 2
	}
	base, code := baseline(cfg, cmd, stderr)
	if code != 0 {
		return code
	}
	fmt.Fprintf(stdout, "mutsweep: %d %s, %v each at most, through %q (the suite itself takes %v)\n",
		len(guards), cfg.noun(), cfg.timeout, strings.Join(cmd, " "), base.Round(time.Millisecond))
	fmt.Fprintf(stdout, "mutsweep: a red suite is read from %s and from any %s in it, to tell an assertion from a panic\n", byText, byJSON)
	fmt.Fprintln(stdout, cfg.scope.line(cfg.noun()))

	if err := checkFreeSpace(cfg); err != nil {
		fmt.Fprintln(stderr, "mutsweep:", err)
		return exitEnvironment
	}
	snap := takeSnapshot(cfg, guards)

	results := make([]result, 0, len(guards))
	tri := newTriager(cfg)
	defer tri.close()
	for i, g := range guards {
		var r result
		// Before each mutant: the disk filled in the MIDDLE of a sweep, at #72 of 493.
		if err := checkFreeSpace(cfg); err != nil {
			r = result{guard: g, verdict: envFail, note: err.Error()}
		} else {
			r = one(cfg, g, cmd)
		}
		fmt.Fprintf(stdout, "[%d/%d] %-12s %s:%d  %s  %s\n",
			i+1, len(guards), r.verdict, visible(g.file), g.line, trim(g.cond, 60), r.note)
		if r.verdict == survived {
			r.triage = visible(tri.triage(r))
			fmt.Fprintf(stdout, "    triage: %s\n", r.triage)
		}
		if r.verdict == envFail || r.verdict == restoreFail {
			// Never "not a mutant", never on to the next one, never a record.
			return abort(r, i+1, len(guards), snap, stderr)
		}
		results = append(results, r)
	}
	code = report(results, cfg.timeout, stdout, stderr)
	fmt.Fprintln(stdout, cfg.scope.line(cfg.noun()))
	// Only a DELETE-mode sweep is filed: the push gate asks whether each refusal
	// was deleted with the suite watching, and a boundary sweep answers a
	// different question about the same lines.
	if !cfg.boundary() {
		if err := shown(writeRecords(cfg, results, stderr)); err != nil {
			// Said, and made to fail: a sweep whose record is missing is one
			// the gate will refuse, and a clean exit here would send the reader
			// looking for the fault in the gate.
			fmt.Fprintln(stderr, "mutsweep: the sweep ran but its record was NOT filed:", err)
			if code == 0 {
				code = 1
			}
		}
	}
	return code
}

// baselineUnread says whether the baseline command's status is one that is not a
// test failure under the configured exit sets.
func baselineUnread(cfg config, err error) bool {
	caught, unread, _ := cfg.exitSets()
	return exitset.Classify(exitCode(err), caught, unread) == exitset.Unread
}

// supportsEcho asks the mutate command whether it understands -echo, which
// mutsweep passes on every mutant.
//
// ⛔ An older mutate rejects the flag with exit status 2, which is also how it says
// "the mutant did not compile": every mutant of a sweep read as "not a mutant",
// which does not fail the gate, so a sweep that RAN NOTHING exited 0. Asked first,
// so that is refused before any time is spent.
func supportsEcho(bin string) error {
	out, err := exec.Command(bin, "-h").CombinedOutput()
	if err != nil && exitCode(err) < 0 {
		return fmt.Errorf("could not run %q: %v", bin, err)
	}
	if !strings.Contains(string(out), "-echo") || !strings.Contains(string(out), "-unread-exit") {
		return fmt.Errorf("%q does not understand -echo and -unread-exit, which mutsweep needs to tell a panic from an assertion "+
			"and a failed test from a runner that could not run it — every mutant would be rejected and nothing would run; install the mutate that comes with this mutsweep "+
			"(go install github.com/go-fleettools/mutate@latest)", bin)
	}
	return nil
}

// baseline runs the command once with nothing mutated, which is the measurement
// every verdict is relative to and which this tool did without until
// 2026-10-11.
//
// Two wrong answers come from not having it, and the first is the worse:
//
//   - ⛔ A SWEEP OVER AN ALREADY-RED SUITE REPORTS EVERY GUARD AS CAUGHT. The
//     command fails whatever is deleted, so every mutant looks held and the
//     summary is the strongest false reassurance there is: "0 survived".
//
//   - ⛔ A HUNG VERDICT IS A STATEMENT ABOUT THE TIME ALLOWED. On go-crdt/collab
//     a 60-second suite under a 5-minute timeout produced six HUNG, of which at
//     least two were simply slower -- caught in seconds by their own targeted
//     test. A legitimate survivor in the same run took 4m22s.
//
// It costs one run of the command, against one per guard.
func baseline(cfg config, cmd []string, stderr io.Writer) (time.Duration, int) {
	runIn := cfg.runIn
	if runIn == "" {
		runIn = cfg.dir
	}
	if runIn == "" {
		fmt.Fprintln(stderr, "mutsweep: no directory to run the command in")
		return 0, 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.timeout)
	defer cancel()
	c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	c.Dir = runIn
	// The same marker every mutant's command carries: a baseline that reached
	// this tool again would start a sweep of its own.
	c.Env = append(os.Environ(), active+"=1")
	ownGroup(c)

	start := time.Now()
	out, err := runBounded(ctx, c)
	took := time.Since(start)
	err = shown(err) // a command that cannot be started is named by its path

	switch {
	case errors.Is(err, context.DeadlineExceeded):
		fmt.Fprintf(stderr, "mutsweep: the command did not finish in %v with NOTHING mutated, so no verdict "+
			"below it could mean anything — raise -timeout past what the suite itself takes\n%s\n",
			cfg.timeout, lastOf(out))
		return 0, 2
	case err != nil && baselineUnread(cfg, err):
		// A status that is not a test failure (a remote runner's host down, a
		// signal, an unknown code) says nothing about the suite: it is the
		// infrastructure, not a red baseline.
		fmt.Fprintf(stderr, "mutsweep: infrastructure, not a red suite: the command exited with a status that is not "+
			"a test failure (%v) with nothing mutated, so no verdict below it could be read — "+
			"fix the runner (-caught-exit takes a status outside 64-78 and 126+, never one of those)\n%s\n",
			err, lastOf(out))
		return 0, exitUnread
	case err != nil:
		fmt.Fprintf(stderr, "mutsweep: the command FAILS with nothing mutated, so every guard would be reported "+
			"as caught and the sweep would read as a clean one — fix the suite first\n%v\n%s\n",
			err, lastOf(out))
		return 0, 2
	}

	if least := marginOverBaseline * took; cfg.timeout < least {
		fmt.Fprintf(stderr, "mutsweep: the suite takes %v and -timeout is %v, under %d times it: a mutant that "+
			"merely makes the suite SLOWER would be reported HUNG, as six were on go-crdt/collab. "+
			"Use -timeout %v or more\n",
			took.Round(time.Millisecond), cfg.timeout, marginOverBaseline, least.Round(time.Second))
		return 0, 2
	}
	return took, 0
}

// lastOf is the end of a command's output, which is where a Go test suite says
// what failed.
func lastOf(b []byte) string {
	return perLine(lastRaw(b))
}

// lastRaw is lastOf before its lines are made visible.
func lastRaw(b []byte) string {
	const keep = 600
	if len(b) <= keep {
		return strings.TrimSpace(string(b))
	}
	b = b[len(b)-keep:]
	// ⛔ A slice taken from the END can begin in the middle of a rune, and that
	// half rune makes the whole report invalid UTF-8. A log nobody can grep is
	// not a report: `grep SURVIVED chunk2.log` printed NOTHING over a sweep
	// holding three survivors, because grep had decided the file was binary --
	// and it does not say so on stdout, so the silence reads as "no survivors",
	// which is the strongest false reassurance a mutation sweep can give.
	for len(b) > 0 && !utf8.RuneStart(b[0]) {
		b = b[1:]
	}
	return "…" + strings.TrimSpace(string(b))
}

// perLine makes a multi-line text visible while keeping its line breaks, which
// lastOf prints to stderr as the baseline's own output.
func perLine(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = visible(l)
	}
	return strings.Join(lines, "\n")
}

// one runs a single deletion through mutate, which owns applying it and putting
// the file back -- including when this process is interrupted while it waits.
//
// Deleting an `if` can leave a variable used only in its condition unused, and
// the mutant then fails to compile: 8 of 11 refusals in one file read "not a
// mutant" that way, which is a guard nothing could test. So a deletion that does
// not compile is retried as the condition replaced by `false && (C)`, which keeps
// every use and makes the body unreachable.
func one(cfg config, g guard, cmd []string) result {
	if g.maybeTo != "" {
		// A default that may already return the zero: the zero in place of its body is
		// run first. A kill proves a value a test asserts; a survivor says nothing (the
		// two programs may be one), so it is NOT JUDGED, never SURVIVED. Of the verdicts on
		// the guard only a kill by an assertion is kept as it is; a build error goes on to
		// the deletion below, and an answer that is no verdict on it is kept (judgeMaybeProbe).
		probe := g
		probe.from, probe.to, probe.maybeFrom, probe.maybeTo = g.maybeFrom, g.maybeTo, "", ""
		r := oneMutation(cfg, probe, cmd)
		r.guard = g
		if r, final := judgeMaybeProbe(g, r); final {
			return r
		}
	}
	r := oneMutation(cfg, g, cmd)
	if r.verdict == noBuild && r.compileFail && g.altFrom == "" && g.mustJudge {
		// A guard with no second mutation whose only one does not compile.
		// The remedy comes FIRST when there is one: a reader must not take the
		// build error for the thing to act on.
		if g.remedy != "" {
			r.verdict, r.note = noVerdict, "NOT JUDGED: "+g.remedy+" (its only mutation did not build: "+r.note+")"
			return r
		}
		r.verdict, r.note = noVerdict, "the only mutation of it does not compile: "+r.note
		return r
	}
	if r.verdict != noBuild || !r.compileFail || g.altFrom == "" {
		return r
	}
	alt := g
	alt.from, alt.to, alt.altFrom, alt.altTo = g.altFrom, g.altTo, "", ""
	r2 := oneMutation(cfg, alt, cmd)
	r2.guard = g
	name := g.alt
	if name == "" {
		name = "false && (C)"
	}
	if r2.verdict == noBuild {
		r2.verdict = noVerdict
		r2.note = "neither the deletion nor " + name + " compiles: " + r2.note
	} else {
		r2.note = "by " + name + ", deleting it does not compile; " + r2.note
	}
	return r2
}

// judgeMaybeProbe reads the answer of the zero in place of a default that may be the
// zero. final is false only for a build error, which goes on to the deletion. The ONE
// verdict on the guard kept as it is is a kill by an assertion (caught): any other (a
// survivor, a PANIC of any kind -- a nil dereference in a test that asserts nothing proves
// no value --, a hang, or a verdict not known yet) is NOT JUDGED, so a new kind of verdict
// fails closed.
//
// Four answers are no verdict on the guard, and are kept too: a restore that failed and a
// machine that failed are what stops the sweep, and an unread status and a mutate that
// never started are what keeps an incomplete sweep from filing a record.
func judgeMaybeProbe(g guard, r result) (result, bool) {
	switch r.verdict {
	case caught, restoreFail, envFail:
		return r, true
	case unread, unrun:
		return r, true
	case noBuild:
		return r, false
	}
	r.note = "NOT JUDGED: " + g.remedy + " (the zero value in place of its default gave " + string(r.verdict) + ": " + r.note + ")"
	r.verdict = noVerdict
	return r, true
}

func oneMutation(cfg config, g guard, cmd []string) (answer result) {
	// A note names paths, and a path can hold a line break or an ESC. Deferred first, so
	// it runs last, over every note returned below.
	defer func() { answer.note = visible(answer.note) }()

	// The zero value must be safe: a config built by hand with no run-in once
	// ran the command in THIS tool's directory, where `go test ./...` is this
	// tool's own suite, and the mutant was reported HUNG after two minutes of
	// recursion.
	runIn := cfg.runIn
	if runIn == "" {
		runIn = cfg.dir
	}
	if runIn == "" {
		// Never the current directory by accident: that is how the command
		// came to run where this tool's own tests live.
		return result{guard: g, verdict: noBuild, note: "no directory to run in"}
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.timeout)
	defer cancel()

	argv := []string{
		// -echo: a caught mutant's output is what says whether it went red by an
		// assertion or by a panic, and mutate prints it only when asked.
		"-echo",
		"-file", g.pathFrom(runIn),
		"-from", g.from,
		"-to", g.to,
		"-name", fmt.Sprintf("%s:%d %s", g.file, g.line, trim(g.cond, 40)),
	}
	// The lists as typed; empty leaves mutate's own defaults, which are the same.
	if cfg.unreadExit != "" {
		argv = append(argv, "-unread-exit", cfg.unreadExit)
	}
	if cfg.caughtExit != "" {
		argv = append(argv, "-caught-exit", cfg.caughtExit)
	}
	argv = append(append(argv, "--"), cmd...)

	// The bytes as they are now, so a restore cannot depend on finding text.
	// It must not: when a guard's text is unique the replacement is EMPTY, and
	// putting it back by matching that empty string inserts the guard at the
	// start of the file. Windows showed it, because there mutate was not asked
	// politely enough to restore the file itself and this ran for real.
	path := filepath.Join(runIn, g.pathFrom(runIn))
	before, readErr := os.ReadFile(path)
	if readErr != nil {
		// Nothing to put back would be nothing to compare with: do not mutate a
		// file this tool cannot read. Not "not a mutant" -- a statement about the machine.
		return result{guard: g, verdict: envFail, note: fmt.Sprintf("cannot read %s: %v", path, readErr)}
	}

	held, heldErr := tempsOf(path)
	defer func() {
		if answer.verdict == restoreFail {
			answer.note += leftTemps(path, held, heldErr)
		}
	}()

	start := time.Now()
	c := exec.Command(cfg.mutate, argv...)
	c.Env = append(os.Environ(), active+"=1")
	// The package under test is where the command has to run: `go test ./...`
	// means nothing from the sweeping tool's own directory, and the first
	// version of this reported every mutant "caught" in zero seconds because
	// the command failed before it ever reached the package.
	c.Dir = runIn
	ownGroup(c)
	out, err := runKeeping(ctx, c, mutateKeep)
	took := time.Since(start)

	r := result{guard: g, took: took, mfrom: g.from, mto: g.to}

	// The file must be back, whatever happened. mutate restores it, and depending on
	// another process having managed that is a hope: the window where a source file
	// holds a deliberate defect must not outlive the sweep -- and a restore that
	// failed stops the sweep (restoreFail), it is never one note among others.
	restoreErr := ensureRestored(path, before, readErr)
	var rf *restoreFailure
	if errors.As(restoreErr, &rf) {
		return result{guard: g, took: took, verdict: restoreFail, note: rf.Error()}
	}
	if exitCode(err) == mutateRestore {
		return result{guard: g, took: took, verdict: restoreFail,
			note: "mutate could not put " + path + " back: " + trim(strings.TrimSpace(lastLine(string(out))), 100)}
	}
	// What the machine says, before what the command says: an ENOSPC in a build is
	// no statement about the guard.
	if ctx.Err() == nil {
		if exitCode(err) == mutateEnvironment {
			return result{guard: g, took: took, verdict: envFail,
				note: "mutate could not apply the mutation: " + trim(strings.TrimSpace(lastLine(string(out))), 100)}
		}
		if cause := environmentCause(string(out)); cause != "" {
			return result{guard: g, took: took, verdict: envFail, note: cause}
		}
	}

	switch {
	case ctx.Err() != nil:
		// Not survived: the guard is load-bearing, since the suite cannot
		// finish without it. Not caught either, because nothing SAYS so -- a
		// timeout names no cause and costs a runner its whole budget.
		r.verdict, r.note = hung, fmt.Sprintf("no answer in %v", cfg.timeout)
		if restoreErr != nil {
			r.note += "; " + restoreErr.Error()
		}
		// Only here, where this sweep did the killing: a mutate that ended by itself
		// removed its own temp file. One killed by something else (the kernel, out
		// of memory) is not cleaned up after: the next sweep names its temp file
		// and refuses to start.
		if dropErr := dropNewTemps(path, held, heldErr); dropErr != nil {
			// A note is one line; joined errors are one per line.
			r.note += "; " + strings.ReplaceAll(dropErr.Error(), "\n", "; ")
		}
	case err == nil:
		var by how
		r.verdict, by = classify(out, asksForJSON(cmd))
		r.note = took.Round(time.Second).String()
		if r.verdict == caughtByPanic {
			r.note += "  no test failed by an assertion (read from " + string(by) + ")"
			if by == byText {
				// Plain output without -v prints a test's lines only when it
				// finishes, so a parallel test's assertion can be lost to the
				// panic: this PANIC may be a false alarm, never the reverse.
				r.note += "; plain output can lose an assertion, re-run with go test -json to confirm"
			}
		}
	case exitCode(err) == 2 && strings.HasPrefix(string(out), "flag provided but not defined"):
		// mutate's OWN refusal, which is the first thing it prints and exits 2.
		// Never the command's output: a CLI's flag tests print this phrase too,
		// and a survivor must not turn into NOT RUN because of them.
		// A mutate that does not know a flag mutsweep passes: nothing ran, and
		// that is a statement about this machine, never about the code.
		r.verdict, r.note = unrun, "mutate rejected a flag: "+trim(strings.TrimSpace(lastLine(string(out))), 70)
	case exitCode(err) == mutateUnread:
		// The command's status was not a test failure (a remote runner's host is
		// down, a signal, an unknown code): no verdict, never a kill.
		// ⛔ Tested BEFORE the "DID NOT COMPILE" text: on this path mutate echoes the
		// command's last lines, and a suite whose output ends with that phrase must
		// not turn mutate's own status 5 into "not a mutant".
		r.verdict, r.note = unread, unreadNote(string(out))
	case exitCode(err) == 2 && strings.Contains(string(out), "DID NOT COMPILE"):
		r.verdict, r.note, r.compileFail = noBuild, firstBuildError(string(out)), true
	case exitCode(err) == 1:
		r.verdict, r.note = survived, took.Round(time.Second).String()
	case exitCode(err) < 0:
		// The command never started: a missing binary, the wrong name on a
		// platform that wants an extension. Calling that "not a mutant" would
		// read as a statement about the code, and it is a statement about this
		// machine -- Windows CI said it first, with an empty note.
		r.verdict, r.note = unrun, fmt.Sprintf("could not run %q: %v", cfg.mutate, err)
	case exitCode(err) == 2 && strings.HasPrefix(string(out), "mutate:"):
		// "Not a mutant" only in mutate's own words, its first line: a mutate that
		// dies of a Go panic or a fatal error also exits 2, and says no such thing.
		r.verdict, r.note = noBuild, trim(strings.TrimSpace(lastLine(string(out))), 70)
	default:
		// ⛔ A status mutate does not define (130 after SIGTERM, a runtime crash) is
		// never "not a mutant": that verdict does not fail the gate.
		r.verdict, r.note = unread, fmt.Sprintf("mutate exited with the undefined status %d: %s",
			exitCode(err), trim(strings.TrimSpace(lastLine(string(out))), 60))
	}
	if restoreErr != nil && r.verdict != hung {
		r.note += "; " + restoreErr.Error()
	}
	return r
}

func report(rs []result, timeout time.Duration, stdout, stderr io.Writer) int {
	counts := map[verdict]int{}
	for _, r := range rs {
		counts[r.verdict]++
	}
	fmt.Fprintf(stdout, "\n%d mutations: %d caught, %d caught by PANIC, %d not mutants, %d survived, %d hung, %d unread\n",
		len(rs), counts[caught], counts[caughtByPanic], counts[noBuild], counts[survived], counts[hung], counts[unread])
	if n := counts[noVerdict]; n > 0 {
		fmt.Fprintf(stdout, "%d NOT JUDGED: no mutation of them compiles\n", n)
	}
	if n := counts[unrun]; n > 0 {
		fmt.Fprintf(stderr, "::error::%d of them never ran: the mutate command could not be started\n", n)
	}

	// A guard none of whose mutants compiles is judged by nothing, and an unjudged
	// guard is not a caught one: it fails the gate like a survivor, named here and
	// again below (#91).
	// The ones that need reading are listed again, because a line in the middle
	// of several hundred is a line nobody sees.
	var needed, notJudged []result
	for _, r := range rs {
		if r.verdict == noVerdict {
			needed = append(needed, r)
			notJudged = append(notJudged, r)
			fmt.Fprintf(stderr, "::error::%s:%d is NOT JUDGED, no mutation of it compiles: %s\n", visible(r.file), r.line, r.note)
		}
		if r.verdict == survived || r.verdict == hung || r.verdict == caughtByPanic {
			needed = append(needed, r)
		}
	}
	if counts[unread] > 0 {
		fmt.Fprintf(stderr, "::error::%d of them are UNREAD: the command's exit status was not a test failure "+
			"(a runner's host down or busy, a signal, an unknown code), so there is NO verdict for them — "+
			"this sweep is INCOMPLETE, is not a pass and files no record\n", counts[unread])
		for _, r := range rs {
			if r.verdict == unread {
				fmt.Fprintf(stderr, "  %-16s %s:%d  %s\n      %s\n", r.verdict, visible(r.file), r.line, trim(r.cond, 70), r.note)
			}
		}
	}
	// An unread sweep still prints the triage and the PANIC guidance below, and
	// then answers 5: unread outranks every other status.
	status := func(n int) int {
		if counts[unread] > 0 {
			return exitUnread
		}
		return n
	}
	if counts[unrun] > 0 && counts[unread] == 0 {
		return 1
	}
	if len(needed) == 0 {
		return status(0)
	}
	sort.Slice(needed, func(i, j int) bool { return needed[i].verdict < needed[j].verdict })
	fmt.Fprintln(stderr, "\nwhat nothing holds:")
	for _, r := range needed {
		fmt.Fprintf(stderr, "  %-16s %s:%d  %s\n", r.verdict, visible(r.file), r.line, trim(r.cond, 70))
		if r.triage != "" {
			fmt.Fprintf(stderr, "      %s\n", r.triage)
		}
	}
	if counts[caughtByPanic] > 0 {
		fmt.Fprintln(stderr, "\nA PANIC red is luck, not a test: the suite went red because the code after the")
		fmt.Fprintln(stderr, "mutation crashed, and no assertion says what the guard is for. The next change")
		fmt.Fprintln(stderr, "that enlarges the table or adds a check turns it into a survivor, silently.")
		fmt.Fprintln(stderr, "Write the test that asserts the value on both sides of the guard.")
	}
	if counts[hung] > 0 {
		if slowest, close := nearTheLimit(rs, timeout); close {
			fmt.Fprintf(stderr, "\n⚠ A mutant that ANSWERED took %v of the %v allowed, so the %d HUNG above may be\n"+
				"slower rather than stuck. Re-run them alone against a test that names the guard:\n"+
				"  mutsweep -only %s -timeout %v -- <a command that exercises it>\n",
				slowest.Round(time.Second), timeout, counts[hung], onlyList(needed), 4*timeout)
		}
	}
	if len(needed) == len(notJudged) {
		advise(stderr, true, false)
		return status(1)
	}
	if len(notJudged) > 0 {
		advise(stderr, true, true)
		return status(1)
	}
	advise(stderr, false, true)
	return status(1)
}

// advise is what a reader needs before writing a test: the NOT JUDGED advice
// when a guard has no verdict, the survivor advice when something survived.
func advise(stderr io.Writer, unjudged, survivors bool) {
	if unjudged {
		fmt.Fprintln(stderr, "\nA NOT JUDGED guard has no verdict: no mutation of it compiles, so nothing says")
		fmt.Fprintln(stderr, "whether a test holds it. Make one of its mutations compile: where a `default` that")
		fmt.Fprintln(stderr, "returns zero values of types with no spellable non-zero value ends the function, move")
		fmt.Fprintln(stderr, "that return after the switch, so that deleting the clause still compiles.")
	}
	if survivors {
		fmt.Fprintln(stderr, "\nA survivor is not yet a defect: it may be a bound doubled one layer down,")
		fmt.Fprintln(stderr, "a fast path, or the same value by another line. Read each one before")
		fmt.Fprintln(stderr, "writing a test, and read the END of the function -- most of them are held")
		fmt.Fprintln(stderr, "by something further in.")
	}
}

// unreadNote is mutate's UNREAD line (which names the status) and the last lines
// the command printed, on one line: what a reader needs to tell a down host from
// anything else.
func unreadNote(out string) string {
	var said, tail []string
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if strings.Contains(line, "— UNREAD:") {
			said = append(said, trim(strings.TrimSpace(line), 160))
		} else if strings.HasPrefix(line, "    ") {
			tail = append(tail, strings.TrimSpace(line))
		}
	}
	note := "the command's exit status is not a test failure"
	if len(said) > 0 {
		note = said[len(said)-1]
	}
	if len(tail) > 0 {
		note += " | last output: " + trim(strings.Join(tail, " / "), 300)
	}
	return note
}

func exitCode(err error) int {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}

func firstBuildError(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, ".go:") && strings.Contains(line, ":") {
			return trim(strings.TrimSpace(line), 70)
		}
	}
	return "did not compile"
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return lines[len(lines)-1]
}

// shownError is an error whose text is visible: one of the file system names a path.
type shownError struct{ error }

func (e shownError) Error() string { return visible(e.error.Error()) }
func (e shownError) Unwrap() error { return e.error }

// shown makes the text of err visible, and leaves no error as none.
func shown(err error) error {
	if err == nil {
		return nil
	}
	return shownError{err}
}

// visible replaces every control character (C0, DEL, C1) with its escape.
//
// ⛔ Test output reaches the terminal, the record and the push hook's stderr; an
// ESC or CR inside it erases and redraws a line ("\x1b[2K\r"), so what a test
// prints cannot be allowed to forge a verdict line. Done in trim, the root every
// printed field goes through, not at one call site.
//
// Everything that is not printable is escaped, not only category Cc: format
// characters (U+202E reorders a line), U+2028/2029, and bytes that are not UTF-8
// (a raw 0x9b is CSI on an 8-bit terminal).
func visible(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r != ' ' && !unicode.IsPrint(r) }) && utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, w := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && w == 1:
			fmt.Fprintf(&b, "\\x%02x", s[i])
		case r == ' ' || unicode.IsPrint(r):
			b.WriteRune(r)
		case r < 0x100:
			fmt.Fprintf(&b, "\\x%02x", r)
		default:
			fmt.Fprintf(&b, "\\u%04x", r)
		}
		i += w
	}
	return b.String()
}

// trim bounds a field to n characters -- RUNES, not bytes.
//
// ⛔ Cutting at a byte offset splits a multi-byte character in half, and this
// tool's own output is full of them: the ⛔ and … it prints, and the Go source
// it quotes back. One half rune makes the report invalid UTF-8, and grep then
// treats the whole file as binary and matches in silence. See lastOf.
func trim(s string, n int) string {
	v := visible(trimRaw(s, n))
	// An escape is wider than the byte it stands for: shorten the cut, still
	// between characters of s, until the escaped text fits n.
	for k := n; k > 1 && utf8.RuneCountInString(v) > n; {
		k = max(k-(utf8.RuneCountInString(v)-n), 1)
		v = visible(trimRaw(s, k))
	}
	return v
}

// trimRaw is trim before the result is made visible: the cut falls between
// characters, never inside an escape.
func trimRaw(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	// Past the first n-1 runes. A byte that is not valid UTF-8 counts as one
	// rune of width 1, which is what ranging over the string does too.
	cut := 0
	for range n - 1 {
		_, width := utf8.DecodeRuneInString(s[cut:])
		cut += width
	}
	return s[:cut] + "…"
}

// outputKeep is how much of a run's output is kept at each end.
const outputKeep = 64 << 10

// cappedBuffer keeps the first and the last outputKeep bytes written to it.
//
// ⛔ A test that prints in a loop until the deadline made the sweep's memory grow
// with it. The head holds the first failure and the tail holds the allocation
// marker, which the injected TestMain prints last, so both ends are the part
// that is read.
//
// keep is the size of each end; zero means outputKeep. dropped is unsigned and
// 64 bits wide: an int wraps on a 32-bit build, and a negative count said
// nothing was missing.
type cappedBuffer struct {
	mu      sync.Mutex
	keep    int
	head    []byte
	tail    []byte
	dropped uint64
}

func (b *cappedBuffer) size() int {
	if b.keep > 0 {
		return b.keep
	}
	return outputKeep
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, keep := len(p), b.size()
	if room := keep - len(b.head); room > 0 {
		k := min(room, len(p))
		b.head = append(b.head, p[:k]...)
		p = p[k:]
	}
	b.tail = append(b.tail, p...)
	if len(b.tail) > 2*keep {
		cut := len(b.tail) - keep
		b.dropped += uint64(cut)
		b.tail = append(b.tail[:0], b.tail[cut:]...)
	}
	return n, nil
}

// Bytes is the output, with a line saying how much was left out between the ends.
func (b *cappedBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	keep := b.size()
	tail := b.tail
	if len(tail) > keep {
		b.dropped += uint64(len(tail) - keep)
		tail = tail[len(tail)-keep:]
		b.tail = append(b.tail[:0], tail...)
	}
	out := append([]byte(nil), b.head...)
	if b.dropped > 0 {
		out = append(out, fmt.Sprintf("\n[%d %s\n", b.dropped, leftOut)...)
	}
	return append(out, b.tail...)
}

// leftOut ends the line that says output was dropped between the two ends.
const leftOut = "bytes left out]"

// wasCut reports whether a capped output lost its middle: either by this
// package's cappedBuffer ("[N bytes left out]" on a line of its own) or by
// mutate's exitset.Capped, whose marker starts a line and is followed by the
// tail on the same line. Both halves of a marker must sit on ONE line. A test can
// print such a line itself; that only turns a verdict toward the stricter reading.
func wasCut[S ~string | ~[]byte](out S) bool {
	s := string(out)
	for len(s) > 0 {
		var line string
		var ended bool
		line, s, ended = strings.Cut(s, "\n")
		if rest, ok := strings.CutPrefix(line, exitset.DroppedOpen); ok && strings.Contains(rest, exitset.DroppedClose) {
			return true
		}
		if ended && strings.HasPrefix(line, "[") && strings.HasSuffix(line, " "+leftOut) {
			return true
		}
	}
	return false
}

// mutateKeep is what a mutant's run keeps at each end. mutate bounds the
// command's output at 1 MiB + 1 MiB itself and says so with exitset's marker, so
// this keeps all of what mutate echoes (at most 2 MiB plus the marker, under
// the 2 + 2 MiB kept here); wasCut reads mutate's marker as well as its own.
const mutateKeep = 2 << 20

// runBounded runs the command and, if the context ends first, kills what it
// started rather than only the command itself.
//
// exec.CommandContext would kill the direct child alone, leaving the `go test`
// that mutate spawned to hold its temporary directory and outlive the sweep.
func runBounded(ctx context.Context, c *exec.Cmd) ([]byte, error) {
	return runKeeping(ctx, c, outputKeep)
}

// runKeeping is runBounded keeping `keep` bytes at each end of the output.
func runKeeping(ctx context.Context, c *exec.Cmd, keep int) ([]byte, error) {
	buf := &cappedBuffer{keep: keep}
	c.Stdout, c.Stderr = buf, buf
	if err := c.Start(); err != nil {
		return buf.Bytes(), err
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case err := <-done:
		return buf.Bytes(), err
	case <-ctx.Done():
		killTree(c)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			hardKill(c)
			<-done
		}
		return buf.Bytes(), ctx.Err()
	}
}

// ensureRestored writes the file back as it was, if it is not already.
//
// By BYTES, never by matching text: the replacement for a uniquely spelled
// guard is the empty string, and restoring by matching that inserts the guard
// wherever the empty string is first "found", which is offset zero.
func ensureRestored(path string, before []byte, readErr error) error {
	if readErr != nil {
		return &restoreFailure{path, fmt.Sprintf("RESTORE IMPOSSIBLE: %s was never read: %v", path, readErr)}
	}
	now, err := os.ReadFile(path)
	if err != nil {
		return &restoreFailure{path, fmt.Sprintf("RESTORE IMPOSSIBLE: cannot read %s: %v", path, err)}
	}
	if bytes.Equal(now, before) {
		return nil
	}
	// ⛔ ATOMICALLY. This is the restore of last resort — it runs when mutate
	// did not restore the file itself, which is exactly the case where
	// something killed mutate. Writing it back with a truncating write gives
	// the kill a second window to land in, on the very path that is already
	// known to be at risk.
	// The perm is a fallback for a file that is not there, which this path has
	// just read: atomicwrite keeps the mode the file has.
	if err := atomicwrite.Write(path, before, 0o644); err != nil {
		return &restoreFailure{path, fmt.Sprintf("RESTORE FAILED for %s: %v", path, err)}
	}
	return fmt.Errorf("the mutation outlived mutate and was put back here")
}

// nearTheLimit reports the longest run that actually ANSWERED, and whether it
// came close enough to the timeout to make a HUNG verdict in the same sweep
// untrustworthy.
//
// This is the signal the margin check cannot give. On go-crdt/collab the suite
// took 60s under a 5m timeout -- five times over, which marginOverBaseline
// allows -- and six mutants still came back HUNG, while a legitimate SURVIVOR
// in the same run took 4m22s. The ratio that mattered was not timeout over
// baseline but timeout over the slowest mutant that finished.
func nearTheLimit(rs []result, timeout time.Duration) (time.Duration, bool) {
	var slowest time.Duration
	for _, r := range rs {
		if r.verdict != hung && r.took > slowest {
			slowest = r.took
		}
	}
	// Two thirds: at that point a mutant only half again slower than the
	// slowest one that answered would be called HUNG.
	return slowest, slowest*3 > timeout*2
}

// onlyList renders the -only argument that re-asks about the hung ones.
func onlyList(rs []result) string {
	var at []string
	for _, r := range rs {
		if r.verdict == hung {
			at = append(at, fmt.Sprintf("%s:%d", r.file, r.line))
		}
	}
	return visible(strings.Join(at, ","))
}
