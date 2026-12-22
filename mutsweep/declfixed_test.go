package main

import (
	"maps"
	"strings"
	"testing"
)

// A method is followed only where every type on the path to it, the underlying
// types included, is declared by files every platform builds and the checker
// reads: one declaration a platform leaves out, or reads another way, may make the
// call run another method, so the push is refused.
func TestAMethodIsNotFollowedThroughAnUnderlyingTypeOrAFileSomePlatformLeavesOut(t *testing.T) {
	const (
		tag  = "mutsweeptag"
		notg = "!mutsweeptag"
		e    = "type E struct{}\n\nfunc (E) check" + declPlain + "\n"
	)
	fn := func(params, call string, guarded bool) string {
		g := ""
		if guarded {
			g = declGuard
		}
		return "func F(" + params + "n int) error {\n" + g + "\treturn " + call + "\n}\n"
	}
	type files = map[string]string
	for _, tc := range []struct {
		name string
		mk   func(chk string, guarded bool) files
	}{
		{"a method promoted through an underlying type that a platform declares with an embedded type", func(chk string, guarded bool) files {
			return files{
				"g.go":   declFile("", e+"type S T0\n\n"+fn("s S, ", "s.check(n)", guarded)),
				"t_a.go": declFile(notg, "type T0 struct{}\n\nfunc (S) check"+chk),
				"t_b.go": declFile(tag, "type T0 struct{ E }\n"),
			}
		}},
		{"an operand that a field selector reaches in an underlying type that a platform declares otherwise", func(chk string, guarded bool) files {
			return files{
				"g.go":   declFile("", e+"type S struct{}\n\ntype U struct{}\n\nfunc (U) check"+declPlain+"\ntype W T1\n\n"+fn("w W, ", "w.f.check(n)", guarded)),
				"m.go":   declFile("", "func (S) check"+chk),
				"t_a.go": declFile(notg, "type T1 struct{ f S }\n"),
				"t_b.go": declFile(tag, "type T1 struct{ f U }\n"),
			}
		}},
		{"a type that a file importing C names, which a build without cgo leaves out", func(chk string, guarded bool) files {
			return files{
				"g.go":       declFile("", "type S struct{}\n\ntype U struct{}\n\nfunc (U) check"+declPlain+"\n"+fn("p P, ", "p.check(n)", guarded)),
				"m.go":       declFile("", "func (S) check"+chk),
				"p_cgo.go":   "package g\n\nimport \"C\"\n\ntype P = S\n",
				"p_nocgo.go": declFile("!cgo", "type P = U\n"),
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := declVerdict(t, tc.mk(declPlain, true), tc.mk(declChk, false)); got != declWant {
				t.Errorf("removed = %q, want %q", got, declWant)
			}
		})
	}
}

// A guard moved verbatim into a method of the receiver it was in is no removal, a
// receiver of a generic type included: its type arguments are the receiver's own.
func TestAGuardMovedIntoAMethodOfTheSameGenericReceiverIsNoRemoval(t *testing.T) {
	for _, tc := range []struct{ name, decl, recv, call string }{
		{"one parameter, a pointer receiver", "type R[T any] struct{ x T }\n\n", "r *R[T]", "r.check(n)"},
		{"two parameters, a value receiver", "type R[K comparable, V any] struct{ m map[K]V }\n\n", "r R[K, V]", "r.check(n)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := map[string]string{"g.go": declFile("", tc.decl+"func ("+tc.recv+") Check"+declChk)}
			head := map[string]string{"g.go": declFile("", tc.decl+
				"func ("+tc.recv+") Check(n int) error {\n\treturn "+tc.call+"\n}\n\n"+
				"func ("+tc.recv+") check"+declChk)}
			if got := declVerdict(t, base, head); got != "" {
				t.Errorf("removed = %q, want none", got)
			}
		})
	}
}

// A method called on the receiver of the method it is called in, the type of the
// receiver fixed and the method declared once in a file of always, is followed: the
// guard that moves into it is no removal. Anything else is not shown to be that method,
// so the push is refused: another operand, a receiver that is assigned to or has its
// address taken, a type that embeds or that a platform declares otherwise, a signature
// that a platform declares otherwise, a predeclared type a platform declares.
func TestASelectorCallIsFollowedOnlyOnTheReceiverOfTheMethodItIsIn(t *testing.T) {
	const (
		tag  = "mutsweeptag"
		notg = "!mutsweeptag"
	)
	type files = map[string]string
	// A type W of a parameter of the method: declared otherwise by a platform, or the
	// same by all of them.
	wVaries := files{"w_a.go": declFile(notg, "type W struct{}\n"), "w_b.go": declFile(tag, "type W struct{ a int }\n")}
	wFixed := files{"w.go": declFile("", "type W struct{}\n")}
	for _, tc := range []struct {
		name   string
		decl   string // the declarations before the method, with S the receiver
		recv   string
		params string // of check, after n int
		body   string // of F
		extra  files
		want   string
	}{
		{"the receiver", "type S struct{}\n\n", "s S", "", "\treturn s.check(n)\n", nil, ""},
		{"a pointer receiver", "type S struct{}\n\n", "s *S", "", "\treturn s.check(n)\n", nil, ""},
		{"a signature with a variadic of any and an error", "type S struct{}\n\n", "s S", ", xs ...any", "\treturn s.check(n)\n", nil, ""},
		{"the receiver, assigned to", "type S struct{}\n\n", "s *S", "", "\ts = &S{}\n\treturn s.check(n)\n", nil, declWant},
		{"the receiver, its address taken", "type S struct{}\n\n", "s S", "", "\tp := &s\n\t_ = p\n\treturn s.check(n)\n", nil, declWant},
		{"the receiver, incremented", "type S int\n\n", "s S", "", "\ts++\n\treturn s.check(n)\n", nil, declWant},
		{"the receiver, the key of a range", "type S int\n\n", "s S", "", "\tfor s = range s {\n\t}\n\treturn s.check(n)\n", nil, declWant},
		{"the receiver, the value of a range", "type S int\n\n", "s S", "", "\tfor _, s = range []S{1} {\n\t}\n\treturn s.check(n)\n", nil, declWant},
		{"the receiver redeclared in the scope of the parameters, which the checker reads as an assignment", "type S struct{}\n\n", "s S", "", "\ts := S{}\n\treturn s.check(n)\n", nil, declWant},
		{"the name of the receiver redeclared in an inner scope, the call outside it", "type S struct{}\n\n", "s S", "", "\t{\n\t\ts := S{}\n\t\t_ = s\n\t}\n\treturn s.check(n)\n", nil, ""},
		{"a variable of the package", "type S struct{}\n\nvar pv S\n\n", "s S", "", "\treturn pv.check(n)\n", nil, declWant},
		// check is declared on S itself, at depth 0 of the lookup: no embedded field,
		// whatever a platform declares it as, can stand in for it.
		{"a receiver that embeds a type, the method its own", "type E struct{}\n\ntype S struct{ E }\n\n", "s S", "", "\treturn s.check(n)\n", nil, ""},
		{"a receiver of a type declared through another that a platform declares otherwise", "type S T0\n\ntype T0 T1\n\n", "s S", "", "\treturn s.check(n)\n",
			files{"t_a.go": declFile(notg, "type T1 struct{}\n"), "t_b.go": declFile(tag, "type T1 struct{ a int }\n")}, declWant},
		{"a signature with a type that a platform declares otherwise", "type S struct{}\n\n", "s S", ", w W", "\treturn s.check(n, W{})\n",
			files{"w_a.go": declFile(notg, "type W struct{}\n"), "w_b.go": declFile(tag, "type W struct{ a int }\n")}, declWant},
		{"a signature with an error that a platform declares", "type S struct{}\n\n", "s S", "", "\treturn s.check(n)\n",
			files{"e_b.go": declFile(tag, "type error int\n")}, declWant},
		{"a signature with an any that a platform declares", "type S struct{}\n\n", "s S", ", xs ...any", "\treturn s.check(n)\n",
			files{"e_b.go": declFile(tag, "type any int\n")}, declWant},
		// The type of a parameter is looked into however it is built from another.
		{"a signature with a pointer to a type that a platform declares otherwise", "type S struct{}\n\n", "s S", ", w *W", "\treturn s.check(n, nil)\n", wVaries, declWant},
		{"a signature with a pointer to a type every platform declares alike", "type S struct{}\n\n", "s S", ", w *W", "\treturn s.check(n, nil)\n", wFixed, ""},
		{"a signature with an array of a type that a platform declares otherwise", "type S struct{}\n\n", "s S", ", w [2]W", "\treturn s.check(n, [2]W{})\n", wVaries, declWant},
		{"a signature with an array of a type every platform declares alike", "type S struct{}\n\n", "s S", ", w [2]W", "\treturn s.check(n, [2]W{})\n", wFixed, ""},
		{"a signature with a channel of a type that a platform declares otherwise", "type S struct{}\n\n", "s S", ", w chan W", "\treturn s.check(n, nil)\n", wVaries, declWant},
		{"a signature with a channel of a type every platform declares alike", "type S struct{}\n\n", "s S", ", w chan W", "\treturn s.check(n, nil)\n", wFixed, ""},
		{"a signature with a map to a type that a platform declares otherwise", "type S struct{}\n\n", "s S", ", w map[int]W", "\treturn s.check(n, nil)\n", wVaries, declWant},
		{"a signature with a map keyed by a type that a platform declares otherwise, the value fixed", "type S struct{}\n\n", "s S", ", w map[W]int", "\treturn s.check(n, nil)\n", wVaries, declWant},
		{"a signature with a map keyed by a type every platform declares alike, the value fixed", "type S struct{}\n\n", "s S", ", w map[W]int", "\treturn s.check(n, nil)\n", wFixed, ""},
		{"a signature with a map to a type every platform declares alike", "type S struct{}\n\n", "s S", ", w map[int]W", "\treturn s.check(n, nil)\n", wFixed, ""},
		// An interface written out is not shown to be the same on every platform: it may
		// embed a type that a platform declares otherwise.
		{"a signature with an interface written out", "type S struct{}\n\n", "s S", ", w interface{ M() }", "\treturn s.check(n, nil)\n", nil, declWant},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mk := func(chk string, guarded bool) files {
				g := ""
				if guarded {
					g = declGuard
				}
				chk = strings.Replace(chk, "(n int)", "(n int"+tc.params+")", 1)
				m := files{"g.go": declFile("", tc.decl+"func ("+tc.recv+") check"+chk+"\nfunc ("+tc.recv+") F(n int) error {\n"+g+tc.body+"}\n")}
				maps.Copy(m, tc.extra)
				return m
			}
			want := tc.want
			if want == declWant {
				want = "g.go:S.F  if n < 0" // the guard of a method is named by its receiver
			}
			if got := declVerdict(t, mk(declPlain, true), mk(declChk, false)); got != want {
				t.Errorf("removed = %q, want %q", got, want)
			}
		})
	}
}

// A method that a platform declares with another result type, reached through the
// receiver of a method of a type every platform declares: a call on what it returns is
// not on the receiver, whatever way the value is reached, so it is not followed.
func TestACallOnWhatAMethodOfAPlatformReturnsIsNotFollowed(t *testing.T) {
	const (
		tag  = "mutsweeptag"
		notg = "!mutsweeptag"
		decl = "type H struct{}\n\nvar cur H\n\ntype S struct{}\n\ntype U struct{}\n\n" +
			"func id[T any](x T) T { return x }\n\ntype W[T any] struct{ v T }\n\nfunc wrap[T any](x T) W[T] { return W[T]{x} }\n\n"
	)
	for _, tc := range []struct{ name, body string }{
		{"a direct chain", "\treturn h.get().check(n)\n"},
		{"a method value", "\tf := h.get\n\treturn f().check(n)\n"},
		{"a variable of the package", "\treturn cur.get().check(n)\n"},
		{"a generic identity", "\treturn id(h.get()).check(n)\n"},
		{"a generic wrapper, the type argument inferred", "\treturn wrap(h.get()).v.check(n)\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mk := func(chk string, guarded bool) map[string]string {
				g := ""
				if guarded {
					g = declGuard
				}
				return map[string]string{
					"g.go":   declFile("", decl+"func (U) check"+declPlain+"\nfunc (S) check"+chk+"\nfunc (h H) F(n int) error {\n"+g+tc.body+"}\n"),
					"t_a.go": declFile(notg, "func (H) get() S { return S{} }\n"),
					"t_b.go": declFile(tag, "func (H) get() U { return U{} }\n"),
				}
			}
			if got, want := declVerdict(t, mk(declPlain, true), mk(declChk, false)), "g.go:H.F  if n < 0"; got != want {
				t.Errorf("removed = %q, want %q", got, want)
			}
		})
	}
}

// The operand of a selector call is a parameter of the function, a receiver or an
// ordinary one, of a named type that is no interface; none of these is followed.
func TestASelectorCallIsFollowedOnAParameterOnlyWhenNothingMakesItAnotherValue(t *testing.T) {
	const decl = "type S int\n\ntype I interface{ check(n int) error }\n\nfunc (S) check"
	for _, tc := range []struct{ name, sig, body, want string }{
		{"a parameter", "(s S, n int)", "\treturn s.check(n)\n", ""},
		{"a pointer parameter", "(s *S, n int)", "\treturn s.check(n)\n", ""},
		{"a parameter an operator reads", "(s S, n int)", "\t_ = -s\n\treturn s.check(n)\n", ""},
		{"a parameter reassigned", "(s S, n int)", "\ts = S(0)\n\treturn s.check(n)\n", declWant},
		{"a parameter reassigned, other assignments after", "(s S, n int)", "\ts = S(0)\n\tx := 1\n\tx = 2\n\t_ = x\n\treturn s.check(n)\n", declWant},
		{"a name the checker does not resolve", "(s S, n int)", "\treturn nosuch.check(n)\n", declWant},
		{"a parameter of which the address is taken", "(s S, n int)", "\tp := &s\n\t_ = p\n\treturn s.check(n)\n", declWant},
		{"a parameter assigned in a closure", "(s S, n int)", "\tfunc() { s = S(0) }()\n\treturn s.check(n)\n", declWant},
		{"a parameter of an interface type", "(s I, n int)", "\treturn s.check(n)\n", declWant},
		{"a parameter of a type parameter", "[T I](s T, n int)", "\treturn s.check(n)\n", declWant},
		{"a variadic parameter", "(n int, ss ...S)", "\treturn ss[0].check(n)\n", declWant},
		{"a method nothing declares", "(s S, n int)", "\treturn s.nosuch(n)\n", declWant},
		{"a local variable", "(t S, n int)", "\tvar s S\n\t_ = t\n\treturn s.check(n)\n", declWant},
		{"a blank parameter and a name the checker does not resolve", "(_ S, n int)", "\treturn nosuch.check(n)\n", declWant},
		{"an operand that is a call", "(s S, n int)", "\treturn S(s).check(n)\n", declWant},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mk := func(chk string, guarded bool) map[string]string {
				g := ""
				if guarded {
					g = declGuard
				}
				return map[string]string{"g.go": declFile("", decl+chk+"\nfunc F"+tc.sig+" error {\n"+g+tc.body+"}\n")}
			}
			if got := declVerdict(t, mk(declPlain, true), mk(declChk, false)); got != tc.want {
				t.Errorf("removed = %q, want %q", got, tc.want)
			}
		})
	}
}
