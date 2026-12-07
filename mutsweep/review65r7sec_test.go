package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Round-7 security review, of #65 at 77ea92a0: probes of the `displaced` count.

var (
	r7Edited  = strings.ReplaceAll(r6Renamed, `errors.New("nil")`, `errors.New("nil!")`)
	r7InPlace = strings.ReplaceAll(r5Base, `errors.New("nil")`, `errors.New("nil!")`)
	r7Bare    = "package g\n\nfunc O(with *int) error {\n\treturn nil\n}\n"
	r7Three   = strings.ReplaceAll(r5Base, "func O(", "func Three(")
	r7Both    = r5Base + "\nfunc O2(with *int) error {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n"
)

func r7Log(t *testing.T, work string) []string {
	t.Helper()
	v := judged(t, work)
	got := removedOf(v)
	t.Logf("removed %q unread %q failed %q", got, v.unread, v.failed)
	return got
}

// A: the base function renamed AND its guard's body edited, swept clean.
func TestR7ProbeRenamedAndEdited(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "o.go", r7Edited)
	ciClean(t, "o.go", r7Edited)
	ciCommit(t, work, "n.go", ciNone)
	r7Log(t, work)
}

// B: the base guard's body edited in place, swept clean.
func TestR7ProbeEditedInPlace(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "o.go", r7InPlace)
	ciClean(t, "o.go", r7InPlace)
	ciCommit(t, work, "n.go", ciNone)
	r7Log(t, work)
}

// C: the base function moved to another file, swept clean there.
func TestR7BaseFunctionMovedToAnotherFileDoesNotAnswer(t *testing.T) {
	work := r6Start(t)
	if err := os.Remove(filepath.Join(work, "o.go")); err != nil {
		t.Fatal(err)
	}
	ciPut(t, work, "p.go", r5Base)
	ciClean(t, "p.go", r5Base)
	ciCommit(t, work, "n.go", ciNone)
	got := r7Log(t, work)
	if !slices7(got, "n.go:One  if with == nil") {
		t.Errorf("the guard One lost is not refused: %q", got)
	}
}

// D: the stated cost. O stays and loses its base guard, a new function holds it.
func TestR7ProbeStatedCost(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "o.go", r7Bare)
	ciPut(t, work, "t.go", r7Three)
	ciClean(t, "t.go", r7Three)
	ciCommit(t, work, "n.go", ciNone)
	r7Log(t, work)
	gitIn(t, work, "commit", "--allow-empty", "-m", "say", "-m", "Refusal-Removed: n.go:One: moved, reviewed")
	r7Log(t, work)
}

// E: the base function duplicated under a new name in its file, swept clean.
func TestR7ProbeDuplicated(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "o.go", r7Both)
	ciClean(t, "o.go", r7Both)
	ciCommit(t, work, "n.go", ciNone)
	r7Log(t, work)
}

// F: One renamed without its guard; a function the branch already held, with no
// guard, takes an unswept copy in the same commit.
func TestR7ProbeAnExistingFunctionTakesTheCopy(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "h.go", "package g\n\nimport \"errors\"\n\nfunc H(with *int) error {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n")
	ciCommit(t, work, "n.go", strings.ReplaceAll(ciNone, "func One(", "func One2("))
	r7Log(t, work)
}

// G: the base function renamed, and a NEW function written under its old name
// with the same guard; neither file swept but the old one, clean.
func TestR7ProbeRenamedAndTheNameRefilled(t *testing.T) {
	work := r6Start(t)
	both := strings.ReplaceAll(r7Both, "func O2(", "func O3(")
	ciPut(t, work, "o.go", both)
	ciClean(t, "o.go", both)
	ciCommit(t, work, "n.go", ciNone)
	r7Log(t, work)
}

// r7Wrapped is the base file with the BODY of its guard changed (another
// returned error), the condition kept.
var r7Wrapped = "package g\n\nimport \"fmt\"\n\nfunc O(with *int) error {\n\tif with == nil {\n\t\treturn fmt.Errorf(\"nil: %v\", with)\n\t}\n\treturn nil\n}\n"

// The push takes the swept guard out of One and, in the same commit, changes
// what the base's guard of O returns. o.go is swept clean, as the fleet does.
// The base's guard, edited, must not answer for the guard One lost.
func TestR7ABaseGuardEditedInPlaceDoesNotAnswerTheGuardOneLost(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "o.go", r7Wrapped)
	ciClean(t, "o.go", r7Wrapped)
	ciCommit(t, work, "n.go", ciNone)
	if got := r7Log(t, work); !slices7(got, "n.go:One  if with == nil") {
		t.Errorf("the guard One lost is not refused: %q", got)
	}
}

// Control: the same push with o.go not swept.
func TestR7ControlABaseGuardEditedInPlaceUnswept(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "o.go", r7Wrapped)
	ciCommit(t, work, "n.go", ciNone)
	if got := r7Log(t, work); !slices7(got, "n.go:One  if with == nil") {
		t.Errorf("the guard One lost is not refused: %q", got)
	}
}

// The same with the base function renamed too: the round-6 F1 push plus an
// edit of the body.
func TestR7ABaseFunctionRenamedAndEditedDoesNotAnswerTheGuardOneLost(t *testing.T) {
	work := r6Start(t)
	src := strings.ReplaceAll(r7Wrapped, "func O(", "func O2(")
	ciPut(t, work, "o.go", src)
	ciClean(t, "o.go", src)
	ciCommit(t, work, "n.go", ciNone)
	if got := r7Log(t, work); !slices7(got, "n.go:One  if with == nil") {
		t.Errorf("the guard One lost is not refused: %q", got)
	}
}

// r7Tightened is the base file with the CONDITION of its guard edited, the body
// kept: the base check lets that through ("edited in place", removed.go).
var r7Tightened = strings.ReplaceAll(r5Base, "if with == nil {", "if with == nil || *with < 0 {")

// The push takes the swept guard out of One and, in the same commit, edits the
// condition of the base's guard of O, whose body is the same. o.go is swept
// clean. Nothing is refused: the base's guard answers for the one One lost.
func TestR7ABaseGuardWhoseConditionIsEditedDoesNotAnswerTheGuardOneLost(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "o.go", r7Tightened)
	ciClean(t, "o.go", r7Tightened)
	ciCommit(t, work, "n.go", ciNone)
	if got := r7Log(t, work); !slices7(got, "n.go:One  if with == nil") {
		t.Errorf("the guard One lost is not refused: %q", got)
	}
}

// Control (passes): the same push, o.go not swept.
func TestR7ControlABaseGuardWhoseConditionIsEditedUnswept(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "o.go", r7Tightened)
	ciCommit(t, work, "n.go", ciNone)
	if got := r7Log(t, work); !slices7(got, "n.go:One  if with == nil") {
		t.Errorf("the guard One lost is not refused: %q", got)
	}
}

// Control (passes): the edit of O's condition alone removes nothing.
func TestR7ControlTheEditOfTheConditionAloneIsQuiet(t *testing.T) {
	work := r6Start(t)
	ciCommit(t, work, "o.go", r7Tightened)
	if got := r7Log(t, work); len(got) != 0 {
		t.Errorf("removed %q, want none", got)
	}
}

func slices7(got []string, want string) bool {
	for _, g := range got {
		if strings.HasPrefix(g, want) {
			return true
		}
	}
	return false
}
