package exitset

import "testing"

// -v=test2json marks testing's own lines; a failed test read no evidence there.
func TestTheMarkersOfTest2JSONAreReadThrough(t *testing.T) {
	const failed = "\x16=== RUN   TestA\n\x16--- FAIL: TestA (0.00s)\n\x16FAIL\n"
	if !ShowsFailure([]byte(failed)) {
		t.Error("a marked --- FAIL: is no evidence")
	}
	if !ShowsFailure([]byte("tail\x16--- FAIL: TestA (0.00s)\n")) {
		t.Error("a --- FAIL: behind an unfinished line is no evidence")
	}
	// Written in two parts, as a stream arrives.
	c := &Capped{Head: 64, Tail: 64}
	c.Write([]byte("x\n\x16"))
	c.Write([]byte("--- FAIL: TestA (0.00s)\n"))
	if !c.ShowsFailure() {
		t.Error("a marked --- FAIL: cut across two writes is no evidence")
	}
	// The kill line is followed AT ONCE by the FAIL line: no empty line between.
	if !EndedBySignal([]byte("signal: killed\n\x16FAIL\tw/a\t1.0s\n")) {
		t.Error("a kill before a marked FAIL line is not seen")
	}
}
