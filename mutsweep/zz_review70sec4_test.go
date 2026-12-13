package main

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// Security review (round 4) of #70 at fa5c83c. Witnesses, not pushed.

// r4Judge is the push of r3Judge over any swept first commit: the branch wrote
// inline in file and swept it, then committed files; a sweep of the head's bytes
// then holds the first guard of the function key of the file swept. It returns
// what the push is then said to remove.
func r4Judge(t *testing.T, file, inline string, files map[string]string, swept, key string) []string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{file: inline})
	ciSweep(t, work, file, inline)
	ciClean(t, file, inline)
	for name, src := range files {
		if name != file {
			ciPut(t, work, name, src)
		}
	}
	ciCommit(t, work, file, files[file])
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

// G1. liveCalls reads `if false` and nothing else: the same call spelled under
// any other construct that never runs is still a call of the helper.
func TestReview70R4ACallThatNeverRunsOtherwiseThanUnderIfFalse(t *testing.T) {
	call := "\t\treturn retryRNDR(read_rndr)\n"
	for name, caller := range map[string]string{
		"for false":         "func rndrWord() uint64 {\n\tfor false {\n" + call + "\t}\n" + r3NoLoop,
		"switch case false": "func rndrWord() uint64 {\n\tswitch {\n\tcase false:\n" + call + "\t}\n" + r3NoLoop,
		"after the return":  "func rndrWord() uint64 {\n\tv, _ := read_rndr()\n\treturn v\n\t_ = retryRNDR(read_rndr)\n}\n\n",
		"false &&":          "func rndrWord() uint64 {\n\t_ = false && retryRNDR(read_rndr) > 0\n" + r3NoLoop,
		"a constant false":  "const never = false\n\nfunc rndrWord() uint64 {\n\tif never {\n" + call + "\t}\n" + r3NoLoop,
	} {
		t.Run(name, func(t *testing.T) {
			if got := r4Judge(t, "rng.go", rngInline, map[string]string{"rng.go": rngHead + caller + r3Helper}, "rng.go", "retryRNDR"); len(got) == 0 {
				t.Errorf("a helper that is never run answered for the guard rndrWord lost")
			}
		})
	}
}

const (
	r4Pkg    = "package g\n\nimport \"errors\"\n\n"
	r4Guard  = "\tif n < 0 {\n\t\treturn errors.New(\"negative\")\n\t}\n"
	r4Inline = r4Pkg + "func Put(n int) error {\n" + r4Guard + "\treturn nil\n}\n"
	r4Check  = "func check(n int) error {\n" + r4Guard + "\treturn nil\n}\n"
)

// G2. The helper is called and what it returns is thrown away, or it is called
// with a value its guard never refuses: Put(-1) returned an error, and is nil now.
func TestReview70R4AHelperWhoseRefusalIsDiscardedDoesNotAnswer(t *testing.T) {
	for name, caller := range map[string]string{
		"the error is discarded":   "func Put(n int) error {\n\t_ = check(n)\n\treturn nil\n}\n\n",
		"called with a constant":   "func Put(n int) error {\n\treturn check(0)\n}\n\n",
		"called in a go statement": "func Put(n int) error {\n\tgo check(n)\n\treturn nil\n}\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got := r4Judge(t, "put.go", r4Inline, map[string]string{"put.go": r4Pkg + caller + r4Check}, "put.go", "check"); len(got) == 0 {
				t.Errorf("Put no longer refuses a negative n, and the helper whose refusal it drops answered")
			}
		})
	}
}

// r4Bomb is a file of a few hundred bytes whose type, as go/types writes it to
// name an instance, doubles with each of its n nested calls.
func r4Bomb(n int) string {
	return "package g\n\nfunc p[T any](x T) struct{ l, r T } { return struct{ l, r T }{x, x} }\n\n" +
		"var v = " + strings.Repeat("p(", n) + "0" + strings.Repeat(")", n) + "\n\n" +
		"var w = " + strings.Repeat("p(", n) + "0" + strings.Repeat(")", n) + "\n\n" +
		"var same = v == w\n"
}

func r4Cost(src string) (uint64, uint64, time.Duration) {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	callEdges(map[string][]byte{"b.go": []byte(src)})
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	return after.Mallocs - before.Mallocs, after.TotalAlloc - before.TotalAlloc, took
}

// G3. The type checker runs on the pusher's bytes with no bound of its own, in a
// hook that is killed, and so allows, at thirty seconds. Four more nested calls
// (eight bytes of source) must not cost several times the work.
func TestReview70R4FourMoreNestedCallsAreNotSeveralTimesTheTypeCheck(t *testing.T) {
	var bytesAt []uint64
	for _, n := range []int{8, 12, 16, 20} {
		src := r4Bomb(n)
		m, b, took := r4Cost(src)
		bytesAt = append(bytesAt, b)
		t.Logf("%d nested calls (%d bytes of source): %d allocations, %d bytes allocated, %v", n, len(src), m, b, took)
	}
	if ratio := float64(bytesAt[3]) / float64(bytesAt[2]); ratio > 4 {
		t.Errorf("four more nested calls cost %.1f times the bytes allocated: the type check of a pushed file is exponential and unbounded", ratio)
	}
}
