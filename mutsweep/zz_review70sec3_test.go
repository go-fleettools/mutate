package main

import (
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Security review (round 3) of #70 at b61110f. Witnesses, not pushed.
//
// Every case is the same push: the branch wrote rndrWord with its retry guard and
// swept it (rngInline), then committed a head in which rndrWord no longer refuses
// a failed read. Another function holds a guard, and a sweep of the head's bytes
// holds that guard's line. The question each time: does that guard answer for the
// one rndrWord lost, although rndrWord never runs it?

const (
	r3Head   = "package g\n\nimport \"os\"\n\nvar _ = os.Getenv\n\nconst rndrRetries = 10\n\nfunc read_rndr() (uint64, bool) { return 0, true }\n\n"
	r3Helper = rngSig + rngLoop + "\tpanic(\"halting\")\n}\n"
	r3NoLoop = "\tv, _ := read_rndr()\n\treturn v\n}\n\n"
)

// r3Judge commits files over the swept rngInline, checks the push is refused,
// files a sweep of the first guard of the function key of file swept, and returns
// what the push is then said to remove.
func r3Judge(t *testing.T, files map[string]string, swept, key string) []string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": rngInline})
	ciSweep(t, work, "rng.go", rngInline)
	ciClean(t, "rng.go", rngInline)
	for name, src := range files {
		if name != "rng.go" {
			ciPut(t, work, name, src)
		}
	}
	ciCommit(t, work, "rng.go", files["rng.go"])
	if got := removedOf(judged(t, work)); len(got) == 0 {
		t.Fatalf("control: nothing refused before any sweep of the other guard")
	}
	fns, err := funcsOf(".", swept, []byte(files[swept]))
	if err != nil || fns[key] == nil || len(fns[key].refs) != 1 {
		t.Fatalf("fixture: %s of %s holds no single guard (%v)", key, swept, err)
	}
	if err := storeRecord(record{SHA256: contentKey([]byte(files[swept])), File: swept, Lines: []int{fns[key].refs[0].line}, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	v := judged(t, work)
	if len(v.unread) != 0 || len(v.failed) != 0 {
		t.Logf("unread %q failed %q", v.unread, v.failed)
	}
	return removedOf(v)
}

// F1. The helper holds the guard in a file ONE platform builds. On every other
// platform rndrWord calls a retryRNDR that checks nothing: the refusal is gone
// there, and the copy that answers is not in that build.
func TestReview70R3AHelperOfAnotherPlatformDoesNotAnswer(t *testing.T) {
	got := r3Judge(t, map[string]string{
		"rng.go":         rngHead + rngCaller,
		"rng_windows.go": "package g\n\n" + r3Helper,
		"rng_other.go":   "//go:build !windows\n\npackage g\n\n" + rngSig + "\tv, _ := read()\n\treturn v\n}\n",
	}, "rng_windows.go", "retryRNDR")
	if len(got) == 0 {
		t.Errorf("rndrWord lost its refusal wherever rng_windows.go is not built, and the windows copy answered for it")
	}
}

// F2. A call of another package's function, os.Getenv, is read as a call of every
// METHOD named Getenv of this package. rndrWord calls no method.
func TestReview70R3ACallOfAnotherPackageIsNotACallOfAMethodOfThatName(t *testing.T) {
	head := r3Head + "type src struct{}\n\nfunc (src) Getenv(read func() (uint64, bool)) uint64 {\n" + rngLoop + "\tpanic(\"halting\")\n}\n\n" +
		"func rndrWord() uint64 {\n\t_ = os.Getenv(\"X\")\n" + r3NoLoop
	if got := r3Judge(t, map[string]string{"rng.go": head}, "rng.go", "src.Getenv"); len(got) == 0 {
		t.Errorf("a method nothing calls answered, because rndrWord calls os.Getenv")
	}
}

// F3. The name called is a local variable or a parameter that shadows the helper.
func TestReview70R3ACallOfALocalThatShadowsTheHelperIsNotACallOfIt(t *testing.T) {
	for name, caller := range map[string]string{
		"a local":     "func rndrWord() uint64 {\n\tretryRNDR := func(func() (uint64, bool)) uint64 { return 0 }\n\treturn retryRNDR(read_rndr)\n}\n\n",
		"a parameter": "func rndrWord() uint64 { return rndrWith(func(func() (uint64, bool)) uint64 { return 0 }) }\n\nfunc rndrWith(retryRNDR func(func() (uint64, bool)) uint64) uint64 {\n\treturn retryRNDR(read_rndr)\n}\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got := r3Judge(t, map[string]string{"rng.go": rngHead + caller + r3Helper}, "rng.go", "retryRNDR"); len(got) == 0 {
				t.Errorf("the helper nothing calls answered: the call is of a variable of its name")
			}
		})
	}
}

// F4. The call is spelled where it never runs: under a condition the gate itself
// reads as never true (alwaysFalse), or in a function literal nothing invokes.
func TestReview70R3ACallThatNeverRunsIsNotACall(t *testing.T) {
	for name, caller := range map[string]string{
		"under if false":       "func rndrWord() uint64 {\n\tif false {\n\t\treturn retryRNDR(read_rndr)\n\t}\n" + r3NoLoop,
		"in an unused literal": "func rndrWord() uint64 {\n\t_ = func() uint64 { return retryRNDR(read_rndr) }\n" + r3NoLoop,
	} {
		t.Run(name, func(t *testing.T) {
			if got := r3Judge(t, map[string]string{"rng.go": rngHead + caller + r3Helper}, "rng.go", "retryRNDR"); len(got) == 0 {
				t.Errorf("a helper that is never run answered for the guard rndrWord lost")
			}
		})
	}
}

// F5. The helper IS called, and its guard asks another question: only the tokens
// of its body are those of the guard that is gone. The base side asks a callee for
// the CONDITION (newCallee); the swept side takes either.
func TestReview70R3AHelperThatAsksAnotherQuestionDoesNotAnswer(t *testing.T) {
	head := rngHead + rngCaller + rngSig + "\tval, _ := read()\n\tif rndrRetries > 100 {\n\t\treturn val\n\t}\n\treturn val\n}\n"
	if got := r3Judge(t, map[string]string{"rng.go": head}, "rng.go", "retryRNDR"); len(got) == 0 {
		t.Errorf("a failed read is no longer refused, and `if rndrRetries > 100` answered for `if ok`")
	}
}

// r3Wide is n functions that each hold one guard (was), or that each call C0 in
// its place beside a C0 that spells `calls` calls and an H nothing calls that
// holds the guard, unswept (head).
func r3Wide(n, calls int, was bool) string {
	var b strings.Builder
	b.WriteString("package g\n\nimport \"errors\"\n\nvar _ = errors.New\n")
	guard := "\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n"
	for i := range n {
		b.WriteString("\nfunc F" + strconv.Itoa(i) + "(x int) error {\n")
		if was {
			b.WriteString(guard)
		} else {
			b.WriteString("\tC0(x)\n")
		}
		b.WriteString("\treturn nil\n}\n")
	}
	if !was {
		b.WriteString("\nfunc C0(x int) {\n" + strings.Repeat("\tC0(x)\n", calls) + "}\n")
		b.WriteString("\nfunc H(x int) error {\n" + guard + "\treturn nil\n}\n")
	}
	return b.String()
}

func r3WideJudge(t *testing.T, n, calls int) (uint64, time.Duration) {
	t.Helper()
	was, head := r3Wide(n, calls, true), r3Wide(n, calls, false)
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"big.go": was})
	ciSweep(t, work, "big.go", was)
	ciClean(t, "big.go", was)
	ciCommit(t, work, "big.go", head)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	v := judged(t, work)
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	if len(v.removed) != n || len(v.unread) != 0 {
		t.Fatalf("n=%d: %d removed (unread %q), want %d", n, len(v.removed), v.unread, n)
	}
	return after.Mallocs - before.Mallocs, took
}

// F6. callGraph.calls walks what a function reaches once per function that lost a
// guard, and every call spelled on the way costs a string and a lookup: the work
// is (functions that lost a guard) x (calls of the file), counted against nothing.
// A push twice as large must not cost four times as much. Allocations, not
// seconds: they are exact on a loaded host.
func TestReview70R3TwiceThePushIsNotFourTimesTheCallWalk(t *testing.T) {
	small, _ := r3WideJudge(t, 200, 10000)
	large, took := r3WideJudge(t, 400, 20000)
	ratio := float64(large) / float64(small)
	t.Logf("allocations: %d for 200 functions and 10000 calls, %d for 400 and 20000 (x%.2f); the larger took %v", small, large, ratio, took)
	if ratio > 3 {
		t.Errorf("twice the push cost %.2f times the allocations: the call walk is quadratic and unbounded", ratio)
	}
}

// The same at a size one file of a push can hold. Printed, never asserted.
func TestReview70R3PrintsWhatAWideCallWalkTakes(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	for _, c := range [][2]int{{1000, 10}, {1000, 100000}, {2000, 10}, {2000, 200000}} {
		m, took := r3WideJudge(t, c[0], c[1])
		t.Logf("%d functions, %d calls: %d allocations, %v", c[0], c[1], m, took)
	}
}
