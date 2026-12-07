package main

import (
	"testing"

	"mvdan.cc/sh/v3/syntax"
)

// number holds for the BARE form only (round 3 of the security review of #58).
// The hook parses bash, where the zsh-only fields of a parameter expansion
// (flags, a nested expansion, history modifiers) stay unset, so no command line
// reaches those terms: they are asserted here on the node itself, one term per
// row, so that a later change of dialect cannot make `${(P)#}` or `${${x}}`
// pass for a number without a test going red.
func TestNumberHoldsForTheBareFormOnly(t *testing.T) {
	lit := func(s string) *syntax.Lit { return &syntax.Lit{Value: s} }
	bare := func() *syntax.ParamExp { return &syntax.ParamExp{Param: lit("?")} }

	for name, want := range map[string]bool{"?": true, "#": true, "$": true, "!": true, "p": false, "_": false, "": false} {
		if got := number(&syntax.ParamExp{Param: lit(name)}); got != want {
			t.Errorf("number($%s) = %v, want %v", name, got, want)
		}
	}
	if !number(&syntax.ParamExp{Length: true, Param: lit("p")}) {
		t.Error("number(${#p}) = false, want true: a length is a number")
	}
	if number(&syntax.ParamExp{}) {
		t.Error("number of an expansion with no parameter = true, want false")
	}

	for term, set := range map[string]func(*syntax.ParamExp){
		"an operator (Exp)":           func(v *syntax.ParamExp) { v.Exp = &syntax.Expansion{Op: syntax.AlternateUnsetOrNull} },
		"a replacement (Repl)":        func(v *syntax.ParamExp) { v.Repl = &syntax.Replace{} },
		"a slice (Slice)":             func(v *syntax.ParamExp) { v.Slice = &syntax.Slice{} },
		"an indirection (Excl)":       func(v *syntax.ParamExp) { v.Excl = true },
		"zsh flags (Flags)":           func(v *syntax.ParamExp) { v.Flags = lit("P") },
		"a nested expansion (Nested)": func(v *syntax.ParamExp) { v.NestedParam = &syntax.ParamExp{Param: lit("x")} },
		"zsh modifiers (Modifiers)":   func(v *syntax.ParamExp) { v.Modifiers = []*syntax.Lit{lit("h")} },
	} {
		v := bare()
		set(v)
		if number(v) {
			t.Errorf("number($? with %s) = true, want false: only the bare form yields the number", term)
		}
		// The same term on a length, whose second clause holds whatever the name.
		l := &syntax.ParamExp{Length: true, Param: lit("p")}
		set(l)
		if number(l) {
			t.Errorf("number(${#p} with %s) = true, want false", term)
		}
	}
}
