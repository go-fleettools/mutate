package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Round-8 security review, of #65 at f4d697d5: probes of gains (fresh, owed).

var r8Bare = "package g\n\nfunc O(with *int) error {\n\treturn nil\n}\n"

// r8Start is gainsStart (ledgergains_test.go), kept here so that this file also
// builds at cc0f757: the branch rewrites the condition of the base's guard of O
// in a first commit, swept, and the ledger holds it under O.
func r8Start(t *testing.T) string {
	t.Helper()
	work := r5Repo(t)
	ciPut(t, work, "o.go", r7Tightened)
	ciSweep(t, work, "o.go", r7Tightened)
	ciCommit(t, work, "o.go", r7Tightened)
	ciWant(t, judged(t, work))
	return work
}

// The branch tightens the base's guard of O, swept (gainsStart). Its next commit
// renames O and puts the BASE's condition back: the tightened refusal is gone,
// and what stands under the new name is the base's own guard. o.go is swept
// clean, as the fleet does. The base's guard, renamed, must not answer.
func TestR8ABaseGuardRewrittenThenRenamedBackDoesNotAnswer(t *testing.T) {
	work := r8Start(t)
	ciClean(t, "o.go", r6Renamed)
	ciCommit(t, work, "o.go", r6Renamed)
	if got := r7Log(t, work); !slices7(got, "o.go:O  if with == nil || *with < 0") {
		t.Errorf("the guard O lost is not refused: %q", got)
	}
}

// Control: the same push without the rename. The base's guard put back under
// its own name answers nothing.
func TestR8ControlABaseGuardRewrittenThenPutBack(t *testing.T) {
	work := r8Start(t)
	ciClean(t, "o.go", r5Base)
	ciCommit(t, work, "o.go", r5Base)
	if got := r7Log(t, work); !slices7(got, "o.go:O  if with == nil || *with < 0") {
		t.Errorf("the guard O lost is not refused: %q", got)
	}
}

// Control: the rename, o.go not swept.
func TestR8ControlABaseGuardRewrittenThenRenamedBackUnswept(t *testing.T) {
	work := r8Start(t)
	ciCommit(t, work, "o.go", r6Renamed)
	if got := r7Log(t, work); !slices7(got, "o.go:O  if with == nil || *with < 0") {
		t.Errorf("the guard O lost is not refused: %q", got)
	}
}

// The same with the function moved to another file under its own name.
func TestR8ABaseGuardRewrittenThenMovedBackDoesNotAnswer(t *testing.T) {
	work := r8Start(t)
	if err := os.Remove(filepath.Join(work, "o.go")); err != nil {
		t.Fatal(err)
	}
	ciClean(t, "p.go", r5Base)
	ciCommit(t, work, "p.go", r5Base)
	if got := r7Log(t, work); !slices7(got, "o.go:O  if with == nil || *with < 0") {
		t.Errorf("the guard O lost is not refused: %q", got)
	}
}

// Probe: O stays, bare, and the base's guard stands in a new function, swept.
func TestR8ProbeRewrittenThenTheBaseGuardInANewFunction(t *testing.T) {
	work := r8Start(t)
	ciPut(t, work, "t.go", r7Three)
	ciClean(t, "t.go", r7Three)
	ciCommit(t, work, "o.go", r8Bare)
	r7Log(t, work)
}
