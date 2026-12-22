package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// gitsafe#233: a refusal whose message literal became an expression that is never
// empty (a call to a helper, a constant, a concatenation) is the same refusal, as a
// reworded literal is. Anything not shown never empty is a changed return.

func messageFn(ret, extra string) string {
	return "package g\n\nfunc F(a int, p string) (bool, string) {\n\tvar v string\n\t_, _ = p, v\n\tif a < 0 {\n\t\t" + ret + "\n\t}\n\treturn true, \"\"\n}\n" + extra
}

const messageBase = `return false, "bad input"`

const changedMsg = "g.go:F  if a < 0  (its returned value or error changed)"

func TestAMessageMadeAnExpressionShownNeverEmptyIsStillARefusal(t *testing.T) {
	for _, tc := range []struct {
		name    string
		head    string
		removed []string
	}{
		// The gitsafe shape: every statement of the helper is a return of a literal, a
		// constant joined to a name, or a concatenation.
		{"helper whose returns are all non-empty", messageFn("return false, why(a, p)", `
const tail = "; so it cannot be shown superseded"

func why(a int, p string) string {
	return "one: " + p
	return tail + p
	return "empty" + p + "!"
	return "other"
}
`), nil},
		{"helper with a switch is not only returns", messageFn("return false, why(a, p)", `
func why(a int, p string) string {
	switch {
	case a == 1:
		return "one: " + p
	}
	return "other"
}
`), []string{changedMsg}},
		{"helper whose only return is empty", messageFn("return false, why(a, p)", `
func why(a int, p string) string { return "" }
`), []string{changedMsg}},
		{"helper that can return empty on a path", messageFn("return false, why(a, p)", `
func why(a int, p string) string {
	if a == 1 {
		return ""
	}
	return "other"
}
`), []string{changedMsg}},
		{"helper that returns a parameter", messageFn("return false, why(a, p)", `
func why(a int, p string) string {
	return p
}
`), []string{changedMsg}},
		{"helper with a naked return", messageFn("return false, why(a, p)", `
func why(a int, p string) (s string) {
	s = "x"
	return
}
`), []string{changedMsg}},
		// A helper that is not only returns runs code: it proves nothing, even when it
		// never returns or its closure is dead.
		{"helper that panics and never returns", messageFn("return false, why(a, p)", `
func why(a int, p string) string {
	panic("no")
}
`), []string{changedMsg}},
		{"helper with a closure statement", messageFn("return false, why(a, p)", `
func why(a int, p string) string {
	f := func() string { return "" }
	_ = f
	return "other"
}
`), []string{changedMsg}},
		// Reviewer's counter-examples (mutate#114): a refusal must not run code.
		{"a literal joined to a call that exits", messageFn(`return false, "bad input" + quit()`, `
func quit() string {
	os.Exit(0)
	return ""
}
`), []string{changedMsg}},
		{"a proven helper joined to a call that exits", messageFn(`return false, why() + quit()`, `
func why() string { return "x" }

func quit() string {
	os.Exit(0)
	return ""
}
`), []string{changedMsg}},
		{"a helper that exits and then returns a literal", messageFn("return false, why()", `
func why() string {
	os.Exit(0)
	return "x"
}
`), []string{changedMsg}},
		{"a literal joined to a call that sets a variable", messageFn(`return false, "bad input" + approve()`, `
var approved bool

func approve() string {
	approved = true
	return ""
}
`), []string{changedMsg}},
		{"a helper whose argument is a call that exits", messageFn("return false, why(quit())", `
func why(s string) string { return "x" }

func quit() string {
	os.Exit(0)
	return ""
}
`), []string{changedMsg}},
		{"a helper whose argument is a quiet name", messageFn("return false, why(p)", `
func why(s string) string { return "x" + s }
`), nil},
		{"a helper that defers a recover over a panic", messageFn("return false, why()", `
func why() string {
	defer func() { recover() }()
	panic("x")
}
`), []string{changedMsg}},
		{"a helper that defers a change of its result", messageFn("return false, why()", `
func why() (s string) {
	defer func() { s = "" }()
	return "x"
}
`), []string{changedMsg}},
		{"a helper that starts a goroutine", messageFn("return false, why()", `
func why() string {
	go func() {}()
	return "x"
}
`), []string{changedMsg}},
		{"a function literal called in the message", messageFn(`return false, "x" + func() string { return "" }()`, ""), []string{changedMsg}},
		{"a method call joined to a literal", messageFn(`return false, "x" + T{}.why()`, `
type T struct{}

func (T) why() string { return "" }
`), []string{changedMsg}},
		{"a field joined to a literal", messageFn(`return false, "x" + t.s`, `
type T struct{ s string }

var t T
`), nil},
		{"helper that is a method", messageFn("return false, T{}.why()", `
type T struct{}

func (T) why() string { return "other" }
`), []string{changedMsg}},
		// The method shares its name with one plain function, so the name is declared
		// once: only the receiver tells it is not that function.
		{"method named like the only plain function", messageFn("return false, T{}.why()", `
type T struct{}

func (T) why() string { return "other" }

func why() string { return "plain" }
`), []string{changedMsg}},
		// The checker is not stopped by a missing return; a body with no statement
		// proves nothing.
		{"helper with an empty body", messageFn("return false, why()", `
func why() string {}
`), []string{changedMsg}},
		{"helper that is a func value", messageFn("return false, why()", `
var why = func() string { return "other" }
`), []string{changedMsg}},
		{"a conversion is not a helper", messageFn("return false, string(rune(a))", ""), []string{changedMsg}},
		{"a parameter", messageFn("return false, p", ""), []string{changedMsg}},
		{"a variable", messageFn("return false, v", ""), []string{changedMsg}},
		{"a call to a function of an import", messageFn("return false, strings.ToUpper(p)", ""), []string{changedMsg}},
		{"a non-string", messageFn("return false, 7", ""), []string{changedMsg}},
		// Constants and `+`.
		{"a non-empty constant", messageFn("return false, msg", "\nconst msg = \"reworded\"\n"), nil},
		{"a non-empty typed constant folded from two", messageFn("return false, msg", "\nconst msg string = \"a\" + \"b\"\n"), nil},
		{"an empty constant", messageFn("return false, msg", "\nconst msg = \"\"\n"), []string{changedMsg}},
		{"a parenthesised literal", messageFn("return false, (\"x\")", ""), nil},
		{"+ with a literal operand", messageFn("return false, p + \"!\"", ""), nil},
		{"+ with a literal operand on the left", messageFn("return false, \"!\" + p", ""), nil},
		{"+ of two variables", messageFn("return false, p + v", ""), []string{changedMsg}},
		{"+ whose operands are empty constants", messageFn("return false, p + \"\"", ""), []string{changedMsg}},
		{"a string that is not a sum", messageFn("return false, p[:1]", ""), []string{changedMsg}},
		// Recursion.
		{"a helper that calls a proven helper", messageFn("return false, outer(a)", `
func outer(a int) string { return inner(a) }

func inner(a int) string { return "x" }
`), nil},
		{"mutual recursion proves nothing", messageFn("return false, ping(a)", `
func ping(a int) string {
	return pong(a)
	return "x"
}

func pong(a int) string { return ping(a) }
`), []string{changedMsg}},
		{"self recursion proves nothing", messageFn("return false, loop(a)", `
func loop(a int) string { return loop(a) }
`), []string{changedMsg}},
		{"a chain deeper than the bound proves nothing", messageFn("return false, c0()", chain(maxProofDepth+2)), []string{changedMsg}},
		{"a chain within the bound", messageFn("return false, c0()", chain(2)), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			head := tc.head
			for _, pkg := range []string{"strings", "os"} {
				if strings.Contains(head, pkg+".") {
					head = strings.Replace(head, "package g\n", "package g\n\nimport \""+pkg+"\"\n", 1)
				}
			}
			v := judged(t, removalRepo(t, map[string]string{"g.go": messageFn(messageBase, "")}, map[string]string{"g.go": head}))
			if got := removedOf(v); strings.Join(got, "|") != strings.Join(tc.removed, "|") {
				t.Errorf("removed = %q, want %q", got, tc.removed)
			}
		})
	}
}

// chain is functions c0 .. cN, each returning the next, the last one a literal.
func chain(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString("\nfunc c" + itoa(i) + "() string { return c" + itoa(i+1) + "() }\n")
	}
	b.WriteString("\nfunc c" + itoa(n) + "() string { return \"x\" }\n")
	return b.String()
}

func itoa(i int) string { return strconv.Itoa(i) }

// An empty base literal is a zero value, never a message: it is not relaxed.
func TestAnEmptyBaseLiteralIsNotRelaxed(t *testing.T) {
	base := messageFn(`return false, ""`, "")
	head := messageFn("return false, msg", "\nconst msg = \"x\"\n")
	v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": head}))
	if got := removedOf(v); strings.Join(got, "|") != changedMsg {
		t.Errorf("removed = %q, want %q", got, changedMsg)
	}
}

// A base result that is not a literal is not relaxed either.
func TestABaseResultThatIsNotALiteralIsNotRelaxed(t *testing.T) {
	base := messageFn("return false, p", "")
	head := messageFn("return false, msg", "\nconst msg = \"x\"\n")
	v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": head}))
	if got := removedOf(v); strings.Join(got, "|") != changedMsg {
		t.Errorf("removed = %q, want %q", got, changedMsg)
	}
}

// A result gained in front must be a zero even when the message is also reworded.
func TestAGainedNonZeroResultIsNotHiddenByARewordedMessage(t *testing.T) {
	base := messageFn(messageBase, "")
	head := "package g\n\nconst msg = \"x\"\n\nfunc F(a int, p string) (int, bool, string) {\n\tif a < 0 {\n\t\treturn 1, false, msg\n\t}\n\treturn 0, true, \"\"\n}\n"
	v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": head}))
	if got := removedOf(v); strings.Join(got, "|") != changedMsg {
		t.Errorf("removed = %q, want %q", got, changedMsg)
	}
	head = strings.Replace(head, "return 1, false", "return 0, false", 1)
	v = judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": head}))
	if got := removedOf(v); len(got) != 0 {
		t.Errorf("a zero result gained and a reworded message: removed = %q, want none", got)
	}
}

// A raw string literal is a message as much as a quoted one; a base result that is
// not a string literal is not relaxed; a function declared without a body proves
// nothing; the depth bound itself is inclusive.
func TestWhatAMessageLiteralAndAProofAreMadeOf(t *testing.T) {
	for _, tc := range []struct {
		name       string
		base, head string
		removed    []string
	}{
		{"a raw string literal", messageFn("return false, `bad input`", ""), messageFn("return false, msg", "\nconst msg = \"x\"\n"), nil},
		// The result became a number: a constant that is not empty, and no message.
		{"a number in place of a string", messageFn(messageBase, ""),
			"package g\n\nfunc F(a int, p string) (bool, int) {\n\tif a < 0 {\n\t\treturn false, 7\n\t}\n\treturn true, 0\n}\n", []string{changedMsg}},
		{"a function declared without a body", messageFn(messageBase, ""), messageFn("return false, ext(a)", "\nfunc ext(a int) string\n"), []string{changedMsg}},
		{"a chain exactly at the bound", messageFn(messageBase, ""), messageFn("return false, c0()", chain(maxProofDepth-1)), nil},
		{"a chain one past the bound", messageFn(messageBase, ""), messageFn("return false, c0()", chain(maxProofDepth)), []string{changedMsg}},
		{"a named string type", messageFn(messageBase, ""), messageFn("return false, string(S(\"x\"))", "\ntype S string\n"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := judged(t, removalRepo(t, map[string]string{"g.go": tc.base}, map[string]string{"g.go": tc.head}))
			if got := removedOf(v); strings.Join(got, "|") != strings.Join(tc.removed, "|") {
				t.Errorf("removed = %q, want %q", got, tc.removed)
			}
		})
	}
}

// A helper that has a copy per platform, or that sits in a file a platform may leave
// out, is not read: the copy that runs may be another one (mutate#114 review).
func TestAHelperThatIsNotTheSameOnEveryPlatformIsNotProven(t *testing.T) {
	call := messageFn("return false, why()", "")
	for _, tc := range []struct {
		name    string
		extra   map[string]string
		removed []string
	}{
		{"one declaration in a plain file", map[string]string{"why.go": "package g\n\nfunc why() string { return \"x\" }\n"}, nil},
		{"a copy per platform", map[string]string{
			"why_a.go":     "//go:build !plan9\n\npackage g\n\nfunc why() string { return \"x\" }\n",
			"why_plan9.go": "package g\n\nfunc why() string { return \"\" }\n",
		}, []string{changedMsg}},
		{"a build constraint alone", map[string]string{"why.go": "//go:build !plan9\n\npackage g\n\nfunc why() string { return \"x\" }\n"}, []string{changedMsg}},
		{"a platform suffix alone", map[string]string{"why_" + runtime.GOOS + ".go": "package g\n\nfunc why() string { return \"x\" }\n"}, []string{changedMsg}},
		{"a copy that is another kind of declaration", map[string]string{
			"why.go":       "package g\n\nfunc why() string { return \"x\" }\n",
			"why_plan9.go": "package g\n\nvar why = func() string { return \"\" }\n",
		}, []string{changedMsg}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			head := map[string]string{"g.go": call}
			maps.Copy(head, tc.extra)
			v := judged(t, removalRepo(t, map[string]string{"g.go": messageFn(messageBase, "")}, head))
			if got := removedOf(v); strings.Join(got, "|") != strings.Join(tc.removed, "|") {
				t.Errorf("removed = %q, want %q", got, tc.removed)
			}
		})
	}
}

// A message made empty is a changed result, not a reworded one: the literal's
// emptiness is part of the tokens (the base `"bad input"` made `""` passed).
func TestAMessageMadeEmptyIsNotARewordedOne(t *testing.T) {
	for _, tc := range []struct {
		name, ret string
		removed   []string
	}{
		{"quoted empty", `return false, ""`, []string{changedMsg}},
		{"raw empty", "return false, ``", []string{changedMsg}},
		{"reworded quoted", `return false, "another"`, nil},
		{"reworded raw", "return false, `another`", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := judged(t, removalRepo(t, map[string]string{"g.go": messageFn(messageBase, "")}, map[string]string{"g.go": messageFn(tc.ret, "")}))
			if got := removedOf(v); strings.Join(got, "|") != strings.Join(tc.removed, "|") {
				t.Errorf("removed = %q, want %q", got, tc.removed)
			}
		})
	}
}

// A guard whose message alone was reworded keeps its condition, and is still code
// this push wrote: it is changed, so the sweep must hold it (a message made of a call
// runs it). The removal side rules it the same refusal; the sweep rule does not.
func TestARewordedMessageIsAChangedRefusalToSweep(t *testing.T) {
	v := judged(t, removalRepo(t, map[string]string{"g.go": messageFn(messageBase, "")}, map[string]string{"g.go": messageFn(`return false, "another"`, "")}))
	if got := removedOf(v); len(got) != 0 {
		t.Fatalf("removed = %q, want none", got)
	}
	if len(v.refused["g.go"]) == 0 {
		t.Errorf("a reworded message was not asked to be swept: refused = %v", v.refused)
	}
}

// A cycle is cut when it is first met:a helper that calls itself many times in one
// expression would otherwise cost fan-out to the power of maxProofDepth. The reads
// of helper bodies are counted: one for the helper, none for its own calls.
func TestACycleIsCutAtItsFirstRevisit(t *testing.T) {
	calls := strings.TrimSuffix(strings.Repeat("loop(a) + ", 3), " + ")
	head := messageFn("return false, loop(a)", "\nfunc loop(a int) string { return "+calls+" }\n")
	before := proofReads.Load()
	v := judged(t, removalRepo(t, map[string]string{"g.go": messageFn(messageBase, "")}, map[string]string{"g.go": head}))
	reads := proofReads.Load() - before
	if got := removedOf(v); strings.Join(got, "|") != changedMsg {
		t.Errorf("removed = %q, want %q", got, changedMsg)
	}
	if reads != cycleReads {
		t.Errorf("helper bodies read = %d, want %d", reads, cycleReads)
	}
}

// cycleReads is the one read of loop that the proof makes, as many times as the head
// side is read: filled by the first run below.
const cycleReads = 1

// A package the checker does not answer for has no resolver: nothing is proven, and
// the reworded message is still a changed result.
func TestAMessageInAPackageThatDoesNotCheckIsNotProven(t *testing.T) {
	was := runChecker
	runChecker = func(*types.Config, string, *token.FileSet, []*ast.File, *types.Info) { panic("no answer") }
	defer func() { runChecker = was }()
	head := messageFn("return false, msg", "\nconst msg = \"x\"\n")
	v := judged(t, removalRepo(t, map[string]string{"g.go": messageFn(messageBase, "")}, map[string]string{"g.go": head}))
	if got := removedOf(v); strings.Join(got, "|") != changedMsg {
		t.Errorf("removed = %q, want %q", got, changedMsg)
	}
}

// A character literal unquotes like a string literal; it is not one, nor is a number.
func TestOnlyANonEmptyStringLiteralIsAFullLiteral(t *testing.T) {
	for src, want := range map[string]bool{`"x"`: true, "`x`": true, `""`: false, `'x'`: false, `7`: false, `x`: false} {
		e, err := parser.ParseExpr(src)
		if err != nil {
			t.Fatal(err)
		}
		if got := fullLiteral(e); got != want {
			t.Errorf("fullLiteral(%s) = %v, want %v", src, got, want)
		}
	}
}
