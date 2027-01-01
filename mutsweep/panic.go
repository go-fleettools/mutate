package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/go-fleettools/mutate/internal/exitset"
)

// A red suite is not yet a held guard.
//
// ⛔ "THE SUITE WENT RED" HAS TWO CAUSES, AND ONLY ONE OF THEM IS A TEST. A test
// that asserts fails because it compared a value with the one it expected. A test
// that merely walks past the guard fails because the code after it indexed past
// an array, dereferenced nil, or divided by zero -- a runtime panic that no
// author wrote an expectation for. Twice in one day in go-numerics/special the
// only thing that made a mutated range guard red was such a panic
// (`x < 512` to `x <= 512` failed only with `index out of range` at
// kn_fast.go:66), and a sweep that counts any red as caught reported both as
// held. A panic red is luck: the next change that enlarges the table makes the
// mutant survive, silently.
//
// ⛔ AMBIGUITY RESOLVES TO PANIC. A false alarm costs one look at a report; a
// false certificate is the strongest false reassurance this tool can give. Every
// rule below is written so that when the output cannot say, the answer is
// `caught by PANIC`.
//
// The rule: a red suite is CAUGHT BY PANIC when the output holds a panic, and
// CAUGHT when it holds none, or when some test that did not panic printed an
// assertion line. The lines a test printed are NOT assertions when that test
// panicked, or when it is an ancestor of one that did, or -- when the panic cannot
// be attributed to a test at all -- when they belong to the package it killed.
//
// Text cannot tell t.Log from t.Error: both print `file_test.go:7: ...`. So
// `t.Logf("x = %d", x)` followed by an index panic would read as an assertion
// if the lines of the test that panicked counted, and every test that logs
// progress would be certified. They do not count.
//
// The first versions were wrong in both directions on real go1.27.4 output, and
// the fixtures are now the real thing (testdata/review, testdata/review3):
//
//   - test2json files a subtest's panic under the PARENT test, so a rule about
//     "leaf tests" dropped the only test that panicked;
//   - a panic with no test-level fail event (a `go test -timeout` expiry, a panic
//     in a goroutine the code started) named no failing test at all;
//   - a fixed window for the goroutine trace missed a panic message of twenty
//     lines, and a panic line of 100 KB that test2json delivers in fragments;
//   - a panic value that prints like an assertion line was read as one;
//   - a stack dump printed by a test that PASSED was read as a panic.
//
// ⛔ THE VERDICT DEPENDS ON WHICH TESTS RAN. The first panic ends its test
// binary, so a test that would have asserted afterwards never runs, and the
// verdict can differ with test order (-shuffle, -run, a different package order).
// A panic red is reported as luck because the assertion it needs may simply not
// have been reached; run the failing test alone to ask. Plain output without
// -v is the weakest reading: it prints a test's lines only when the test
// finishes, so the assertion of a parallel test still running when another
// panics is lost, and the report says so.

// how says which way a red suite was read, because the two are not equally
// exact and the report has to say which one it used.
type how string

const (
	// byJSON reads the `go test -json` events, where each line of output is
	// already attributed to the package and test that printed it.
	byJSON how = "go test -json events"
	// byText reads the plain output, attributing a line to the last test named
	// by a `=== RUN`/`--- FAIL:` line before it, within one package. It is a
	// reading of prose, and says so.
	byText how = "the plain output"
)

// asksForJSON says whether the command is `go test` run with -json, in which
// case its output is a stream of events rather than text.
func asksForJSON(cmd []string) bool {
	if len(cmd) < 2 || strings.TrimSuffix(filepath.Base(cmd[0]), ".exe") != "go" || cmd[1] != "test" {
		return false
	}
	for _, a := range cmd[2:] {
		if a == "--" {
			return false
		}
		if a == "-json" || a == "--json" || a == "-json=true" || a == "--json=true" {
			return true
		}
	}
	return false
}

// outLine is one line of a suite's output with the test that printed it.
type outLine struct {
	pkg, test, text string
	// finished is set by the plain-text reader on a line of a test whose
	// `--- FAIL:` block was printed BEFORE a panic it does not own: the order of
	// the output proves the test ended first, so its lines are not a running
	// test's progress logs.
	finished bool
	// after is set on a line completed after its test's own `--- PASS:` or
	// `--- SKIP:` frame. The line is still filed under that test, because nothing
	// else claims it.
	after bool
}

// restart forgets what a test that runs again (-count, -cpu) had reported,
// except a failure: its assertions were printed and still hold.
func restart(passed, framed map[testKey]bool, k testKey) {
	delete(framed, k)
	if passed[k] {
		delete(passed, k)
	}
}

// passFrame is the test a PASS or SKIP frame names, and "" for any other line.
func passFrame(line string) string {
	for _, opening := range []string{"--- PASS: ", "--- SKIP: "} {
		if rest, ok := strings.CutPrefix(line, opening); ok {
			return firstField(rest)
		}
	}
	return ""
}

type testKey struct{ pkg, test string }

// assertionLine is what t.Error, t.Fatal and t.Log print: a source position,
// indented. A stack frame is a path followed by ` +0x`, never `: `.
var assertionLine = regexp.MustCompile(`^\s+[^\s:]+\.go:\d+: `)

// classify reads what a red suite said and returns caught or caughtByPanic.
//
// Nothing found to point at is CAUGHT, never panic: the claim that a guard is
// held only by luck needs a panic to show.
//
// ⛔ WHETHER THE OUTPUT IS EVENTS IS ASKED OF THE OUTPUT, never of the command: a
// wrapper such as `offload test … -json` speaks test2json under another name, and
// read as text its panics were certified caught. And a test can PRINT an event,
// so finding one does not switch the plain reading off: both read, and either
// one's panic stands.
//
// The command is heard on one point only: `promised` says it is `go test -json`
// itself (asksForJSON), so an output with no event at all is not in the form it
// promised. A wrapper promises nothing: there the output alone decides.
func classify(out []byte, promised bool) (verdict, how) {
	v, method := decide(readText(out)), byText
	// ⛔ The text is read a second time with the marked FAIL frames left out, and
	// either panic stands. A test can print the report of an inner
	// `go test -v=test2json` run: read through the markers, that report is a
	// failed test of this run, and its assertion certified the panic that
	// followed it as caught.
	//
	// That second reading is asked only where it cannot mistake the run's own
	// frames for printed ones: a frame of the run is unmarked, so the run is not
	// -v=test2json itself; or the runtime's goroutine header shows a crash.
	unframed := strings.ReplaceAll(string(out), "\x16--- FAIL:", "\x16--- a marked frame:")
	plainRun := strings.Contains("\n"+string(out), "\n--- FAIL:")
	if lines, passed := readText([]byte(unframed)); (plainRun || traceFollows(lines)) && decide(lines, passed) == caughtByPanic {
		v = caughtByPanic
	}
	lines, passed, ok := readEvents(out)
	if ok && v == caught {
		v, method = decide(lines, passed), byJSON
	}
	// ⛔ Output that lost its middle, or never came as the events it promised, may
	// have lost the panic with it: ambiguity resolves to PANIC, never to caught.
	if v == caught && (wasCut(out) || lostEvents(out) || promised && !ok) {
		v = caughtByPanic
	}
	return v, method
}

// lostEvents is whether an event stream in the output is not whole, so that a
// panic may have gone unread: a line that holds an event and is not one (cut
// short, or behind a runner's prefix), or a package that started and never
// ended. An indented line is what a test logged, not the stream.
func lostEvents(out []byte) bool {
	running := map[string]bool{}
	for line := range strings.SplitSeq(string(out), "\n") {
		if strings.TrimLeft(line, " \t") != line {
			continue
		}
		var e event
		if json.Unmarshal([]byte(line), &e) != nil {
			if holdsEvent(line) {
				return true
			}
			continue
		}
		if e.Test != "" {
			continue
		}
		switch e.Action {
		case "start":
			running[e.Package] = true
		case "pass", "skip", "fail":
			delete(running, e.Package)
		}
	}
	return len(running) > 0
}

// holdsEvent is whether the line holds the opening of an event. An event of
// `go test -json` starts with its time, wherever a prefix has put it; the other two
// openings count only at the start, where a test's own message rarely has them.
func holdsEvent(line string) bool {
	return strings.Contains(line, `{"Time":"`) || strings.HasPrefix(line, `{"Action":"`) || strings.HasPrefix(line, `{"ImportPath":"`)
}

// decide is the rule itself, kept apart from both readers. `passed` holds the
// verdict of each test that reported one: true for a pass or a skip, false for a
// fail, absent for a test that never reported (still running when a panic ended
// the binary).
//
// ⛔ An assertion line counts only from a test that FAILED, by a fail event or a
// `--- FAIL` line of its own. A test that is merely not known to have passed
// may be one that was still running, logging progress, and would have passed:
// its t.Log is not an assertion.
func decide(lines []outLine, passed map[testKey]bool) verdict {
	tainted, killed, found := panicked(lines, passed)
	if !found {
		return caught
	}
	for _, l := range lines {
		k := testKey{l.pkg, l.test}
		if ok, reported := passed[k]; !reported || ok || tainted[k] || (killed[l.pkg] && !l.finished) {
			continue
		}
		if assertionLine.MatchString(l.text) {
			return caught
		}
	}
	return caughtByPanic
}

// crashWords are what the runtime prints when it ends a program: `panic: ` for a panic,
// `fatal error: ` for a throw (a stack overflow, a map written by two goroutines), and
// `PC=0x…` for a signal or an exception it does not turn into either.
//
// ⛔ A nil dereference is not always a panic. On Windows, when the exception does not fit
// in the goroutine's stack, the runtime throws (runtime/signal_windows.go, sigtrampgo).
// Reading `panic:` alone certified as caught a red no assertion made.
var crashWords = []string{"panic:", "fatal error: ", "PC=0x"}

// saysCrash is whether the line holds one of the crash words. It is a word and not yet a
// crash: the trace that follows is the evidence.
func saysCrash(text string) bool {
	return slices.ContainsFunc(crashWords, func(w string) bool { return strings.Contains(text, w) })
}

// opensCrash is saysCrash at column 0, where no failing test's block prints.
func opensCrash(text string) bool {
	return slices.ContainsFunc(crashWords, func(w string) bool { return strings.HasPrefix(text, w) })
}

// panicked finds the panics in the output, from tests not known to have passed.
//
// A panic is a line holding one of crashWords followed, at any distance, by the runtime's
// `goroutine N [state]:` header, or by no normal end of its binary (normalEnds).
// A fixed distance to the header is no evidence, because a panic message can run to any number of lines. A passing
// test that prints the word, or a stack dump, is not a panic of the suite: it did
// not fail by it.
//
// ⛔ A crash printed AFTER a test's PASS or SKIP frame did not end the binary
// from inside that test's run, although it is filed under it: a goroutine of a
// test still running, or TestMain, printed it, so it belongs to the package.
// The column of the `panic:` line says nothing here: the runtime writes it after
// whatever partial line is open. The column of the header does, and traceFollows
// asks for 0, so a dump a test logged, indented, is still not a crash. Ambiguity
// resolves to PANIC: a still running test that prints a panic and a stack at
// column 0 there is read as a crash too.
//
// It returns the tests whose lines are not assertions (the test the panic is
// filed under and all its ancestors, since test2json files a subtest's panic
// under its parent), the packages in which a panic could not be filed under any
// test, and whether there was a panic at all.
func panicked(lines []outLine, passed map[testKey]bool) (tainted map[testKey]bool, killed map[string]bool, found bool) {
	tainted, killed = map[testKey]bool{}, map[string]bool{}
	ends := normalEnds(lines)
	for i, l := range lines {
		if l.after {
			l.test = ""
		}
		if !saysCrash(l.text) || passed[testKey{l.pkg, l.test}] {
			continue
		}
		// ⛔ An ASSERTION LINE is never the start of a panic, whatever its message
		// says. The runtime prints `panic: …` at column 0; t.Error and t.Fatal print
		// an INDENTED source position, which is what assertionLine matches — so the
		// line's own prefix says who printed it and nothing is ambiguous.
		//
		// Without this, a decline test that reports a recovered crash
		// (`t.Errorf("empty: %v, want …", err)` where err wraps `panic: …`) tainted
		// its own test, `decide` discarded its assertion lines, and a guard held by
		// an assertion was certified `caught by PANIC` — the verdict that means "this
		// red is luck". Measured on go-pdfkit/reader signature.go:69 under v0.11.0:
		// rewording the helper from `panic: %v` to `crashed (recovered): %v`, with no
		// change to what the test asserts, turned the same sweep into `caught`.
		// ⭐ It does not weaken the file's "ambiguity resolves to PANIC" rule: a
		// panic whose VALUE prints an assertion-looking line (testdata/review3/
		// framepanic) still carries `panic:` at column 0 on the line before.
		if assertionLine.MatchString(l.text) {
			continue
		}
		// ⛔ NO HEADER IS NOT NO CRASH. With GOTRACEBACK=none or 0 the runtime
		// prints its crash line and no trace, and the variable can be set where the
		// sweep cannot reach it: by the command, by the code, on a remote host. A
		// crash cannot let the binary reach its own end, so without a header the
		// line is a crash unless the bare FAIL of that end comes after it, in its
		// package. An event line is not read so: the event reader reads what it holds.
		if !traceFollows(lines[i+1:]) && (holdsEvent(l.text) || ends[l.pkg] > i) {
			continue
		}
		found = true
		if l.test == "" {
			killed[l.pkg] = true
			continue
		}
		// The test and each ancestor: TestX/sub/leaf taints TestX/sub and TestX.
		for name := l.test; name != ""; {
			tainted[testKey{l.pkg, name}] = true
			cut := strings.LastIndexByte(name, '/')
			if cut < 0 {
				break
			}
			name = name[:cut]
		}
	}
	return tainted, killed, found
}

// normalEnds is, for each package, the index of its last bare FAIL line: what
// testing prints at column 0 when a binary whose tests failed gets to its end.
func normalEnds(lines []outLine) map[string]int {
	ends := map[string]int{}
	for i, l := range lines {
		if strings.TrimRight(l.text, "\r") == "FAIL" {
			ends[l.pkg] = i
		}
	}
	return ends
}

// traceFollows is whether a `goroutine N [state]:` header comes after.
func traceFollows(rest []outLine) bool {
	for _, l := range rest {
		if strings.HasPrefix(l.text, "goroutine ") && strings.Contains(l.text, " [") &&
			strings.HasSuffix(strings.TrimSpace(l.text), "]:") {
			return true
		}
	}
	return false
}

// event is the part of a test2json event this reads.
type event struct {
	Action  string
	Package string
	Test    string
	Output  string
}

// readEvents reads `go test -json` output. test2json splits a long line into
// several output events, so fragments are joined per test until the newline: a
// 100 KB panic line is one line, not forty.
func readEvents(out []byte) (lines []outLine, passed map[testKey]bool, ok bool) {
	passed = map[testKey]bool{}
	pending := map[testKey]string{}
	framed := map[testKey]bool{}
	var order []testKey
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		raw := bytes.TrimSpace(sc.Bytes())
		if len(raw) == 0 || raw[0] != '{' {
			continue
		}
		var e event
		if err := json.Unmarshal(raw, &e); err != nil || e.Action == "" {
			continue
		}
		ok = true
		k := testKey{e.Package, e.Test}
		switch e.Action {
		case "output":
			if _, open := pending[k]; !open {
				order = append(order, k)
			}
			text := pending[k] + e.Output
			for {
				nl := strings.IndexByte(text, '\n')
				if nl < 0 {
					break
				}
				lines = append(lines, outLine{k.pkg, k.test, text[:nl], false, framed[k]})
				if passFrame(strings.TrimLeft(text[:nl], " \t")) == k.test {
					framed[k] = true
				}
				text = text[nl+1:]
			}
			pending[k] = text
		case "run":
			restart(passed, framed, k)
		case "pass", "skip":
			if e.Test != "" {
				passed[k] = true
			}
		case "fail":
			if e.Test != "" {
				passed[k] = false
			}
		}
	}
	// A last line with no newline is still a line.
	for _, k := range order {
		if rest := pending[k]; rest != "" {
			lines = append(lines, outLine{k.pkg, k.test, rest, false, framed[k]})
		}
	}
	return lines, passed, ok
}

// readText attributes each line to the test named by the last `=== RUN`,
// `=== NAME`, `=== CONT` or result line before it, inside one package; a
// package ends at its own `ok` or `FAIL` line.
//
// The go tool prints a failing test's block as
//
//	--- FAIL: TestX (0.00s)
//	    x_test.go:7: bad
//
// and with -v streams the same lines under `=== RUN`, so both attach to X.
func readText(out []byte) (lines []outLine, passed map[testKey]bool) {
	passed = map[testKey]bool{}
	topFail := map[testKey]bool{}
	// byTest lists the lines of each test, and fresh the tests that finished by a
	// column-0 FAIL since the last panic moved to the package: marking them from
	// these is linear in the output, where a scan of every line per panic was not.
	byTest := map[testKey][]int{}
	framed := map[testKey]bool{}
	var fresh []testKey
	pkg, test := "p0", ""
	n := 0
	all := strings.Split(exitset.Unmark(string(out)), "\n")
	var hdr []int
	for i, text := range all {
		trimmed := strings.TrimLeft(text, " \t")
		switch {
		// ⛔ A verdict line WITHOUT A NAME is not a verdict line, and reading one as
		// such was a false certificate. `--- PASS:` or `--- FAIL:` with nothing
		// after the colon gave `test = ""`, so `passed[{pkg, ""}]` was recorded —
		// and `panicked` asks exactly that key before deciding that a `panic:` line
		// belonging to no test killed the package. An entry reading true there
		// SUPPRESSED a package-level panic (a `go test -timeout` expiry, a panic in
		// a goroutine the code started) and the sweep answered `caught`.
		//
		// ⭐ It is reachable from the most ordinary output there is, not only from a
		// fuzzer. Two shapes, both measured in panic_test.go:
		//
		//   - A UNIFIED-DIFF HEADER. `--- Expected` is what every failed testify
		//     assert.Equal prints: testify sets difflib's FromFile to "Expected"
		//     (assert/assertions.go:1965 at v1.12.1, unchanged since v1.3.0) and
		//     difflib writes it as `--- %s` (difflib.go:589). It carries no colon,
		//     so the arm below indexed from -1+1 == 0, read the whole line, and
		//     registered a test NAMED `---` as having passed. Every later line was
		//     filed under that name, so a real panic became the output of something
		//     that passed and the verdict was `caught`.
		//   - A TRUNCATED VERDICT. The FAIL arm needs the trailing space of
		//     `"--- FAIL: "`, so a line cut to `--- FAIL:` falls through to the arm
		//     below and marks a FAILING test as having PASSED. Output is truncated
		//     for ordinary reasons: a process killed mid-write, a long line
		//     test2json delivers in fragments.
		//
		// Found by FuzzReadersKeepAVerdictAboutATest, which reduced it to `--- :`;
		// that input is committed under testdata/fuzz/.
		//
		// `test` is deliberately LEFT UNCHANGED rather than cleared: a `--- ` line
		// with no name is something a test PRINTED, so the lines after it still
		// belong to that test. Which is also the safe direction — the lines of a
		// test that panicked are never read as assertions.
		case strings.HasPrefix(trimmed, "--- FAIL: "):
			if name := firstField(strings.TrimPrefix(trimmed, "--- FAIL: ")); name != "" {
				test = name
				passed[testKey{pkg, test}] = false
				// Only a column-0 line is the test's own verdict: a child `go test`
				// logged through t.Log prints an indented one, which names no test of
				// this package that finished.
				if k := (testKey{pkg, test}); strings.HasPrefix(text, "--- FAIL: ") && !topFail[k] {
					topFail[k] = true
					fresh = append(fresh, k)
				}
			}
		case strings.HasPrefix(trimmed, "--- "):
			// PASS and SKIP: the lines around it belong to a test that did not fail.
			if c := strings.IndexByte(trimmed, ':'); c >= 0 {
				if name := firstField(trimmed[c+1:]); name != "" {
					test = name
					passed[testKey{pkg, test}] = true
					framed[testKey{pkg, test}] = true
				}
			}
		case strings.HasPrefix(text, "=== "):
			f := strings.Fields(text)
			if len(f) >= 3 {
				test = f[2]
				restart(passed, framed, testKey{pkg, test})
			}
			// ⛔ A COLUMN-0 `panic:` AFTER A `--- FAIL:` BLOCK IS NOT NECESSARILY THAT
			// TEST'S. testing prints a failing test's block indented (testing.go,
			// report and flushToParent), so a column-0 line ends it. Without -v there
			// is no `=== RUN` for the next test, so a panic of code no test announced
			// (a goroutine a later test started) was filed under the last test named,
			// which `panicked` tainted and `decide` discarded: `caught by PANIC` where
			// `go test -json` said caught (go-vcs/gitproto refs_files.go:94).
			//
			// A test that panics ITSELF prints the same shape (doPanic flushes its
			// `--- FAIL:` block, then re-panics), so position cannot tell them apart;
			// the trace can: the panic of a test passes through testing.tRunner.func1.
			// Ambiguity resolves to PANIC: only a trace that shows no such frame moves
			// the panic to the package.
		case opensCrash(text) && failed(topFail, pkg, test) && !testOwnsPanic(all[nextHeader(all, &hdr, i+1):]):
			for _, k := range fresh {
				for _, j := range byTest[k] {
					lines[j].finished = true
				}
			}
			fresh = nil
			test = ""
		case endsPackage(text):
			// The summary line is the package's own, and the next lines are the
			// next package's.
			lines = append(lines, outLine{pkg: pkg, text: text})
			n++
			pkg, test = "p"+strconv.Itoa(n), ""
			fresh = nil
			continue
		}
		if test != "" {
			k := testKey{pkg, test}
			byTest[k] = append(byTest[k], len(lines))
		}
		lines = append(lines, outLine{pkg: pkg, test: test, text: text, after: framed[testKey{pkg, test}]})
	}
	return lines, passed
}

// failed is whether the test printed a column-0 `--- FAIL:` line of its own.
func failed(topFail map[testKey]bool, pkg, test string) bool {
	return topFail[testKey{pkg, test}]
}

// isGoroutineHeader is whether the line opens a goroutine block of a trace.
func isGoroutineHeader(l string) bool {
	return strings.HasPrefix(l, "goroutine ") && strings.HasSuffix(strings.TrimSpace(l), "]:")
}

// nextHeader is the index of the first goroutine header at or after from, or
// len(all) when there is none. The table is built once per output, so asking at
// every `panic:` line is linear in the output, not quadratic.
func nextHeader(all []string, table *[]int, from int) int {
	if *table == nil {
		t := make([]int, len(all)+1)
		t[len(all)] = len(all)
		for i := len(all) - 1; i >= 0; i-- {
			t[i] = t[i+1]
			if isGoroutineHeader(all[i]) {
				t[i] = i
			}
		}
		*table = t
	}
	return (*table)[from]
}

// testOwnsPanic is whether the panic that starts the lines before `rest` came
// through a test's own runner: the first goroutine block after it holds a
// testing.tRunner.func1 frame. Only a header whose block shows no such frame is
// NOT a test's; a trace with no header at all, or a header with no frame under
// it (nothing to show it is not the test's), stays with the test.
func testOwnsPanic(rest []string) bool {
	in := false
	frames := 0
	for _, l := range rest {
		switch {
		case !in:
			in = isGoroutineHeader(l)
		case strings.TrimSpace(l) == "":
			return frames == 0
		case isOwnRunnerFrame(l):
			return true
		case strings.Contains(l, "(") || strings.HasPrefix(l, "\t"):
			// A function line or its file line; the summary `FAIL\tpkg` that follows a
			// trace with no blank line between is neither.
			frames++
		}
	}
	return !in || frames == 0
}

// isOwnRunnerFrame is whether the frame line belongs to the runner that
// printed a test's FAIL block and then panicked again: tRunner for a test,
// fRunner for a fuzz test (testing/fuzz.go doPanic), the example runner for an
// example (testing/example.go processRunResult).
func isOwnRunnerFrame(l string) bool {
	return strings.HasPrefix(l, "testing.tRunner.func1") ||
		strings.HasPrefix(l, "testing.fRunner.func1") ||
		strings.HasPrefix(l, "testing.(*InternalExample).processRunResult") ||
		strings.HasPrefix(l, "testing.runExample.")
}

func endsPackage(line string) bool {
	return strings.HasPrefix(line, "FAIL\t") || strings.HasPrefix(line, "ok  \t") || strings.HasPrefix(line, "ok\t")
}

func firstField(s string) string {
	name, _, _ := strings.Cut(strings.TrimSpace(s), " ")
	return name
}
