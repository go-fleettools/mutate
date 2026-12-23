package main

import (
	"testing"
)

// A name that the receiver's name is redeclared as in an inner scope is a variable that
// is no parameter: a call on it runs the method of ITS type, which may well hold the
// moved guard, and is still not followed, because only a parameter is.
func TestACallOnALocalThatTakesTheNameOfTheReceiverIsNotFollowed(t *testing.T) {
	mk := func(chk string, guarded bool) map[string]string {
		g := ""
		if guarded {
			g = declGuard
		}
		return map[string]string{"g.go": declFile("", "type S struct{}\n\ntype T struct{}\n\n"+
			"func (S) check"+declPlain+"\nfunc (T) check"+chk+"\n"+
			"func (s S) F(n int) error {\n"+g+"\t{\n\t\ts := T{}\n\t\treturn s.check(n)\n\t}\n}\n")}
	}
	if got, want := declVerdict(t, mk(declPlain, true), mk(declChk, false)), "g.go:S.F  if n < 0"; got != want {
		t.Errorf("removed = %q, want %q", got, want)
	}
}

// A function of another file is followed only where no file a platform builds can
// mean its name otherwise. A method of that name which such a file declares is not what
// a bare call runs, so this is more than is needed: it is the contract, and the row
// pins it (shadows, removed.go).
func TestACalleeOfAnotherFileIsNotFollowedWhenAPlatformDeclaresAMethodOfItsName(t *testing.T) {
	mk := func(chk string, guarded bool, other bool) map[string]string {
		g := ""
		if guarded {
			g = declGuard
		}
		m := map[string]string{
			"g.go": declFile("", "func F(n int) error {\n"+g+"\treturn check(n)\n}\n"),
			"h.go": declFile("", "func check"+chk),
		}
		if other {
			m["t_b.go"] = declFile("mutsweeptag", "type T struct{}\n\nfunc (T) check"+declPlain)
		}
		return m
	}
	if got := declVerdict(t, mk(declPlain, true, false), mk(declChk, false, false)); got != "" {
		t.Errorf("control: removed = %q, want none", got)
	}
	if got := declVerdict(t, mk(declPlain, true, true), mk(declChk, false, true)); got != declWant {
		t.Errorf("removed = %q, want %q", got, declWant)
	}
}

// A method is followed only where the receiver of its declaration, and the type of the
// parameter the call is made on, are written as the type's own name. An alias in either
// is another type on a platform whose file declares it otherwise, and the method the
// call runs there may be one that does not hold the moved guard: refused, whichever file
// declares the alias.
func TestAMethodIsNotFollowedWhenAnAliasSpellsTheReceiverOrTheParameter(t *testing.T) {
	const (
		tag  = "mutsweeptag"
		notg = "!mutsweeptag"
		fsig = "func (s S) F(n int) error {\n"
	)
	type files = map[string]string
	call := func(guarded bool) string {
		g := ""
		if guarded {
			g = declGuard
		}
		return fsig + g + "\treturn s.check(n)\n}\n"
	}
	for _, tc := range []struct {
		name string
		mk   func(chk string, guarded bool) files
		want string
	}{
		{"two aliases that a build tag swaps", func(chk string, guarded bool) files {
			return files{
				"g.go": declFile("", "type S struct{}\n\ntype T struct{}\n\ntype U struct{}\n\n"+
					"func (A) check"+chk+"\nfunc (B) check"+declPlain+"\n"+call(guarded)),
				"t_a.go": declFile(notg, "type A = S\n\ntype B = U\n"),
				"t_b.go": declFile(tag, "type A = T\n\ntype B = S\n"),
			}
		}, "g.go:S.F  if n < 0"},
		{"an alias a tag points elsewhere and a method that the tagged file declares", func(chk string, guarded bool) files {
			return files{
				"g.go":   declFile("", "type S struct{}\n\ntype T struct{}\n\nfunc (A) check"+chk+"\n"+call(guarded)),
				"t_a.go": declFile(notg, "type A = S\n"),
				"t_b.go": declFile(tag, "type A = T\n\nfunc (S) check"+declPlain),
			}
		}, "g.go:S.F  if n < 0"},
		{"an alias of the receiver declared in a file every platform builds", func(chk string, guarded bool) files {
			return files{
				"g.go": declFile("", "type S struct{}\n\ntype A = S\n\nfunc (A) check"+chk+"\n"+call(guarded)),
			}
		}, "g.go:S.F  if n < 0"},
		{"an alias declared in a file every platform builds, of a type that a platform declares otherwise", func(chk string, guarded bool) files {
			return files{
				"g.go":   declFile("", "type S struct{}\n\ntype A = X\n\nfunc (A) check"+chk+"\n"+call(guarded)),
				"t_a.go": declFile(notg, "type X = S\n"),
				"t_b.go": declFile(tag, "type X struct{}\n"),
			}
		}, "g.go:S.F  if n < 0"},
		{"a parameter of an alias that a tag points elsewhere", func(chk string, guarded bool) files {
			g := ""
			if guarded {
				g = declGuard
			}
			return files{
				"g.go": declFile("", "type S struct{}\n\ntype T struct{}\n\nfunc (S) check"+chk+"\nfunc (T) check"+declPlain+
					"\nfunc F(s P, n int) error {\n"+g+"\treturn s.check(n)\n}\n"),
				"t_a.go": declFile(notg, "type P = S\n"),
				"t_b.go": declFile(tag, "type P = T\n"),
			}
		}, declWant},
		{"a parameter of an alias declared in a file every platform builds", func(chk string, guarded bool) files {
			g := ""
			if guarded {
				g = declGuard
			}
			return files{
				"g.go": declFile("", "type S struct{}\n\ntype P = S\n\nfunc (S) check"+chk+
					"\nfunc F(s P, n int) error {\n"+g+"\treturn s.check(n)\n}\n"),
			}
		}, declWant},
		{"a parameter of an alias of a pointer", func(chk string, guarded bool) files {
			g := ""
			if guarded {
				g = declGuard
			}
			return files{
				"g.go": declFile("", "type S struct{}\n\ntype P = *S\n\nfunc (S) check"+chk+
					"\nfunc F(s P, n int) error {\n"+g+"\treturn s.check(n)\n}\n"),
			}
		}, declWant},
		{"a parameter of a generic alias", func(chk string, guarded bool) files {
			g := ""
			if guarded {
				g = declGuard
			}
			return files{
				"g.go": declFile("", "type R[T any] struct{ x T }\n\ntype P[T any] = R[T]\n\nfunc (R[T]) check"+chk+
					"\nfunc F(s P[int], n int) error {\n"+g+"\treturn s.check(n)\n}\n"),
			}
		}, declWant},
		{"a receiver and a parameter that spell the type by its own name, a pointer and an instantiation", func(chk string, guarded bool) files {
			g := ""
			if guarded {
				g = declGuard
			}
			return files{
				"g.go": declFile("", "type R[T any] struct{ x T }\n\nfunc (*R[T]) check"+chk+
					"\nfunc F[T any](s *R[T], n int) error {\n"+g+"\treturn s.check(n)\n}\n"),
			}
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := declVerdict(t, tc.mk(declPlain, true), tc.mk(declChk, false)); got != tc.want {
				t.Errorf("removed = %q, want %q", got, tc.want)
			}
		})
	}
}
