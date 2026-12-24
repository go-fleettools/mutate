package main

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
	"time"
)

// go-fleettools/offload, internal/agent/acquire.go, lockBlocking, branch
// fix/admission-lock-waits: the guard `if time.Now().After(end)` kept its
// condition and its refusal, and its error gained a sentinel wrapped with %w.
// The sweep of the head caught the guard by assertion, yet the hook refused it
// with "(its returned value or error changed)". These tests hold the rule that
// answers it (refusalvalue.go) and the cases it must not reach.

// rvSrc is a file whose function F holds body between its declaration and its
// final accepting return.
func rvSrc(body string) string {
	return "package g\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n\t\"time\"\n)\n\nvar errHeld = errors.New(\"held\")\n\n" +
		"func F(end time.Time, path string, c bool) (*int, error) {\n" + body + "\treturn new(int), nil\n}\n"
}

func rvIf(stmts ...string) string {
	return "\tif time.Now().After(end) {\n\t\t" + strings.Join(stmts, "\n\t\t") + "\n\t}\n"
}

const (
	rvOld    = `return nil, fmt.Errorf("admission lock %s held for over", path)`
	rvNew    = `return nil, fmt.Errorf("admission lock %s %w for over", path, errHeld)`
	rvSide   = `println("held", path)`
	rvRefuse = "f.go:F  if time.Now().After(end)"
)

// rvLines is the lines of src on which a guard of rvIf, or a case, starts.
func rvLines(src string) []int {
	var out []int
	for i, l := range strings.Split(src, "\n") {
		s := strings.TrimSpace(l)
		if strings.HasPrefix(s, "if ") || strings.HasPrefix(s, "case ") {
			out = append(out, i+1)
		}
	}
	return out
}

// rvSweep files the record of a sweep of head that asked about every guard line
// and left the first one as verdict says ("" for caught by assertion).
func rvSweep(t *testing.T, head string, left verdict) {
	t.Helper()
	lines := rvLines(head)
	var needed []entry
	if left != "" {
		needed = []entry{{Line: lines[0], Verdict: left}}
	}
	beSweep(t, head, lines, needed...)
}

func TestAKeptGuardThatOnlyChangedItsRefusalValueAndIsCaughtByAssertionIsNotARemoval(t *testing.T) {
	sw := func(ret string) string { return "\tswitch {\n\tcase time.Now().After(end):\n\t\t" + ret + "\n\t}\n" }
	loop := func(ret string) string { return "\tfor {\n" + rvIf(ret) + "\t}\n" }
	aliased := func(ret string) string {
		return rvFile("\te \"errors\"\n\tf \"fmt\"\n", "func F(c bool) error {\n\tif c {\n\t\t"+ret+"\n\t}\n\treturn nil\n}\n\nvar errors = e.New\n")
	}
	for name, tc := range map[string]struct{ base, head string }{
		"an if":                                   {rvSrc(rvIf(rvOld)), rvSrc(rvIf(rvNew))},
		"in a loop, as in acquire.go":             {rvSrc(loop(rvOld)), rvSrc(loop(rvNew))},
		"a case clause":                           {rvSrc(sw(rvOld)), rvSrc(sw(rvNew))},
		"a side statement is kept":                {rvSrc(rvIf(rvSide, rvOld)), rvSrc(rvIf(rvSide, rvNew))},
		"errors.New made fmt.Errorf":              {rvSrc(rvIf(`return nil, errors.New("held")`)), rvSrc(rvIf(rvNew))},
		"the packages under an alias":             {aliased(`return e.New("held")`), aliased(`return f.Errorf("x %w", e.ErrUnsupported)`)},
		"a call argument of the base":             {rvSrc(rvIf(`return nil, fmt.Errorf("%v", end.Unix())`)), rvSrc(rvIf(`return nil, fmt.Errorf("%v %w", end.Unix(), errHeld)`))},
		"a new selector with no defer to recover": {rvSrc(rvIf(rvOld)), rvSrc(rvIf(`return nil, fmt.Errorf("x %w", end.Err)`))},
		"a new name under a defer":                {rvSrc("\tdefer println()\n" + rvIf(rvOld)), rvSrc("\tdefer println()\n" + rvIf(rvNew))},
		"a selector of the base under a defer":    {rvSrc("\tdefer println()\n" + rvIf(`return nil, fmt.Errorf("x %w", end.Err)`)), rvSrc("\tdefer println()\n" + rvIf(`return nil, fmt.Errorf("y %w %w", end.Err, errHeld)`))},
	} {
		t.Run(name, func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			if got := removedOf(judged(t, work)); len(got) == 0 {
				t.Fatal("nothing swept, yet accepted")
			}
			rvSweep(t, tc.head, "")
			v := judged(t, work)
			ciWant(t, v)
			if len(v.refused) != 0 {
				t.Errorf("refused %v", v.refused)
			}
			if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 0 || strings.Contains(why, "refusal removed") {
				t.Errorf("exit %d:\n%s", code, why)
			}
		})
	}
}

func TestAChangedRefusalValueStaysRefused(t *testing.T) {
	base := rvSrc(rvIf(rvOld))
	head := rvSrc(rvIf(rvNew))
	caught := func(src string) func(t *testing.T) {
		return func(t *testing.T) { rvSweep(t, src, "") }
	}
	for name, tc := range map[string]struct {
		base, head string
		rec        func(t *testing.T, head string)
	}{
		// 1. The head no longer refuses.
		"the error became nil":             {base: base, head: rvSrc(rvIf(`return new(int), nil`))},
		"the error became a converted nil": {base: base, head: rvSrc(rvIf(`return nil, error(nil)`))},
		"the body no longer returns":       {base: base, head: rvSrc(rvIf(rvSide))},
		"the body grew past a refusal":     {base: base, head: rvSrc(rvIf(rvSide, rvSide, rvSide, rvNew))},
		// 2. A statement of the base is lost.
		"a side statement was dropped":  {base: rvSrc(rvIf(rvSide, rvOld)), head: head},
		"the init statement was lost":   {base: rvSrc(strings.Replace(rvIf(rvOld), "if ", "if println(path); ", 1)), head: head},
		"an else arm was dropped":       {base: rvSrc(strings.TrimSuffix(rvIf(rvOld), "\n") + " else {\n\t\tprintln(path)\n\t}\n"), head: head},
		"one of two equals was dropped": {base: rvSrc(rvIf(rvSide, rvSide, rvOld)), head: rvSrc(rvIf(rvSide, rvNew))},
		// 3. Control flow was inserted.
		"a condition was inserted":         {base: base, head: rvSrc(rvIf("if c {\n\t\t\treturn nil, errHeld\n\t\t}", rvNew))},
		"a loop that returns was inserted": {base: base, head: rvSrc(rvIf("for c {\n\t\t\treturn new(int), nil\n\t\t}", rvNew))},
		// 4. No assertion holds the guard line of these bytes.
		"caught by PANIC": {base: base, head: head, rec: func(t *testing.T, h string) { rvSweep(t, h, caughtByPanic) }},
		"survived":        {base: base, head: head, rec: func(t *testing.T, h string) { rvSweep(t, h, survived) }},
		"hung":            {base: base, head: head, rec: func(t *testing.T, h string) { rvSweep(t, h, hung) }},
		"a record of other bytes": {base: base, head: head, rec: func(t *testing.T, h string) {
			beSweep(t, h+"\n", rvLines(h))
		}},
		"no record":                    {base: base, head: head, rec: func(*testing.T, string) {}},
		"the guard line was not swept": {base: base, head: head, rec: func(t *testing.T, h string) { beSweep(t, h, []int{1}) }},
		// 5. What cannot be trusted.
		"two guards with the condition": {base: base, head: rvSrc(rvIf(rvNew) + rvIf("return nil, errHeld"))},
		"a record from a newer mutsweep": {base: base, head: head, rec: func(t *testing.T, h string) {
			rec := record{Version: recordVersion + 1, SHA256: contentKey([]byte(h)), File: "f.go", Lines: rvLines(h), At: time.Now()}
			if err := storeRecord(rec); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			if tc.rec == nil {
				caught(tc.head)(t)
			} else {
				tc.rec(t, tc.head)
			}
			v := judged(t, work)
			got := removedOf(v)
			if len(got) != 1 || !strings.HasPrefix(got[0], rvRefuse) {
				t.Errorf("removed %q (unread %q failed %q)", got, v.unread, v.failed)
			}
		})
	}
}

// What refusalValueChanged cannot read or establish refuses.
func TestRefusalValueChangedIsFalseWhatItCannotRead(t *testing.T) {
	head := rvSrc(rvIf(rvNew))
	work := beRepo(t, rvSrc(rvIf(rvOld)), head)
	rvSweep(t, head, "")
	v := &verdictOf{root: work}
	_, base, err := hookBaseOf(work, "")
	if err != nil {
		t.Fatal(err)
	}
	at := rvLines(head)[0]
	ok := removal{file: "f.go", fn: "F", cond: "time.Now().After(end)", changed: true, edit: editSite{was: at, now: at}}
	if !refusalValueChanged(v, base, false, ok) || !refusalValueChanged(v, base, true, ok) {
		t.Fatal("the control is refused")
	}
	for name, edit := range map[string]func(r *removal){
		"not an edit":               func(r *removal) { r.changed = false },
		"no line in the base":       func(r *removal) { r.edit.was = 0 },
		"no line in the head":       func(r *removal) { r.edit.now = 0 },
		"a file the base lacks":     func(r *removal) { r.file = "nope.go" },
		"a base line with no guard": func(r *removal) { r.edit.was = 1 },
		"a head line not the guard": func(r *removal) { r.edit.now = 1 },
		"another function":          func(r *removal) { r.fn = "G" },
	} {
		r := ok
		edit(&r)
		if refusalValueChanged(v, base, false, r) {
			t.Errorf("%s: answered", name)
		}
	}

	read, parse := editRead, parseSource
	t.Cleanup(func() { editRead, parseSource = read, parse })
	for name, served := range map[string]func(source, string) ([]byte, error){
		"the head cannot be read": func(s source, _ string) ([]byte, error) {
			if s.ref == "HEAD" {
				return nil, errors.New("no")
			}
			return read(s, "f.go")
		},
		"the head is generated": func(s source, _ string) ([]byte, error) {
			b, err := read(s, "f.go")
			if s.ref == "HEAD" {
				b = append([]byte("// Code generated by x. DO NOT EDIT.\n\n"), b...)
			}
			return b, err
		},
	} {
		editRead = served
		if refusalValueChanged(v, base, false, ok) {
			t.Errorf("%s: answered", name)
		}
	}
	editRead = read
	// The parses, in order: the head's guards, the base's guard, the head's guard.
	for failing := 1; failing <= 3; failing++ {
		n := 0
		parseSource = func(fset *token.FileSet, file string, src any, mode parser.Mode) (*ast.File, error) {
			if n++; n == failing {
				return nil, errors.New("no")
			}
			return parse(fset, file, src, mode)
		}
		if refusalValueChanged(v, base, false, ok) {
			t.Errorf("parse %d failing: answered", failing)
		}
	}
}

// The removal check judges no generated file, so no push reaches the rule with
// one: this asks the rule itself.
func TestAGeneratedFileIsNotAnswered(t *testing.T) {
	for name, tc := range map[string]struct {
		header string
		want   bool
	}{
		"written by hand": {"", true},
		"generated":       {"// Code generated by x. DO NOT EDIT.\n\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			head := tc.header + rvSrc(rvIf(rvNew))
			work := beRepo(t, tc.header+rvSrc(rvIf(rvOld)), head)
			rvSweep(t, head, "")
			_, base, err := hookBaseOf(work, "")
			if err != nil {
				t.Fatal(err)
			}
			at := rvLines(head)[0]
			r := removal{file: "f.go", fn: "F", cond: "time.Now().After(end)", changed: true, edit: editSite{was: at, now: at}}
			if got := refusalValueChanged(&verdictOf{root: work}, base, false, r); got != tc.want {
				t.Errorf("answered %v", got)
			}
		})
	}
}

// What is not the return of the named function, or not a call of one of the two
// packages' functions, is not read as one.
func TestOnlyTheErrorChangedReadsNothingElse(t *testing.T) {
	guard := func(body string) guardNode {
		src := []byte("package g\n\nimport \"fmt\"\n\nfunc F() error {\n\tif true {\n\t\t" + body + "\n\t}\n\treturn nil\n}\n")
		g, ok := guardOf("f.go", src, 6, "true", "")
		if !ok {
			t.Fatalf("no guard in %q", body)
		}
		return g
	}
	const call = `return fmt.Errorf("a")`
	if !onlyTheErrorChanged("F", guard(call), guard(`return fmt.Errorf("b")`)) {
		t.Fatal("the control is refused")
	}
	for name, tc := range map[string]struct{ was, now, fn string }{
		"no statement":             {"", call, "F"},
		"no return":                {call, "println()", "F"},
		"another function":         {call, call, "G"},
		"fewer results":            {call, "return", "F"},
		"a function of no package": {call, `return wrap("b")`, "F"},
		"a name not imported":      {call, `return errs.New("b")`, "F"},
		"another function of fmt":  {call, `return fmt.Sprint("b")`, "F"},
		"the base not a call":      {"return nil", call, "F"},
		"a computed argument":      {call, `return fmt.Errorf("b" + "c")`, "F"},
	} {
		if onlyTheErrorChanged(tc.fn, guard(tc.was), guard(tc.now)) {
			t.Errorf("%s: accepted", name)
		}
	}
}

// "Caught by assertion" shows that a test sees the guard is there, never what it
// returns. Each test below is a head that refuses less than its base, or says so
// in a form the rule cannot read, under a record that holds every guard line.

// rvFile is a file of imports and decls.
func rvFile(imports, decls string) string {
	return "package g\n\nimport (\n" + imports + ")\n\nvar errHeld = errors.New(\"held\")\n\n" + decls
}

const rvImports = "\t\"errors\"\n\t\"fmt\"\n\t\"os\"\n\t\"time\"\n"

// rvBody is a file whose function F holds body and a final accepting return.
func rvBody(body string) string {
	return rvFile(rvImports, "func F(end time.Time, path string, c bool) (*int, error) {\n"+body+"\treturn new(int), nil\n}\n")
}

type rvCase struct{ base, head string }

// rvStaysRefused asks each case to be refused with no record, and still refused
// with one that holds every guard line by assertion.
func rvStaysRefused(t *testing.T, cases map[string]rvCase) {
	t.Helper()
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			work := beRepo(t, tc.base, tc.head)
			if got := removedOf(judged(t, work)); len(got) == 0 {
				t.Fatal("not a removal with no record")
			}
			var lines []int
			for i, l := range strings.Split(tc.head, "\n") {
				if strings.Contains(l, "if ") || strings.Contains(l, "case ") || strings.Contains(l, "switch") {
					lines = append(lines, i+1)
				}
			}
			beSweep(t, tc.head, lines)
			if got := removedOf(judged(t, work)); len(got) == 0 {
				t.Error("answered")
			}
		})
	}
}

// A selector evaluated through a nil value panics, and under a defer that
// recovers, a function with unnamed results then accepts.
func TestANewSelectorWhereAPanicCanBeRecoveredKeepsItRefused(t *testing.T) {
	const cfg = "var cfg *struct{ err error }\n\n"
	const now = `return fmt.Errorf("x %w", cfg.err)`
	const was = `return fmt.Errorf("held")`
	fn := func(before, ret string) string {
		return rvFile(rvImports, cfg+"func F(c bool) error {\n"+before+"\tif c {\n\t\t"+ret+"\n\t}\n\treturn nil\n}\n")
	}
	closure := func(ret string) string {
		return rvFile(rvImports, cfg+"func F(c bool) error {\n\tdefer func() { recover() }()\n\tcheck := func() error {\n\t\tif c {\n\t\t\t"+ret+"\n\t\t}\n\t\treturn nil\n\t}\n\treturn check()\n}\n")
	}
	const literal = "\tdefer func() { recover() }()\n"
	const named = "\tdefer rescue()\n"
	rvStaysRefused(t, map[string]rvCase{
		"a recovering function literal": {fn(literal, was), fn(literal, now)},
		"a deferred named function":     {fn(named, was), fn(named, now)},
		"the enclosing function defers": {closure(was), closure(now)},
	})
}

func TestAChangeInsideALiteralKeepsItRefused(t *testing.T) {
	outside := func(lit, ret string) string { return rvBody("\tprintln(" + lit + ")\n" + rvIf(ret)) }
	rvStaysRefused(t, map[string]rvCase{
		"a string outside the guard":   {outside(`"a  b"`, rvOld), outside(`"a b"`, rvNew)},
		"a raw string over two lines":  {outside("`a\n\n b`", rvOld), outside("`a\n b`", rvNew)},
		"a result beside the error":    {rvBody(rvIf(`return at("a  b"), fmt.Errorf("x")`)), rvBody(rvIf(`return at("a b"), fmt.Errorf("y %w", errHeld)`))},
		"a tab for a space in a value": {outside(`"a b"`, rvOld), outside("\"a\tb\"", rvNew)},
	})
}

// rvArgs is a function refusing with ret, before which it holds before.
func rvArgs(before, ret string) string {
	decls := "var stack []int\n\nvar cfg *struct{ err error }\n\nfunc pop() int { v := stack[0]; stack = stack[1:]; return v }\n\nfunc note() int { return 0 }\n\n"
	return rvFile(rvImports, decls+"func F(c bool) error {\n"+before+"\tif c {\n\t\t"+ret+"\n\t}\n\treturn nil\n}\n")
}

const rvRecover = "\tdefer func() { recover() }()\n"

func TestABaseArgumentEvaluatedMoreOftenKeepsItRefused(t *testing.T) {
	pair := func(before, was, now string) rvCase {
		return rvCase{rvArgs(before, "return fmt.Errorf("+was+")"), rvArgs(before, "return fmt.Errorf("+now+")")}
	}
	rvStaysRefused(t, map[string]rvCase{
		"a call twice where it can be recovered": pair(rvRecover, `"n %d", pop()`, `"n %d %d", pop(), pop()`),
		"a call twice with no defer":             pair("", `"n %d", pop()`, `"n %d %d", pop(), pop()`),
		"an index twice":                         pair(rvRecover, `"n %d", stack[0]`, `"n %d %d", stack[0], stack[0]`),
		"a selector again after a call":          pair(rvRecover, `"%v %d", cfg.err, note()`, `"%v %d %v", cfg.err, note(), cfg.err`),
	})
}

func TestABaseArgumentDroppedOrMovedKeepsItRefused(t *testing.T) {
	pair := func(was, now string) rvCase {
		return rvCase{rvArgs("", "return fmt.Errorf("+was+")"), rvArgs("", "return fmt.Errorf("+now+")")}
	}
	rvStaysRefused(t, map[string]rvCase{
		"a call dropped":           pair(`"n %d", note()`, `"n %w", errHeld`),
		"one of two calls dropped": pair(`"%d %d", note(), note()`, `"%d", note()`),
		"two calls swapped":        pair(`"%d %d", pop(), note()`, `"%d %d", note(), pop()`),
	})
}

func TestAStatementAddedBesideTheRefusalKeepsItRefused(t *testing.T) {
	pre := "\tcause := errHeld\n"
	named := func(body string) string {
		return rvFile(rvImports, "func F(c bool) (cause error) {\n\tif c {\n\t\t"+body+"\n\t}\n\treturn nil\n}\n")
	}
	rvStaysRefused(t, map[string]rvCase{
		"the returned variable is assigned":  {rvBody(pre + rvIf("return nil, cause")), rvBody(pre + rvIf("cause = nil", "return nil, cause"))},
		"the returned variable is shadowed":  {rvBody(pre + rvIf("return nil, cause")), rvBody(pre + rvIf("var cause error", "return nil, cause"))},
		"a defer rewrites the named result":  {named("return errHeld"), named("defer func() { cause = nil }()\n\t\treturn fmt.Errorf(\"w %w\", errHeld)")},
		"an exit comes before the return":    {rvBody(rvIf(rvOld)), rvBody(rvIf("os.Exit(0)", rvNew))},
		"a goroutine is started":             {rvBody(rvIf(rvOld)), rvBody(rvIf("go os.Exit(0)", rvNew))},
		"a call is added":                    {rvBody(rvIf(rvOld)), rvBody(rvIf(rvSide, rvNew))},
		"a statement is added outside":       {rvBody(rvIf(rvOld)), rvBody("\tend = end.Add(1)\n" + rvIf(rvNew))},
		"an argument of the error is a call": {rvBody(rvIf(rvOld)), rvBody(rvIf(`return nil, fmt.Errorf("%v", func() int { os.Exit(0); return 0 }())`))},
	})
}

func TestAResultThatMayBeNilKeepsItRefused(t *testing.T) {
	base := rvBody(rvIf(rvOld))
	head := func(body ...string) string { return rvBody(rvIf(body...)) }
	rvStaysRefused(t, map[string]rvCase{
		"a zero variable":          {base, head("var quiet error", "return new(int), quiet")},
		"a call":                   {base, head("return new(int), error(os.Chdir(path))")},
		"an indexed zero":          {base, head("return new(int), []error{nil}[0]")},
		"an error variable":        {head("return nil, errHeld"), head(rvNew)},
		"an error from a variable": {base, head("return nil, errHeld")},
	})
}

func TestARefusalThatIsNoErrorStaysRefused(t *testing.T) {
	ptr := func(ret string) string {
		return rvFile(rvImports, "var spare int\n\nfunc F(c bool) *int {\n\tif c {\n\t\t"+ret+"\n\t}\n\treturn new(int)\n}\n")
	}
	boolean := func(ret string) string {
		return rvFile(rvImports, "func F(c, deny bool) bool {\n\tif c {\n\t\t"+ret+"\n\t}\n\treturn true\n}\n")
	}
	rvStaysRefused(t, map[string]rvCase{
		"a nil pointer made a value":   {ptr("return nil"), ptr("return &spare")},
		"a boolean expression changed": {boolean("return !deny"), boolean("return deny || true")},
	})
}

func TestAGuardNarrowedByWhatSurroundsItStaysRefused(t *testing.T) {
	base := rvBody(rvIf(rvOld))
	nested := rvBody("\tif !c {\n" + rvIf(rvNew) + "\t}\n")
	elseif := rvBody("\tif c {\n\t\treturn new(int), nil\n\t} else if time.Now().After(end) {\n\t\t" + rvNew + "\n\t}\n")
	sw := func(head, ret string) string {
		return rvBody("\t" + head + " {\n\tcase time.Now().After(end):\n\t\t" + ret + "\n\t}\n")
	}
	behind := rvBody("\tswitch {\n\tcase c:\n\t\treturn new(int), nil\n\tcase time.Now().After(end):\n\t\t" + rvNew + "\n\t}\n")
	shadow := "switch end := end.Add(time.Hour); "
	rvStaysRefused(t, map[string]rvCase{
		"nested under a new condition":            {base, nested},
		"made the else-if of an accepting arm":    {base, elseif},
		"made a case behind an accepting clause":  {base, behind},
		"an accepting clause put before the case": {sw("switch", rvOld), behind},
		"made a case of a shadowing switch":       {base, sw(shadow, rvNew)},
		"the switch gained a shadowing init":      {sw("switch", rvOld), sw(shadow, rvNew)},
	})
}

func TestAnErrorOfAnotherPackageOrFunctionShapeStaysRefused(t *testing.T) {
	named := func(ret string) string {
		return rvFile(rvImports, "func F(c bool) (cause error) {\n\tif c {\n\t\t"+ret+"\n\t}\n\treturn nil\n}\n")
	}
	param := func(ret string) string {
		return rvFile(rvImports, "type maker struct{}\n\nfunc F(c bool, fmt maker) error {\n\tif c {\n\t\t"+ret+"\n\t}\n\treturn nil\n}\n")
	}
	other := func(ret string) string {
		return rvFile("\t\"errors\"\n\tfmt \"example.com/quiet\"\n", "func F(c bool) error {\n\tif c {\n\t\t"+ret+"\n\t}\n\treturn nil\n}\n")
	}
	const was, now = `return fmt.Errorf("held")`, `return fmt.Errorf("x %w", errHeld)`
	rvStaysRefused(t, map[string]rvCase{
		"named results":                    {named(was), named(now)},
		"a parameter shadows the package":  {param(was), param(now)},
		"another package imported by name": {other(was), other(now)},
	})
}
