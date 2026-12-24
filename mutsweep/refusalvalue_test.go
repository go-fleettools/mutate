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
	for name, tc := range map[string]struct{ base, head string }{
		"an if":                        {rvSrc(rvIf(rvOld)), rvSrc(rvIf(rvNew))},
		"in a loop, as in acquire.go":  {rvSrc(loop(rvOld)), rvSrc(loop(rvNew))},
		"a case clause":                {rvSrc(sw(rvOld)), rvSrc(sw(rvNew))},
		"a side statement is kept":     {rvSrc(rvIf(rvSide, rvOld)), rvSrc(rvIf(rvSide, rvNew))},
		"a harmless statement is more": {rvSrc(rvIf(rvOld)), rvSrc(rvIf(rvSide, rvNew))},
		"the error variable changed":   {rvSrc(rvIf("return nil, errHeld")), rvSrc(rvIf(rvNew))},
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

func TestStillRefusesAsksForAReturnOnBothSides(t *testing.T) {
	guard := func(body string) guardNode {
		src := []byte("package g\n\nfunc F() (int, bool) {\n\tif true {\n\t\t" + body + "\n\t}\n\treturn 0, true\n}\n")
		g, ok := guardOf("f.go", src, 4, "true", "")
		if !ok {
			t.Fatalf("no guard in %q", body)
		}
		return g
	}
	for _, tc := range []struct {
		was, now string
		want     bool
	}{
		{"return 1, false", "return 2, false", true},
		{"return (nil), false", "return err, false", true},
		{"return 1, false", "return 1, true", false},
		{"return 1, ok", "return 1, (false)", false},
		{"return 1, false", "return", false},
		{"return err, false", "return (nil), false", false},
		{"", "return 1, false", false},
		{"return 1, false", "println()", false},
	} {
		if got := stillRefuses(guard(tc.was), guard(tc.now)); got != tc.want {
			t.Errorf("%q made %q: %v", tc.was, tc.now, got)
		}
	}
}
