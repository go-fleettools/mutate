package main

import "testing"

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
