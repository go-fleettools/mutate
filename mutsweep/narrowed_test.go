package main

import (
	"go/ast"
	"strings"
	"testing"
)

// The scanDimenValue shape of go-tex/engine#1074: a clause added inside the switch of
// the guard's body.
const narrowBase = `package g

type T struct{ cs_ bool }

func F(t T, k int) (int, int) {
	if t.cs_ {
		switch {
		case k == 1:
			return 1, 1
		case k == 2:
			return 2, 2
		}
		back(t)
		return 0, 0
	}
	return 9, 9
}

func back(T) {}
`

// narrowCase is the body of F's guard in the head, and what the rule says.
func narrowSrc(body string) string {
	return "package g\n\ntype T struct{ cs_ bool }\n\nfunc F(t T, k int) (int, int) {\n\tif t.cs_ {\n" +
		body + "\n\t}\n\treturn 9, 9\n}\n\nfunc back(T) {}\n"
}

func narrowRef(t *testing.T, src string) ref {
	t.Helper()
	fns, err := funcsOf(".", "g.go", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	fn := fns["F"]
	if fn == nil || len(fn.refs) == 0 {
		t.Fatalf("no refusal in:\n%s", src)
	}
	return fn.refs[0]
}

// narrowedOf is narrowed(base, head). A guard that is gone from narrowed makes it index
// or dereference what is not there: that is a WRONG ANSWER, and is reported as one
// here (an assertion line), where the bare crash would be a red that only luck makes.
func narrowedOf(t *testing.T, name string, base, head ref) bool {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s: narrowed crashed (recovered): %v, want a verdict", name, r)
		}
	}()
	return narrowed(base, head)
}

// align walks a table of nb*nh cells reached by many paths; each cell is evaluated
// once. Without the memory the same instance is exponential: the callbacks stop
// answering past a budget, so that the failure is a count and never a hang.
func TestAlignEvaluatesEachCellOnce(t *testing.T) {
	const n = 24
	cells := (n + 1) * (n + 1)
	budget := 4 * cells
	calls := 0
	spend := func() bool { calls++; return calls <= budget }
	// Every item pairs and every head item may be added, but the last base item pairs
	// with nothing: the answer is no, after every path has been tried.
	alignCells = 0
	got := align(n, n, func(i, j int) bool { return spend() && i != n-1 }, func(int) bool { return spend() })
	if got {
		t.Error("align paired a base item that pairs with nothing")
	}
	if alignCells > cells {
		t.Errorf("align evaluated %d cells of a table of %d", alignCells, cells)
	}
	if calls > budget {
		t.Errorf("align asked its callbacks %d times, over the budget of %d for %d cells", calls, budget, cells)
	}
	// The answers themselves: the base items in order among the head's, the rest addable.
	for name, tc := range map[string]struct {
		nb, nh int
		add    bool
		want   bool
	}{
		"one to one":           {2, 2, false, true},
		"one to one, no extra": {2, 3, false, false},
		"extra addable":        {2, 3, true, true},
		"fewer head items":     {3, 2, true, false},
		"empty both":           {0, 0, false, true},
		"only additions":       {0, 2, true, true},
		"additions refused":    {0, 2, false, false},
	} {
		if got := align(tc.nb, tc.nh, func(i, j int) bool { return i == j }, func(int) bool { return tc.add }); got != tc.want {
			t.Errorf("%s: align = %v, want %v", name, got, tc.want)
		}
	}
}

func TestNarrowedIsInsertionOnlyAndLeavesTheRefusalReachable(t *testing.T) {
	// Two statements in the base, so that one added at the top still leaves a guard
	// (guardsOfIf: a body of at most three statements).
	const keep = "\t\treturn 0, 0"
	sw := func(extra string) string {
		return "\t\tswitch {\n\t\tcase k == 1:\n\t\t\treturn 1, 1\n" + extra +
			"\t\tcase k == 2:\n\t\t\treturn 2, 2\n\t\t}\n" + keep
	}
	for name, tc := range map[string]struct {
		body string
		want bool
	}{
		"the identical body":               {sw(""), true}, // the caller never asks: an equal body is kept as it is
		"a clause added in the switch":     {sw("\t\tcase k == 3:\n\t\t\treturn 3, 3\n"), true},
		"a default clause added":           {sw("\t\tdefault:\n\t\t\treturn 3, 3\n"), false},
		"a constant true clause added":     {sw("\t\tcase true:\n\t\t\treturn 3, 3\n"), false},
		"a return added before":            {"\t\treturn 7, 7\n" + sw(""), false},
		"an if true return added":          {"\t\tif true {\n\t\t\treturn 7, 7\n\t\t}\n" + sw(""), false},
		"a panic added":                    {"\t\tpanic(1)\n" + sw(""), false},
		"a branch added":                   {"\t\tbreak\n" + sw(""), false},
		"a harmless statement added":       {"\t\tback(t)\n" + sw(""), false},
		"a clause that does not exit":      {sw("\t\tcase k == 3:\n\t\t\tback(t)\n"), false},
		"a clause ending in panic":         {sw("\t\tcase k == 3:\n\t\t\tpanic(1)\n"), true},
		"an if else all exiting":           {"\t\tif k > 5 {\n\t\t\treturn 5, 5\n\t\t} else {\n\t\t\treturn 6, 6\n\t\t}\n" + sw(""), false},
		"an if else with a plain else":     {"\t\tif k > 5 {\n\t\t\treturn 5, 5\n\t\t} else {\n\t\t\tback(t)\n\t\t}\n" + sw(""), false},
		"an if else if exiting":            {"\t\tif k > 5 {\n\t\t\treturn 5, 5\n\t\t} else if k > 4 {\n\t\t\treturn 4, 4\n\t\t}\n" + sw(""), true},
		"a call that is not a panic":       {"\t\tback(t)\n\t\tback(t)\n" + sw(""), false},
		"a non-call expression statement":  {"\t\t<-make(chan int)\n" + sw(""), false},
		"a nested block that exits":        {"\t\tif k > 5 {\n\t\t\t{\n\t\t\t\treturn 5, 5\n\t\t\t}\n\t\t}\n" + sw(""), true},
		"a base statement edited":          {strings.Replace(sw(""), "return 1, 1", "return 1, 0", 1), false},
		"a base statement wrapped":         {"\t\tif k > 0 {\n" + strings.TrimSuffix(sw(""), keep) + "\t\t}\n" + keep, false},
		"the last statement changed":       {strings.Replace(sw(""), "return 0, 0", "return 0, 1", 1), false},
		"a clause of the base edited":      {strings.Replace(sw(""), "return 2, 2", "return 2, 3", 1), false},
		"a clause of the base removed":     {"\t\tswitch {\n\t\tcase k == 1:\n\t\t\treturn 1, 1\n\t\t}\n" + keep, false},
		"a clause header of the base":      {strings.Replace(sw(""), "case k == 2", "case k == 4", 1), false},
		"a body shorter than the base":     {keep, false},
		"an empty body":                    {"", false},
		"a statement added in a clause":    {strings.Replace(sw(""), "\t\t\treturn 1, 1", "\t\t\tback(t)\n\t\t\treturn 1, 1", 1), false},
		"the switch became a terminator":   {"\t\tswitch {\n\t\tcase k == 1:\n\t\t\treturn 1, 1\n\t\tdefault:\n\t\t\treturn 2, 2\n\t\t}\n" + keep, false},
		"a terminating block added":        {"\t\t{\n\t\t\treturn 7, 7\n\t\t}\n" + sw(""), false},
		"a for forever added":              {"\t\tfor {\n\t\t}\n" + sw(""), false},
		"a different kind of statement":    {"\t\tif k == 1 {\n\t\t\treturn 1, 1\n\t\t}\n" + keep, false},
		"a switch header changed":          {strings.Replace(sw(""), "switch {", "switch k {", 1), false},
		"an if added before the switch":    {"\t\tif k > 5 {\n\t\t\tback(t)\n\t\t}\n" + sw(""), false},
		"an if with a return added":        {"\t\tif k > 5 {\n\t\t\treturn 5, 5\n\t\t}\n" + sw(""), true},
		"a switch became a terminating if": {"\t\tif k > 5 {\n\t\t\treturn 5, 5\n\t\t} else {\n\t\t\treturn 6, 6\n\t\t}\n" + keep, false},
	} {
		base := narrowRef(t, narrowSrc(sw("")))
		if tc.body == "" {
			// An empty guard is not a guard at all: nothing to compare.
			if narrowedOf(t, name, base, ref{}) {
				t.Errorf("%s: narrowed against nothing", name)
			}
			continue
		}
		var head ref
		fns, err := funcsOf(".", "g.go", []byte(narrowSrc(tc.body)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if fn := fns["F"]; fn != nil && len(fn.refs) > 0 {
			head = fn.refs[0]
		}
		if got := narrowedOf(t, name, base, head); got != tc.want {
			t.Errorf("%s: narrowed = %v, want %v", name, got, tc.want)
		}
	}
}

// Two equal clauses in a row can be paired with the base's in two ways; an edited
// clause behind them fails both, and an unedited one is found by the first.
func TestNarrowedAlignsARepeatedClauseEitherWay(t *testing.T) {
	sw := func(c1, c2 string) string {
		return "\t\tswitch {\n\t\tcase k == 1:\n\t\t\treturn " + c1 + "\n\t\tcase k == 2:\n\t\t\treturn " + c2 + "\n\t\t}\n\t\treturn 0, 0"
	}
	dup := "\t\tswitch {\n\t\tcase k == 1:\n\t\t\treturn 1, 1\n\t\tcase k == 1:\n\t\t\treturn 1, 1\n\t\tcase k == 2:\n\t\t\treturn 2, 3\n\t\t}\n\t\treturn 0, 0"
	base := narrowRef(t, narrowSrc(sw("1, 1", "2, 2")))
	if narrowedOf(t, "edited clause", base, narrowRef(t, narrowSrc(dup))) {
		t.Error("an edited clause behind a repeated one is narrowed")
	}
	dup = "\t\tswitch {\n\t\tcase k == 1:\n\t\t\treturn 1, 1\n\t\tcase k == 1:\n\t\t\treturn 1, 1\n\t\tcase k == 2:\n\t\t\treturn 2, 2\n\t\t}\n\t\treturn 0, 0"
	if !narrowedOf(t, "repeated clause", base, narrowRef(t, narrowSrc(dup))) {
		t.Error("a repeated exit clause is not narrowed")
	}
}

// A refusal whose body reads the same is not "narrowed": the identical body, and a
// base the parser gave no body for, answer false.
func TestNarrowedWantsBothBodiesAndANonEmptyOne(t *testing.T) {
	r := narrowRef(t, narrowBase)
	// Each side of each pair is asked on its own, so that no verdict hides another.
	for name, p := range map[string][2]ref{"no head": {r, ref{}}, "no base": {ref{}, r}, "neither": {ref{}, ref{}}} {
		if narrowedOf(t, name, p[0], p[1]) {
			t.Errorf("%s: narrowed without a body to read", name)
		}
	}
	empty := r
	empty.side = &bodySide{fset: r.side.fset, src: r.side.src, blk: &ast.BlockStmt{}}
	for name, p := range map[string][2]ref{"empty head": {r, empty}, "empty base": {empty, r}, "both empty": {empty, empty}} {
		if narrowedOf(t, name, p[0], p[1]) {
			t.Errorf("%s: narrowed with an empty body", name)
		}
	}
	if !narrowedOf(t, "identical", r, r) {
		t.Error("an identical body is not narrowed")
	}
}

// A head statement of another kind than the base's is false by itself, for every kind
// the base can hold; and what is not a clause is neither matched nor added.
func TestNarrowedAHeadOfAnotherKindIsNotMatched(t *testing.T) {
	const pre = "package g\n\nfunc F(c bool, xs []int, v any, ch chan int) int {\n\tif c {\n"
	const post = "\t\treturn 0\n\t}\n\treturn 1\n}\n"
	kinds := []string{
		"{\n\t\t\tuse(1)\n\t\t}\n",
		"if c {\n\t\t\tuse(1)\n\t\t}\n",
		"for c {\n\t\t\tuse(1)\n\t\t}\n",
		"for range xs {\n\t\t\tuse(1)\n\t\t}\n",
		"switch len(xs) {\n\t\tcase 1:\n\t\t\tuse(1)\n\t\t}\n",
		"switch v.(type) {\n\t\tcase int:\n\t\t\tuse(1)\n\t\t}\n",
		"select {\n\t\tcase <-ch:\n\t\t\tuse(1)\n\t\t}\n",
	}
	get := func(s string) ref {
		fns, err := funcsOf(".", "g.go", []byte(pre+"\t\t"+s+post+"\nfunc use(any) {}\n"))
		if err != nil || fns["F"] == nil || len(fns["F"].refs) == 0 {
			t.Fatalf("no refusal in %q: %v", s, err)
		}
		return fns["F"].refs[0]
	}
	for i, b := range kinds {
		for j, h := range kinds {
			// The same kind with the same tokens is the same statement; another kind is not narrowed.
			if got, want := narrowedOf(t, "kinds", get(b), get(h)), i == j; got != want {
				t.Errorf("kind %d against kind %d: narrowed = %v, want %v", i, j, got, want)
			}
		}
	}
	if _, body, catchAll := (&bodySide{}).clauseOf(&ast.ExprStmt{}, false); body != nil || !catchAll {
		t.Errorf("a statement that is not a clause: body %v, catch-all %v", body, catchAll)
	}
}

// The other compound statements, each with a statement added in the head.
func TestNarrowedWalksEveryCompoundStatement(t *testing.T) {
	const pre = "package g\n\nfunc F(c bool, xs []int, v any, ch chan int) int {\n\tif c {\n"
	const post = "\t\treturn 0\n\t}\n\treturn 1\n}\n"
	for name, tc := range map[string]struct {
		base, head string
		want       bool
	}{
		"block": {"{\n\t\t\tuse(1)\n\t\t}\n", "{\n\t\t\tuse(1)\n\t\t\tif !c {\n\t\t\t\treturn 7\n\t\t\t}\n\t\t}\n", true},
		// Inside a nested list an added return or constant-true if is an insertion; at the top it is not.
		"nested return":       {"if c {\n\t\t\tuse(1)\n\t\t}\n", "if c {\n\t\t\tuse(1)\n\t\t\treturn 7\n\t\t}\n", true},
		"nested true if":      {"if c {\n\t\t\tuse(1)\n\t\t}\n", "if c {\n\t\t\tuse(1)\n\t\t\tif true {\n\t\t\t\treturn 7\n\t\t\t}\n\t\t}\n", true},
		"block plain":         {"{\n\t\t\tuse(1)\n\t\t}\n", "{\n\t\t\tuse(1)\n\t\t\tuse(2)\n\t\t}\n", false},
		"if else":             {"if c {\n\t\t\tuse(1)\n\t\t} else {\n\t\t\tuse(2)\n\t\t}\n", "if c {\n\t\t\tuse(1)\n\t\t} else {\n\t\t\tuse(2)\n\t\t\tif !c {\n\t\t\t\treturn 7\n\t\t\t}\n\t\t}\n", true},
		"else if":             {"if c {\n\t\t\tuse(1)\n\t\t} else if !c {\n\t\t\tuse(2)\n\t\t}\n", "if c {\n\t\t\tuse(1)\n\t\t} else if !c {\n\t\t\tuse(2)\n\t\t\tif !c {\n\t\t\t\treturn 7\n\t\t\t}\n\t\t}\n", true},
		"if header":           {"if c {\n\t\t\tuse(1)\n\t\t}\n", "if !c {\n\t\t\tuse(1)\n\t\t\tuse(2)\n\t\t}\n", false},
		"else added":          {"if c {\n\t\t\tuse(1)\n\t\t}\n", "if c {\n\t\t\tuse(1)\n\t\t} else {\n\t\t\tuse(2)\n\t\t}\n", false},
		"else gone":           {"if c {\n\t\t\tuse(1)\n\t\t} else {\n\t\t\tuse(2)\n\t\t}\n", "if c {\n\t\t\tuse(1)\n\t\t\tuse(3)\n\t\t}\n", false},
		"for":                 {"for c {\n\t\t\tuse(1)\n\t\t}\n", "for c {\n\t\t\tuse(1)\n\t\t\tif !c {\n\t\t\t\treturn 7\n\t\t\t}\n\t\t}\n", true},
		"for header":          {"for c {\n\t\t\tuse(1)\n\t\t}\n", "for !c {\n\t\t\tuse(1)\n\t\t\tuse(2)\n\t\t}\n", false},
		"range":               {"for range xs {\n\t\t\tuse(1)\n\t\t}\n", "for range xs {\n\t\t\tuse(1)\n\t\t\tif !c {\n\t\t\t\treturn 7\n\t\t\t}\n\t\t}\n", true},
		"range head":          {"for range xs {\n\t\t\tuse(1)\n\t\t}\n", "for range ch {\n\t\t\tuse(1)\n\t\t\tuse(2)\n\t\t}\n", false},
		"type switch":         {"switch v.(type) {\n\t\tcase int:\n\t\t\tuse(1)\n\t\t}\n", "switch v.(type) {\n\t\tcase int:\n\t\t\tuse(1)\n\t\tcase string:\n\t\t\treturn 7\n\t\t}\n", true},
		"type switch default": {"switch v.(type) {\n\t\tcase int:\n\t\t\tuse(1)\n\t\t}\n", "switch v.(type) {\n\t\tcase int:\n\t\t\tuse(1)\n\t\tdefault:\n\t\t\tuse(2)\n\t\t}\n", false},
		"type switch header":  {"switch v.(type) {\n\t\tcase int:\n\t\t\tuse(1)\n\t\t}\n", "switch x := v.(type) {\n\t\tcase int:\n\t\t\tuse(1)\n\t\t\tuse(x)\n\t\t}\n", false},
		"select":              {"select {\n\t\tcase <-ch:\n\t\t\tuse(1)\n\t\t}\n", "select {\n\t\tcase <-ch:\n\t\t\tuse(1)\n\t\tcase ch <- 1:\n\t\t\treturn 7\n\t\t}\n", true},
		"select default":      {"select {\n\t\tcase <-ch:\n\t\t\tuse(1)\n\t\t}\n", "select {\n\t\tcase <-ch:\n\t\t\tuse(1)\n\t\tdefault:\n\t\t}\n", false},
		"switch tag":          {"switch len(xs) {\n\t\tcase 1:\n\t\t\tuse(1)\n\t\t}\n", "switch len(xs) {\n\t\tcase 1:\n\t\t\tuse(1)\n\t\tcase 2:\n\t\t\treturn 7\n\t\t}\n", true},
		"switch tag plain":    {"switch len(xs) {\n\t\tcase 1:\n\t\t\tuse(1)\n\t\t}\n", "switch len(xs) {\n\t\tcase 1:\n\t\t\tuse(1)\n\t\tcase 2:\n\t\t\tuse(2)\n\t\t}\n", false},
		"tag true":            {"switch len(xs) {\n\t\tcase 1:\n\t\t\tuse(1)\n\t\t}\n", "switch len(xs) {\n\t\tcase 1:\n\t\t\tuse(1)\n\t\tcase true:\n\t\t\treturn 7\n\t\t}\n", true},
	} {
		src := func(s string) ref {
			fns, err := funcsOf(".", "g.go", []byte(pre+"\t\t"+s+post+"\nfunc use(any) {}\n"))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if fns["F"] == nil || len(fns["F"].refs) == 0 {
				t.Fatalf("%s: no refusal", name)
			}
			return fns["F"].refs[0]
		}
		if got := narrowedOf(t, name, src(tc.base), src(tc.head)); got != tc.want {
			t.Errorf("%s: narrowed = %v, want %v", name, got, tc.want)
		}
	}
}

// End to end: the hook still refuses a narrowed guard, but says "narrowed" and not
// "changed", with or without a sweep of the head file.
func TestTheHookStillRefusesANarrowedGuardButCallsItNarrowed(t *testing.T) {
	head := narrowSrc("\t\tswitch {\n\t\tcase k == 1:\n\t\t\treturn 1, 1\n\t\tcase k == 3:\n\t\t\treturn 3, 3\n\t\tcase k == 2:\n\t\t\treturn 2, 2\n\t\t}\n\t\tback(t)\n\t\treturn 0, 0")
	work := removalRepo(t, map[string]string{"g.go": narrowBase}, map[string]string{"g.go": head})
	_, _, why := hookOn(t, work, "gitpush -u origin feature")
	for _, want := range []string{"refusal removed  g.go:F  if t.cs_", "NARROWED, not removed", "nothing yet records"} {
		if !strings.Contains(why, want) {
			t.Errorf("the narrowed guard does not say %q:\n%s", want, why)
		}
	}
	if strings.Contains(why, "returned value or error changed") {
		t.Errorf("a narrowed guard is still called changed:\n%s", why)
	}
	// Nothing is allowed yet: a clean sweep of the head file does not lift the refusal.
	ciClean(t, "g.go", head)
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code == 0 || !strings.Contains(why, "NARROWED, not removed") {
		t.Errorf("a narrowed guard was allowed (exit %d):\n%s", code, why)
	}
}

// Two guards on one condition in one function: each is matched by its own body.
func TestNarrowedPairsTwoGuardsOfOneCondition(t *testing.T) {
	const base = `package g

func F(a, b int) int {
	if a < 0 {
		use(1)
		return 1
	}
	if b < 0 {
		return 5
	}
	if a < 0 {
		use(2)
		return 2
	}
	return 0
}

func use(int) {}
`
	const head = `package g

func F(a, b int) int {
	if a < 0 {
		use(1)
		if b > 7 {
			return 7
		}
		return 1
	}
	if b < 0 {
		return 5
	}
	if a < 0 {
		use(2)
		if b > 8 {
			return 8
		}
		return 2
	}
	return 0
}

func use(int) {}
`
	fns, err := funcsOf(".", "g.go", []byte(base))
	if err != nil {
		t.Fatal(err)
	}
	was := fns
	fns, err = funcsOf(".", "g.go", []byte(head))
	if err != nil {
		t.Fatal(err)
	}
	gone := removedFrom("g.go", pkgFuncs{"g.go": was}, pkgFuncs{"g.go": fns}, nil)
	if len(gone) != 2 || gone[0].narrow == 0 || gone[1].narrow == 0 || gone[0].narrow == gone[1].narrow {
		t.Fatalf("two narrowed guards of one condition were not each paired with their own: %+v", gone)
	}
}

// A body EDIT is not a narrowing: wrapping a statement of the guard in a condition, or
// dropping one, changes what the guard DOES, not when it refuses. It stays refused
// and is not called NARROWED. A function with no results says so in its own words.
func TestAGuardWhoseBodyIsEditedIsRefusedAndNotCalledNarrowed(t *testing.T) {
	const base = `package g

type L struct {
	closed bool
	idx    []int
}

func (v *L) ensure() {
	if v.closed {
		v.idx = build()
		return
	}
	use(0)
}

func build() []int { return nil }
func use(int)      {}
`
	const head = `package g

type L struct {
	closed bool
	idx    []int
}

func (v *L) ensure() {
	if v.closed {
		if v.idx == nil {
			v.idx = build()
			use(1)
		}
		return
	}
	use(0)
}

func build() []int { return nil }
func use(int)      {}
`
	const baseW = `package g

type W interface{ WriteHeader(int) }

func F(w W, ok bool) {
	if !ok {
		w.WriteHeader(403)
		return
	}
	use(0)
}

func use(int) {}
`
	const headW = `package g

type W interface{ WriteHeader(int) }

func F(w W, ok bool) {
	if !ok {
		return
	}
	use(0)
}

func use(int) {}
`
	// A function WITH results keeps its wording.
	const baseR = `package g

func F(ok bool) int {
	if !ok {
		use(1)
		return 1
	}
	return 0
}

func use(int) {}
`
	const headR = `package g

func F(ok bool) int {
	if !ok {
		use(1)
		return 2
	}
	return 0
}

func use(int) {}
`
	for name, tc := range map[string]struct{ base, head, want, not string }{
		"wrapped statement":   {base, head, "what its body does changed", "NARROWED"},
		"dropped statement":   {baseW, headW, "what its body does changed", "NARROWED"},
		"function by results": {baseR, headR, "returned value or error changed", "what its body does changed"},
	} {
		work := removalRepo(t, map[string]string{"g.go": tc.base}, map[string]string{"g.go": tc.head})
		code, _, why := hookOn(t, work, "gitpush -u origin feature")
		if code == 0 {
			t.Errorf("%s: the push was allowed:\n%s", name, why)
		}
		if !strings.Contains(why, tc.want) {
			t.Errorf("%s: does not say %q:\n%s", name, tc.want, why)
		}
		if strings.Contains(why, tc.not) {
			t.Errorf("%s: says %q:\n%s", name, tc.not, why)
		}
	}
}
