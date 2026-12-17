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
}

// Review of #95 at 7e47d74 and b7e94f4: the guarded function is renamed as it was
// and left dead, while a new function with no guard takes its place, of whatever
// signature. The guard is held by a function nothing calls: refused, as main does,
// while rng.go stays. The same push with rng.go DELETED and the dead copy moved to
// another file is accepted, at this head and at main (a known blind spot, filed);
// no test here covers it. A replacement that calls the old one is no hole.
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
		t.Run(rname, func(t *testing.T) { intactDeadCopy(t, old, repl) })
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

func intactDeadCopy(t *testing.T, old, repl string) {
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": rngInline})
	ciSweep(t, work, "rng.go", rngInline)
	ciClean(t, "rng.go", rngInline)
	ciCommit(t, work, "rng.go", old+repl)
	ciClean(t, "rng.go", old+repl)
	if got := removedOf(judged(t, work)); len(got) == 0 {
		t.Errorf("a guard left in a dead copy was accepted")
	}
}

// pushHead commits head over a base holding the guarded rndrWord in rng.go (swept,
// clean): a "" value deletes the file. It returns the verdict's removed guards.
func pushHead(t *testing.T, base string, head map[string]string) []string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"rng.go": base})
	ciSweep(t, work, "rng.go", base)
	ciClean(t, "rng.go", base)
	for f, src := range head {
		if src == "" {
			gitIn(t, work, "rm", "-q", "--", f)
			continue
		}
		ciPut(t, work, f, src)
	}
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", "head")
	for f, src := range head {
		if strings.Contains(src, "if val, ok") {
			ciClean(t, f, src)
		}
	}
	v := judged(t, work)
	if len(v.unread) != 0 || len(v.failed) != 0 {
		t.Fatalf("unread %q failed %q", v.unread, v.failed)
	}
	return removedOf(v)
}

// Review of #95 at 14a0875: the guarded function moves byte for byte into ANOTHER
// package (nothing imports it) while its own package gets an unguarded twin its
// callers reach. Same name and same text is not "callers still reach it" across a
// directory: refused, as main does. A method of a same-named type likewise.
func TestAFunctionMovedIntactToAnotherPackageIsNotWhereItsCallersReachIt(t *testing.T) {
	t.Run("function", func(t *testing.T) {
		got := pushHead(t, rngInline, map[string]string{
			"rng.go":      rngHead + "func Spare() int { return 1 }\n",
			"rng2.go":     "package g\n\nfunc rndrWord() uint64 {\n\tw, _ := read_rndr()\n\treturn w\n}\n",
			"dead/rng.go": strings.Replace(rngInline, "package g", "package dead", 1),
		})
		if len(got) == 0 {
			t.Errorf("a guard moved into an unreferenced package was accepted")
		}
	})
	t.Run("method", func(t *testing.T) {
		base := strings.Replace(rngInline, "func rndrWord() uint64", "type R struct{}\n\nfunc (R) Word() uint64", 1)
		got := pushHead(t, base, map[string]string{
			"rng.go":      rngHead + "type R struct{}\n\nfunc Spare() int { return 1 }\n",
			"rng2.go":     "package g\n\nfunc (R) Word() uint64 {\n\tw, _ := read_rndr()\n\treturn w\n}\n",
			"dead/rng.go": strings.Replace(base, "package g", "package dead", 1),
		})
		if len(got) == 0 {
			t.Errorf("a method moved into another package's type was accepted")
		}
	})
}

// A function renamed and moved with its file beside an API function nothing in the
// package calls (Version): accepted, as on main. The old file is gone, so it holds
// no heir to take for where the guards went.
func TestARenameMovedWithItsFileBesideAnAPIFunctionIsAccepted(t *testing.T) {
	renamed := strings.ReplaceAll(rngInline, "rndrWord", "RndrWord")
	for name, text := range map[string]string{
		"identical": renamed,
		"edited":    strings.Replace(renamed, "RNDR failure", "RNDR failed, halting", 1),
	} {
		t.Run(name, func(t *testing.T) {
			got := pushHead(t, rngInline, map[string]string{
				"rng.go":  "",
				"rng3.go": text + "\nfunc Version() string { return \"1\" }\n",
			})
			if len(got) != 0 {
				t.Errorf("a renamed function moved with its file beside Version was refused: %q", got)
			}
		})
	}
}

// A function whose shape is unknown (a package-level entry has none) is never moved
// intact: "" == "" must not count.
func TestAnUnknownShapeIsNeverIntact(t *testing.T) {
	at := map[string][]place{"id": {{}}}
	chrono := []state{{}, {"a.go\x00old": at}, {"a.go\x00new": at}}
	var intact []bool
	follow(chrono, func(name, old string, _, ok bool) bool {
		intact = append(intact, ok)
		return false
	})
	if len(intact) != 1 || intact[0] {
		t.Errorf("intact = %v, want [false]", intact)
	}
}

// suspectTie only suspects a function the head holds that nothing calls, whatever the
// heirs of the old file: a name the head lacks, or one a caller reaches, is tied.
func TestSuspectTieNeedsAnUncalledFunctionTheHeadHolds(t *testing.T) {
	g := &callGraph{
		fns: map[string]*fnRefusals{
			"a.go\x00Heir":   {bare: "Heir"},
			"b.go\x00Held":   {bare: "Held"},
			"b.go\x00Caller": {bare: "Caller", refs: []ref{{}}},
		},
		edges: map[string][]string{"b.go\x00Caller": {"b.go\x00Held"}},
	}
	old := "a.go\x00Old"
	for _, sameSig := range []bool{true, false} {
		if g.suspectTie("b.go\x00Missing", old, sameSig) {
			t.Errorf("sameSig=%v: a function the head lacks was suspected", sameSig)
		}
		if g.suspectTie("b.go\x00Held", old, sameSig) {
			t.Errorf("sameSig=%v: a function a caller reaches was suspected", sameSig)
		}
	}
	// Uncalled, with an heir in the old file: suspected.
	g.edges = nil
	g.fns["a.go\x00Heir"] = &fnRefusals{bare: "Heir"}
	if !g.suspectTie("b.go\x00Held", old, true) || !g.suspectTie("b.go\x00Held", old, false) {
		t.Errorf("an uncalled function beside an heir was not suspected")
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

// A function moved byte for byte to another file of its own package, while the file
// it left stays and holds an uncalled neighbour, is accepted: only its file changed,
// the neighbour left behind is no heir (the intact short circuit of the sweep).
func TestAFunctionMovedIntactWhileItsOldFileStaysBesideAnUncalledOneIsAccepted(t *testing.T) {
	moved := "package g\n\n" + strings.TrimPrefix(rngInline, rngHead)
	got := pushHead(t, rngInline, map[string]string{
		"rng.go":  rngHead + "func Spare() int { return 1 }\n",
		"rng3.go": moved,
	})
	if len(got) != 0 {
		t.Errorf("a function moved intact within its package was refused: %q", got)
	}
}

// A function the graph does not know has no signature and no shape.
func TestAnUnknownFunctionHasNeitherSignatureNorShape(t *testing.T) {
	if got := sigOf(nil); got != "" {
		t.Errorf("sigOf of nothing = %q", got)
	}
	if got := shapeOf(map[string][]place{}); got != "" {
		t.Errorf("shapeOf of nothing = %q", got)
	}
	known := map[string][]place{"f": {{sig: "(x int) int", shape: "(x int) int { return x }"}}}
	if sigOf(known) != "(x int) int" || shapeOf(known) == "" {
		t.Errorf("a known function lost its signature or shape: %q %q", sigOf(known), shapeOf(known))
	}
}
