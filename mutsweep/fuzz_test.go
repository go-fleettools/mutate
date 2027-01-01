package main

import (
	"strings"
	"testing"
)

// ⛔ The classifier is a PARSER, and it had none of the fuzzing every other
// parser in the fleet gets. It reads two grammars it does not control — the plain
// output of `go test` and the test2json event stream — joins fragments across
// lines and events, indexes into the lines that follow a match, and from all that
// decides a VERDICT a CI gate acts on. Every defect it has had was found by
// hand-built fixtures, which is to say by imagining the input.
//
// These targets assert the properties that must hold for EVERY input, not the
// verdict of any one of them:
//
//  1. it answers at all — no panic, no index out of range, on arbitrary bytes;
//  2. the verdict is one of exactly two values, and the method one of two;
//  3. ⭐ it is never weaker than either reading alone: whenever the plain reader
//     or the event reader finds a panic, the verdict is PANIC. An output is read
//     both ways because a wrapper can carry events under any command and a test
//     can print an event, so neither reading may switch the other off;
//  4. promising events changes the answer only when there is none, and then the
//     answer is PANIC.
//
// ⛔ What is deliberately NOT asserted is the verdict itself. A fuzzer has no
// oracle for "is this red a panic", and writing one would mean reimplementing the
// rule beside it, so the two would agree by construction and measure nothing —
// see the fixtures in classify_test.go, which run the real go tool, for that half.
func FuzzClassify(f *testing.F) {
	// Seeds: one per shape the rule distinguishes, so the corpus starts on the
	// boundaries rather than at random. They are the committed corpus.
	for _, s := range []string{
		"",
		"\n",
		"FAIL\tx\t0.1s\nFAIL\n",
		"--- FAIL: TestA (0.00s)\n    a_test.go:7: want 1, got 2\nFAIL\n",
		"--- FAIL: TestA (0.00s)\npanic: boom\n\ngoroutine 7 [running]:\nFAIL\n",
		// The #28 shape: the word on an indented assertion line of its own test.
		"--- FAIL: TestA (0.00s)\n    a_test.go:7: empty: panic: runtime error, want err\n--- FAIL: TestB\npanic: boom\n\ngoroutine 9 [running]:\n",
		// A panic whose VALUE prints like an assertion line (review3/framepanic).
		"panic: wrap:\n    decode_test.go:12: bad header\n\ngoroutine 1 [running]:\n",
		// `goroutine ` with no trace, and a trace with no panic: each half alone.
		"panic: boom\n",
		"goroutine 7 [running]:\n",
		// test2json events, including the fragment cases.
		`{"Action":"fail","Package":"x","Test":"TestA"}`,
		`{"Action":"output","Package":"x","Test":"TestA","Output":"    a_test.go:7: want 1\n"}` + "\n" +
			`{"Action":"fail","Package":"x","Test":"TestA"}` + "\n",
		`{"Action":"output","Package":"x","Output":"pan"}` + "\n" +
			`{"Action":"output","Package":"x","Output":"ic: boom\n"}` + "\n" +
			`{"Action":"output","Package":"x","Output":"goroutine 1 [running]:\n"}` + "\n",
		// A subtest's panic filed under the parent, and a name that merely begins
		// like a parent's.
		`{"Action":"output","Package":"x","Test":"TestA","Output":"panic: boom\ngoroutine 1 [running]:\n"}` + "\n" +
			`{"Action":"fail","Package":"x","Test":"TestA/sub"}` + "\n",
		// Not JSON at all: there is no event to read.
		"{not json\n--- FAIL: TestA\n    a_test.go:7: want 1\n",
		// The printed report of an inner -v=test2json run, then a panic.
		"\x16--- FAIL: TestZ\n    z_test.go:3: boom\n\x16FAIL\npanic: boom\n\ngoroutine 1 [running]:\n",
		// A stream that is not whole: a package that never ends, a last line cut,
		// an event behind a runner's prefix, a test printing an event.
		`{"Action":"start","Package":"x"}` + "\n",
		`{"Time":"2026-01-01T00:00:00Z","Action":"out`,
		`runner: {"Time":"2026-01-01T00:00:00Z","Action":"pass","Package":"x"}` + "\n",
		`{"Action":"pass","Package":"x","Test":"TestA"}` + "\npanic: boom\n\ngoroutine 1 [running]:\n",
		// A line with no trailing newline, and a very long one.
		"--- FAIL: TestA\n    a_test.go:7: want 1",
		"--- FAIL: TestA\n    a_test.go:7: " + strings.Repeat("x", 70000) + "\npanic: boom\n\ngoroutine 1 [running]:\n",
	} {
		f.Add([]byte(s))
	}

	f.Fuzz(func(t *testing.T, out []byte) {
		v, m := classify(out, false)
		asked, mAsked := classify(out, true)

		// Exactly two verdicts come out of here. SURVIVED, HUNG and "not a
		// mutant" are decided before the output is ever read, so one of them
		// appearing would mean the classifier invented a verdict its caller
		// counts in another bucket.
		if v != caught && v != caughtByPanic {
			t.Fatalf("verdict %q is neither %q nor %q", v, caught, caughtByPanic)
		}
		if m != byText && m != byJSON {
			t.Fatalf("method %q is neither %q nor %q", m, byText, byJSON)
		}

		plain := decide(readText(out))
		lines, passed, ok := readEvents(out)
		if plain == caughtByPanic && v != caughtByPanic {
			t.Fatalf("the plain reading finds a panic and the verdict is %q", v)
		}
		if ok && decide(lines, passed) == caughtByPanic && v != caughtByPanic {
			t.Fatalf("the events hold a panic and the verdict is %q", v)
		}
		if !ok && m != byText {
			t.Fatalf("no event in the output, yet the method is %q", m)
		}
		want := v
		if !ok {
			want = caughtByPanic
		}
		if asked != want || mAsked != m {
			t.Fatalf("promised events: %q from %q, want %q from %q", asked, mAsked, want, m)
		}
	})
}

// ⛔ The two readers feed `decide`, which looks every line's (package, test) up
// in `passed` without checking what is in there. One invariant carries that
// trust: a verdict is about a TEST, so `passed` must never hold a key with an
// empty test name.
//
// It is not cosmetic. `panicked` treats a line whose test is "" as a panic
// nobody can be blamed for and taints the whole package with it
// (`killed[l.pkg] = true`) — but it reaches that branch only after asking
// `passed[testKey{l.pkg, ""}]`. An empty-named entry reading true would make a
// package-level panic look like the output of something that PASSED, and the
// strongest false reassurance this tool can give is exactly that.
func FuzzReadersKeepAVerdictAboutATest(f *testing.F) {
	for _, s := range []string{
		"=== RUN   TestA\n--- FAIL: TestA (0.00s)\n    a_test.go:7: no\nFAIL\tx\t0.1s\n",
		"ok  \tx\t0.1s\nFAIL\ty\t0.2s\n",
		`{"Action":"output","Package":"x","Test":"TestA","Output":"hi\n"}` + "\n" +
			`{"Action":"pass","Package":"y","Test":"TestA"}` + "\n",
		`{"Action":"skip","Package":"x","Test":"TestA"}` + "\n",
		"",
	} {
		f.Add([]byte(s))
	}

	f.Fuzz(func(t *testing.T, out []byte) {
		check := func(name string, passed map[testKey]bool) {
			for k, v := range passed {
				if k.test == "" {
					t.Fatalf("%s: passed holds an entry with no test name (package %q, value %v): a package-level panic would read as the output of something that passed", name, k.pkg, v)
				}
			}
		}
		_, textPassed := readText(out)
		check("text", textPassed)

		if _, eventPassed, ok := readEvents(out); ok {
			check("events", eventPassed)
		}
	})
}
