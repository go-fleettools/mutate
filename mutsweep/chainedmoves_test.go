package main

import (
	"strings"
	"testing"
	"time"
)

// Re-review of #95 at 109aa56: a function moved twice across files the push
// deletes (rng.go -> rng2.go -> rng3.go), its guard then moved into a helper
// nothing calls whose line a sweep records, was answered: headNames followed ONE
// hop of follow's moves, so the head's name was never found, the call check was
// skipped and the uncalled helper answered for the guard it never receives.
// main refuses the same push as unread.

// chainMove is a commit that writes to and deletes from, in one commit.
func chainMove(t *testing.T, work, from, to, src string) {
	t.Helper()
	ciPut(t, work, to, src)
	gitIn(t, work, "rm", "-q", "--", from)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", "move "+from+" to "+to)
}

// chainedRepo is a branch that wrote rng.go (guard swept), moved its function to
// rng2.go and then to rng3.go, deleting each file, the last name being last, and
// moved the loop into a helper nothing calls. It returns the repo, the head's text
// and the line of the helper's guard.
func chainedRepo(t *testing.T, second, last string) (work, head string, line int) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work = removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": rngInline})
	ciSweep(t, work, "rng.go", rngInline)
	ciClean(t, "rng.go", rngInline)
	chainMove(t, work, "rng.go", "rng2.go", strings.ReplaceAll(rngInline, "rndrWord", second))
	head = rngHead + "func " + last + "() uint64 {\n\tv, _ := read_rndr()\n\treturn v\n}\n\n" + rngSig + rngLoop + "\tpanic(\"halting\")\n}\n"
	chainMove(t, work, "rng2.go", "rng3.go", head)
	line = strings.Count(head[:strings.Index(head, "\tfor i")], "\n") + 2
	return work, head, line
}

func TestAFunctionMovedTwiceAcrossDeletedFilesStillNeedsToCallTheHelper(t *testing.T) {
	for name, names := range map[string][2]string{
		"renamed twice, in new files": {"rndrWordX", "rndrWordY"},
		"only the files move":         {"rndrWord", "rndrWord"},
	} {
		t.Run(name, func(t *testing.T) {
			work, head, line := chainedRepo(t, names[0], names[1])
			if v := judged(t, work); len(v.refused["rng3.go"]) == 0 {
				t.Fatalf("control: the helper's guard is not asked for a sweep: %+v", v)
			}
			if err := storeRecord(record{SHA256: contentKey([]byte(head)), File: "rng3.go", Lines: []int{line}, At: time.Now()}); err != nil {
				t.Fatal(err)
			}
			if got := removedOf(judged(t, work)); len(got) == 0 {
				t.Errorf("%s calls nothing, yet a sweep of the uncalled helper's line %d answered its lost guard", names[1], line)
			}
		})
	}
}

// Round 2 of the re-review of #95: a function moved INTACT to a file that holds
// another uncalled function (the move of a file of two exported functions, one
// renamed or not) was refused: the heir of the destination was taken for where the
// function went. main accepts it. The guards sit in the function that moved.
func TestAFunctionMovedIntactBesideAnUncalledOneIsAnsweredByItsSweep(t *testing.T) {
	// Any neighbour nothing calls, of the signature of the moved function or not.
	for name, nb := range map[string]string{"getter": "func Getter() int { return 1 }", "same signature": "func Other() uint64 { return 1 }"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(recordsEnv, t.TempDir())
			work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": rngInline})
			ciSweep(t, work, "rng.go", rngInline)
			ciClean(t, "rng.go", rngInline)
			moved := rngInline + "\n" + nb + "\n"
			chainMove(t, work, "rng.go", "rng3.go", moved)
			ciClean(t, "rng3.go", moved)
			if got := removedOf(judged(t, work)); len(got) != 0 {
				t.Errorf("a function moved as it was, with a neighbour nothing calls, was refused: %q", got)
			}
		})
	}
	// Renamed too, it is main's rule: an heir in the file, refused unless it calls it.
	t.Run("renamed is not intact", func(t *testing.T) {
		t.Setenv(recordsEnv, t.TempDir())
		work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": rngInline})
		ciSweep(t, work, "rng.go", rngInline)
		ciClean(t, "rng.go", rngInline)
		moved := strings.ReplaceAll(rngInline, "rndrWord", "RndrWordY") + "\nfunc Getter() int { return 1 }\n"
		chainMove(t, work, "rng.go", "rng3.go", moved)
		ciClean(t, "rng3.go", moved)
		if got := removedOf(judged(t, work)); len(got) == 0 {
			t.Errorf("a renamed function beside an uncalled one was accepted")
		}
	})
}

// Review of #95 at 7e47d74 and b7e94f4: the guarded function is renamed as it was
// and left dead, while a new function with no guard takes its place, of whatever
// signature. The guard is held by a function nothing calls: refused, as main does.
// Moved with its file (rng.go deleted) too; a replacement that calls the old one is
// no hole.
func TestAnIntactRenameBesideAnUnguardedReplacementIsRefused(t *testing.T) {
	old := strings.ReplaceAll(rngInline, "rndrWord", "rndrWordOld")
	// The replacement's signature does not matter: one token off the old one (a named
	// result, a variadic parameter, an alias) is still a function nothing calls.
	replacements := map[string]string{}
	for _, sig := range []string{"() uint64", "() (v uint64)", "() (uint64)", "(_ int) uint64", "(_ ...int) uint64", "( /* x */ ) uint64"} {
		replacements["signature "+sig] = "\nfunc RndrWord" + sig + " {\n\tw, _ := read_rndr()\n\treturn uint64(w)\n}\n"
	}
	replacements["alias result"] = "\ntype word = uint64\n\nfunc RndrWord() word {\n\tw, _ := read_rndr()\n\treturn word(w)\n}\n"
	// Called only by a function nothing calls: still no caller reaches the old one.
	replacements["called only by an uncalled Use"] = "\nfunc RndrWord() uint64 {\n\tw, _ := read_rndr()\n\treturn uint64(w)\n}\n\nfunc Use() uint64 { return RndrWord() }\n"
	for rname, repl := range replacements {
		for name, move := range map[string]bool{"same file": false, "file moved": true} {
			t.Run(name+" "+rname, func(t *testing.T) { intactDeadCopy(t, old, repl, move) })
		}
	}
	t.Run("the replacement calls the old one", func(t *testing.T) {
		t.Setenv(recordsEnv, t.TempDir())
		work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": rngInline})
		ciSweep(t, work, "rng.go", rngInline)
		ciClean(t, "rng.go", rngInline)
		head := old + "\nfunc RndrWord() uint64 {\n\treturn rndrWordOld()\n}\n"
		ciCommit(t, work, "rng.go", head)
		ciClean(t, "rng.go", head)
		if got := removedOf(judged(t, work)); len(got) != 0 {
			t.Errorf("refused though the replacement calls the old function: %q", got)
		}
	})
}

func intactDeadCopy(t *testing.T, old, repl string, move bool) {
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": rngInline})
	ciSweep(t, work, "rng.go", rngInline)
	ciClean(t, "rng.go", rngInline)
	file := "rng.go"
	if move {
		file = "rng3.go"
		chainMove(t, work, "rng.go", file, old+repl)
	} else {
		ciCommit(t, work, file, old+repl)
	}
	ciClean(t, file, old+repl)
	if got := removedOf(judged(t, work)); len(got) == 0 {
		t.Errorf("a guard left in a dead copy was accepted")
	}
}

// A function whose shape is unknown (a package-level entry has none) is never moved
// intact: "" == "" must not count.
func TestAnUnknownShapeIsNeverIntact(t *testing.T) {
	at := map[string][]place{"id": {{}}}
	chrono := []state{{}, {"a.go\x00old": at}, {"a.go\x00new": at}}
	var intact []bool
	follow(chrono, func(name, old string, ok bool) bool {
		intact = append(intact, ok)
		return false
	})
	if len(intact) != 1 || intact[0] {
		t.Errorf("intact = %v, want [false]", intact)
	}
}

func TestShapeOfAFunctionWithNoPlaceIsEmpty(t *testing.T) {
	if got := shapeOf(nil); got != "" {
		t.Errorf("shapeOf(nil) = %q", got)
	}
}

// headNames follows the moves to a fixed point, the latest first as follow records
// them, and ends on a cycle.
func TestHeadNamesFollowsMovesTransitivelyAndStopsOnACycle(t *testing.T) {
	g := &callGraph{fns: map[string]*fnRefusals{"c.go\x00C": {}}}
	moves := [][2]string{{"c.go\x00C", "b.go\x00B"}, {"b.go\x00B", "a.go\x00A"}}
	if got := headNames(g, moves, "a.go\x00A"); len(got) != 1 || got[0] != "c.go\x00C" {
		t.Errorf("headNames(A) = %q, want the head's C", got)
	}
	cycle := [][2]string{{"b.go\x00B", "a.go\x00A"}, {"a.go\x00A", "b.go\x00B"}}
	g = &callGraph{fns: map[string]*fnRefusals{"b.go\x00B": {}}}
	if got := headNames(g, cycle, "a.go\x00A"); len(got) != 1 || got[0] != "b.go\x00B" {
		t.Errorf("headNames over a cycle = %q", got)
	}
}
