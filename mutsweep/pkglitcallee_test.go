package main

import "testing"

// go-fleettools/fleettools#584: `var git = func(...) { ...; if err != nil { return ... } }`
// became a call of a helper that holds the guard, and the hook refused it as
// removed: #70's rule read the calls of declared functions only, so a func literal
// of a package-level var had no callee. go-widgets: a method whose guard moved into
// the method it calls on its receiver (`g.resync()`) was refused the same way,
// because a selector call is spelled ".resync" and no function is named that.

func removedBetween(t *testing.T, base, head string) []removal {
	t.Helper()
	read := func(src string) pkgFuncs {
		fns, err := funcsOf(".", "g.go", []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		return pkgFuncs{"g.go": fns}
	}
	b, h := read(base), read(head)
	return removedFrom("g.go", b, h, freshConds(b, h))
}

func TestAGuardMovedOutOfAPackageLevelLiteralIntoAHelperIsHeld(t *testing.T) {
	const base = `package g

var f = func(n int) error {
	if n < 0 {
		return errBad
	}
	return nil
}

var errBad error
`
	const helper = `
func lim(n int) error {
	if n < 0 {
		return errBad
	}
	return nil
}
`
	cases := []struct {
		name, head string
		gone       int
	}{
		{"moved into a called helper", `package g

var f = func(n int) error { return lim(n) }

var errBad error
` + helper, 0},
		{"deleted outright", `package g

var f = func(n int) error { return nil }

var errBad error
`, 1},
		{"helper not called by the literal", `package g

var f = func(n int) error { return nil }

var errBad error
` + helper, 1},
		{"helper whose guard is weakened", `package g

var f = func(n int) error { return lim(n) }

var errBad error

func lim(n int) error {
	if n < -5 {
		return errBad
	}
	return nil
}
`, 1},
	}
	for _, c := range cases {
		if got := removedBetween(t, base, c.head); len(got) != c.gone {
			t.Errorf("%s: %d removed, want %d: %v", c.name, len(got), c.gone, got)
		}
	}
}

func TestAGuardMovedIntoAMethodTheReceiverCallsIsHeld(t *testing.T) {
	const base = `package g

type G struct{}

func (g *G) sync(c int) {
	if c <= 0 {
		return
	}
	g.n = c
}
`
	cases := []struct {
		name, head string
		gone       int
	}{
		{"moved into a called method", `package g

type G struct{}

func (g *G) sync(c int) { g.resync(c) }

func (g *G) resync(c int) {
	if c <= 0 {
		return
	}
	g.n = c
}
`, 0},
		{"callee drops the guard", `package g

type G struct{}

func (g *G) sync(c int) { g.resync(c) }

func (g *G) resync(c int) { g.n = c }
`, 1},
		{"method not called", `package g

type G struct{}

func (g *G) sync(c int) { g.n = c }

func (g *G) resync(c int) {
	if c <= 0 {
		return
	}
	g.n = c
}
`, 1},
	}
	for _, c := range cases {
		if got := removedBetween(t, base, c.head); len(got) != c.gone {
			t.Errorf("%s: %d removed, want %d: %v", c.name, len(got), c.gone, got)
		}
	}
}

// The ledger's graph (callEdges) is the path #584 failed on: a package-level func
// literal has edges under the packageLevel key, a call that is only a statement of
// constants or that is never reached adds none.
func TestTheCallGraphHoldsWhatAPackageLevelLiteralCalls(t *testing.T) {
	src := func(body string) map[string][]byte {
		return map[string][]byte{"g.go": []byte("package g\n\nfunc lim(n int) error { return nil }\n\nvar f = func(n int) error { " + body + " }\n")}
	}
	edges, err := callEdges(src("return lim(n)"))
	if err != nil {
		t.Fatal(err)
	}
	if got := edges["g.go\x00"+packageLevel+" f"]; len(got) != 1 || got[0] != "g.go\x00lim" {
		t.Errorf("a literal that calls lim has edges %v", got)
	}
	edges, err = callEdges(src("return nil"))
	if err != nil {
		t.Fatal(err)
	}
	if got := edges["g.go\x00"+packageLevel+" f"]; len(got) != 0 {
		t.Errorf("a literal that calls nothing has edges %v", got)
	}
	two := map[string][]byte{"g.go": []byte("package g\n\nfunc a(n int) error { return nil }\nfunc b(n int) error { return nil }\n\nvar f = func(n int) error { return a(n) }\nvar h = func(n int) error { return b(n) }\n")}
	if edges, err = callEdges(two); err != nil {
		t.Fatal(err)
	}
	// Each literal is a function of its own: f reaches a only, h reaches b only.
	if got := edges["g.go\x00"+packageLevel+" f"]; len(got) != 1 || got[0] != "g.go\x00a" {
		t.Errorf("literal f has edges %v, want a alone", got)
	}
	if got := edges["g.go\x00"+packageLevel+" h"]; len(got) != 1 || got[0] != "g.go\x00b" {
		t.Errorf("literal h has edges %v, want b alone", got)
	}
	if got := edges["g.go\x00"+packageLevel]; len(got) != 0 {
		t.Errorf("the bare package level has edges %v", got)
	}
}
