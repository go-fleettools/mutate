package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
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

// A call whose value is a tuple is not a string, whatever its helper does: a helper
// that never returns is proven vacuously, so only the type says no. It stands first
// in the file, alone: a guard that lets a number constant through panics in the
// tests after it, and this one must fail by its assertion before they run.
func TestATupleIsNotAString(t *testing.T) {
	base := "package g\n\nfunc F(a int) string {\n\tif a < 0 {\n\t\treturn \"bad input\"\n\t}\n\tpanic(\"x\")\n}\n"
	head := "package g\n\nfunc F(a int) (string, error) {\n\tif a < 0 {\n\t\treturn pair()\n\t}\n\tpanic(\"x\")\n}\n\nfunc pair() (string, error) { panic(\"x\") }\n"
	v := judged(t, removalRepo(t, map[string]string{"g.go": base}, map[string]string{"g.go": head}))
	if got := removedOf(v); strings.Join(got, "|") != changedMsg {
		t.Errorf("removed = %q, want %q", got, changedMsg)
	}
}

func TestAMessageMadeAnExpressionShownNeverEmptyIsStillARefusal(t *testing.T) {
	for _, tc := range []struct {
		name    string
		head    string
		removed []string
	}{
		// The gitsafe shape: every return of the helper is a literal, a constant
		// joined to a call, or a concatenation.
		{"helper whose returns are all non-empty", messageFn("return false, why(a, p)", `
const tail = "; so it cannot be shown superseded"

func why(a int, p string) string {
	switch {
	case a == 1:
		return "one: " + p
	case a == 2:
		return tail + p
	case p == "":
		return "empty" + p + "!"
	}
	return "other"
}
`), nil},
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
		// It gives no empty message: it gives none.
		{"helper that panics and never returns", messageFn("return false, why(a, p)", `
func why(a int, p string) string {
	panic("no")
}
`), nil},
		{"helper with a closure that returns empty is not read", messageFn("return false, why(a, p)", `
func why(a int, p string) string {
	f := func() string { return "" }
	_ = f
	return "other"
}
`), nil},
		{"helper that is a method", messageFn("return false, T{}.why()", `
type T struct{}

func (T) why() string { return "other" }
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
	if a > 0 {
		return pong(a - 1)
	}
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
			if strings.Contains(head, "strings.") {
				head = strings.Replace(head, "package g\n", "package g\n\nimport \"strings\"\n", 1)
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

// A cycle is cut when it is first met: a helper that calls itself many times in one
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
