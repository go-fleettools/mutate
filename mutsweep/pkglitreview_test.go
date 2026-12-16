package main

import "testing"

// Review of go-fleettools/mutate#89: three false allows the first version of the
// change introduced.

func TestAGuardDeletedFromOneLiteralIsNotAnsweredByASiblingLiteralsHelper(t *testing.T) {
	const base = `package g

var a = func(n int) error {
	if n < 0 {
		return errBad
	}
	return nil
}

var b = func(n int) error { return nil }

func lim(n int) error { return nil }

var errBad error
`
	const head = `package g

var a = func(n int) error { return nil }

var b = func(n int) error { return lim(n) }

func lim(n int) error {
	if n < 0 {
		return errBad
	}
	return nil
}

var errBad error
`
	if got := removedBetween(t, base, head); len(got) != 1 {
		t.Errorf("guard deleted from a, a calls nothing: %d removed, want 1: %v", len(got), got)
	}
}

// A stated limit (removed.go, LIMITS): a callee is found by name, so the method of
// another type answers. The test pins the limit so that closing it is noticed.
func TestTheMethodOfAnotherTypeStillAnswersByNameALimit(t *testing.T) {
	const base = `package g

type A struct{}
type B struct{}

func (a *A) Close() {}
func (b *B) Close(n int) {}

func F(a *A, n int) {
	if n < 0 {
		return
	}
	a.Close()
}
`
	const head = `package g

type A struct{}
type B struct{}

func (a *A) Close() {}
func (b *B) Close(n int) {
	if n < 0 {
		return
	}
}

func F(a *A, n int) {
	a.Close()
}
`
	if got := removedBetween(t, base, head); len(got) != 0 {
		t.Errorf("the documented limit changed: %d removed, want 0: %v", len(got), got)
	}
}

func TestACallIntoAnImportedPackageIsNeverALocalCallee(t *testing.T) {
	const base = `package g

import "strconv"

type T struct{}

func (T) Itoa(n int) string { return "" }

func F(n int) string {
	if n < 0 {
		return ""
	}
	return strconv.Itoa(n)
}
`
	const head = `package g

import "strconv"

type T struct{}

func (T) Itoa(n int) string {
	if n < 0 {
		return ""
	}
	return ""
}

func F(n int) string {
	return strconv.Itoa(n)
}
`
	if got := removedBetween(t, base, head); len(got) != 1 {
		t.Errorf("F calls strconv.Itoa, guard went to T.Itoa: %d removed, want 1: %v", len(got), got)
	}
}

func TestTheImportSpellingsOfAForeignSelectorAreRecognised(t *testing.T) {
	const method = `
type T struct{}

func (T) Itoa(n int) string {
	if n < 0 {
		return ""
	}
	return ""
}
`
	cases := []struct {
		name, imp, param, call string
		gone                   int
	}{
		{"plain import", `import "strconv"`, "n int", "strconv.Itoa(n)", 1},
		{"renamed import", `import sc "strconv"`, "n int", "sc.Itoa(n)", 1},
		{"versioned path", `import "example.com/x/conv/v2"`, "n int", "conv.Itoa(n)", 1},
		{"gopkg.in .vN path", `import "gopkg.in/conv.v3"`, "n int", "conv.Itoa(n)", 1},
		{"go- prefixed path", `import "example.com/x/go-conv"`, "n int", "conv.Itoa(n)", 1},
		{"generic call", `import "strconv"`, "n int", "strconv.Itoa[int](n)", 1},
		// A parameter that shadows the import IS a value of a local type.
		{"shadowed by a parameter", `import "strconv"`, "n int, strconv T", "strconv.Itoa(n)", 0},
	}
	for _, c := range cases {
		base := "package g\n\n" + c.imp + "\n\ntype T struct{}\n\nfunc (T) Itoa(n int) string { return \"\" }\n\n" +
			"func F(" + c.param + ") string {\n\tif n < 0 {\n\t\treturn \"\"\n\t}\n\treturn " + c.call + "\n}\n"
		head := "package g\n\n" + c.imp + "\n\n" + method + "\nfunc F(" + c.param + ") string {\n\treturn " + c.call + "\n}\n"
		if got := removedBetween(t, base, head); len(got) != c.gone {
			t.Errorf("%s: %d removed, want %d: %v", c.name, len(got), c.gone, got)
		}
	}
}

func TestTwoLiteralsOfOneVarAreTwoFunctions(t *testing.T) {
	const base = `package g

var fs = []func(int) error{
	func(n int) error {
		if n < 0 {
			return errBad
		}
		return nil
	},
	func(n int) error { return nil },
}

func lim(n int) error { return nil }

var errBad error
`
	const head = `package g

var fs = []func(int) error{
	func(n int) error { return nil },
	func(n int) error { return lim(n) },
}

func lim(n int) error {
	if n < 0 {
		return errBad
	}
	return nil
}

var errBad error
`
	if got := removedBetween(t, base, head); len(got) != 1 {
		t.Errorf("%d removed, want 1: %v", len(got), got)
	}
}

func TestSeveralInitFunctionsAreOneFunctionOnBothSides(t *testing.T) {
	src := map[string][]byte{"g.go": []byte("package g\n\nvar v int\n\nfunc a(n int) {}\nfunc b(n int) {}\n\nfunc init() { a(v) }\nfunc init() { b(v) }\n")}
	edges, err := callEdges(src)
	if err != nil {
		t.Fatal(err)
	}
	// funcsOf keys both under "init" too: what one calls answers for the other.
	if got := edges["g.go\x00init"]; len(got) != 2 {
		t.Errorf("init edges %v: the two bodies must merge", got)
	}
}
