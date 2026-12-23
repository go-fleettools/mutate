package main

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Round 14 (#91 review of 3bac6ec). H1: what the cached package check says about an
// object is compared with the file's own parse by IDENTITY, never by a position: the
// package is parsed into a file set of its own, where a sibling ordered before the
// file shifts every offset.

// The same clause must have the same verdict whether or not a file ordered before it
// declares things (the review's repro: x.go alone NOT JUDGED, with a.go before it a
// SURVIVED mutant equal to its own source).
func TestTheVerdictOnAClauseDoesNotDependOnTheFilesOrderedBeforeIt(t *testing.T) {
	const src = "package g\n\nimport \"time\"\n\nfunc F(n int) time.Time {\n\tswitch {\n\tcase n > 0:\n\t\treturn time.Now()\n\tdefault:\n\t\tvar zero time.Time\n\t\treturn zero\n\t}\n}\n"
	alone := defaultOf(t, src, nil)
	with := defaultOf(t, src, map[string]string{"a.go": "package g\n\nfunc A() int { return 1 }\n"})
	if !alone.mustJudge || alone.remedy == "" || alone.altTo != "" {
		t.Fatalf("control: the file alone must be NOT JUDGED with a remedy, got %+v", alone)
	}
	if with.mustJudge != alone.mustJudge || with.altTo != alone.altTo || with.remedy != alone.remedy {
		t.Fatalf("a sibling ordered before the file changed the verdict: alone (judge %v, mutant %q, remedy %q), with (judge %v, mutant %q, remedy %q)",
			alone.mustJudge, alone.altTo, alone.remedy, with.mustJudge, with.altTo, with.remedy)
	}
}

// A name another clause returns is carried to the default only when it is declared
// outside that clause. Where a sibling ordered before the file declares it at an
// offset that falls inside the clause, the cached positions say "inside".
func TestAValueDeclaredInASiblingIsOutsideTheClauseWhereverItSits(t *testing.T) {
	const src = "package g\n\nfunc F(n int) Namer {\n\tswitch {\n\tcase n == 2:\n\t\treturn std\n\tdefault:\n\t\treturn nil\n\t}\n}\n"
	const namer = "package g\n\ntype Namer interface{ Name() string }\n"
	at := strings.Index(src, "case n == 2")
	if at < 20 {
		t.Fatalf("the clause starts at %d, too early to hold a name of a sibling", at)
	}
	pad := at + 2 - len("package g\n\n// \nvar ")
	front := "package g\n\n// " + strings.Repeat("x", pad) + "\nvar std Namer\n"
	if got := strings.Index(front, "std"); got < at || got >= at+len("case n == 2:\n\t\treturn std") {
		t.Fatalf("the sibling declares std at %d, not inside the clause at %d", got, at)
	}
	control := defaultOf(t, src, map[string]string{"z.go": "package g\n\nvar std Namer\n", "k.go": namer})
	if !strings.HasSuffix(control.altTo, "return std") {
		t.Fatalf("control: mutation %q, want the value of the other clause", control.altTo)
	}
	got := defaultOf(t, src, map[string]string{"a.go": front, "k.go": namer})
	if got.altTo != control.altTo {
		t.Fatalf("a sibling ordered before the file changed the mutant: %q, want %q", got.altTo, control.altTo)
	}
}

// The cache gives the declarations of a file what a read of it alone gives, not only
// the types: what each name uses and what each declares are the objects of the same
// declarations.
func TestACachedPackageGivesTheSameUsesAndDefsAFileAloneDoes(t *testing.T) {
	dir, files := writePackage(t, 3)
	for name, text := range files {
		if name == "kind.go" {
			continue
		}
		fset, f := parsed(t, text)
		alone := pkgInfo(dir, name, fset, f)
		got := typedInfo(dir, name, fset, f, []byte(text))
		if alone == nil || got == nil {
			t.Fatalf("%s: no type information", name)
		}
		defs, uses := 0, 0
		ast.Inspect(f, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			if a, c := alone.Defs[id], got.Defs[id]; (a == nil) != (c == nil) || (a != nil && (a.Name() != c.Name() || a.Type().String() != c.Type().String())) {
				t.Errorf("%s: %s declares %v alone and %v from the cache", name, id.Name, a, c)
			}
			if a, c := alone.Uses[id], got.Uses[id]; (a == nil) != (c == nil) || (a != nil && (a.Name() != c.Name() || a.Type().String() != c.Type().String())) {
				t.Errorf("%s: %s uses %v alone and %v from the cache", name, id.Name, a, c)
			}
			if got.Defs[id] != nil {
				defs++
			}
			if got.Uses[id] != nil {
				uses++
			}
			return true
		})
		if defs == 0 || uses == 0 {
			t.Errorf("%s: the cache recorded %d declarations and %d uses for the file's own names", name, defs, uses)
		}
	}
}

// M1: the decision is the inverse of a list of spellings. A default is given a mutant
// only where its value is shown to be something else than the zero; every other value
// is NOT JUDGED with the remedy, in whatever way the zero is written.
func TestADefaultNotShownToDifferFromTheZeroIsNotJudgedWhateverTheSpelling(t *testing.T) {
	const head = "package g\n\ntype P struct{ n int }\n\nvar pz = P{}\n\nvar ps []int\n\nfunc F(n int) %s {\n\tswitch {\n\tcase n > 0:\n\t\treturn %s\n\tdefault:\n%s\n\t}\n}\n"
	for _, tt := range []struct{ name, typ, other, body string }{
		{"a dereference of new", "P", "P{n: n}", "\t\treturn *new(P)"},
		{"a variable declared from an empty literal", "P", "P{n: n}", "\t\tvar z = P{}\n\t\treturn z"},
		{"a variable defined from an empty literal", "P", "P{n: n}", "\t\tz := P{}\n\t\treturn z"},
		{"a variable of the package", "P", "P{n: n}", "\t\treturn pz"},
		{"a conversion of nil", "[]int", "[]int{n}", "\t\treturn []int(nil)"},
		{"a variable declared with no value", "P", "P{n: n}", "\t\tvar z P\n\t\treturn z"},
		{"a slice variable of the package", "[]int", "[]int{n}", "\t\treturn ps"},
		{"a variable defined from a dereference of new", "P", "P{n: n}", "\t\tz := *new(P)\n\t\treturn z"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := defaultOf(t, fmt.Sprintf(head, tt.typ, tt.other, tt.body), nil)
			if !g.mustJudge || g.altTo != "" || g.remedy == "" {
				t.Fatalf("want NOT JUDGED with a remedy and no mutant, got mustJudge %v, mutation %q, remedy %q", g.mustJudge, g.altTo, g.remedy)
			}
		})
	}
}

// The controls of M1: values that are shown to differ from the zero keep their mutant.
func TestADefaultShownToDifferFromTheZeroKeepsItsMutant(t *testing.T) {
	const head = "package g\n\ntype P struct{ n int }\n\nfunc mk(n int) P { return P{n: n} }\n\nfunc F(n int) %s {\n\tswitch {\n\tcase n > 0:\n\t\treturn %s\n\tdefault:\n%s\n\t}\n}\n"
	for _, tt := range []struct{ name, typ, other, body string }{
		{"a parameter", "int", "1", "\t\treturn n"},
		{"an expression of a parameter", "int", "1", "\t\treturn n * 2"},
		{"a call of the package", "P", "P{n: n}", "\t\treturn mk(n)"},
		{"a variable from a call", "P", "P{n: n}", "\t\tz := mk(n)\n\t\treturn z"},
		{"a literal that holds a value", "P", "P{}", "\t\treturn P{n: 1}"},
		{"the address of a literal", "*P", "nil", "\t\treturn &P{}"},
		{"a conversion of a parameter", "int64", "1", "\t\treturn int64(n)"},
		{"a non-zero constant", "int", "1", "\t\treturn 7"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := defaultOf(t, fmt.Sprintf(head, tt.typ, tt.other, tt.body), nil)
			if g.remedy != "" {
				t.Fatalf("a value shown to differ from the zero is judged, got remedy %q", g.remedy)
			}
		})
	}
}

// LOW 2: the cache holds the first siblingFiles+1 names of a directory; a file beyond
// them has no entry and is read for itself (bounded), once for each time it is asked
// about. The bound is what the test holds, from both sides of it.
func TestTheCacheBoundIsTheFirstSiblingFilesPlusOneNames(t *testing.T) {
	dir := t.TempDir()
	const total = siblingFiles + 50
	for i := range total {
		name := fmt.Sprintf("f%03d.go", i)
		src := fmt.Sprintf("package g\n\nfunc F%d(n int) int {\n\tswitch {\n\tcase n > 0:\n\t\treturn 1\n\tdefault:\n\t\treturn 0\n\t}\n}\n", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	last := fmt.Sprintf("f%03d.go", siblingFiles) // the siblingFiles+1-th name
	beyond := fmt.Sprintf("f%03d.go", siblingFiles+1)
	if packageOf(dir, last, "g") == nil {
		t.Errorf("%s is the %dth name and has no cache entry", last, siblingFiles+1)
	}
	if packageOf(dir, beyond, "g") != nil {
		t.Errorf("%s is beyond the bound and has a cache entry", beyond)
	}
	src, err := os.ReadFile(filepath.Join(dir, beyond))
	if err != nil {
		t.Fatal(err)
	}
	before := pkgInfoRuns.Load()
	for range 2 {
		gs, err := guardsIn(dir, beyond, src, false)
		if err != nil || len(gs) == 0 {
			t.Fatalf("a file beyond the bound gets no guards (%v, %d)", err, len(gs))
		}
	}
	if runs := pkgInfoRuns.Load() - before; runs != 2 {
		t.Errorf("a file beyond the bound ran the package read %d times for 2 questions, want one each", runs)
	}
}

// answers asks guardsIn about src under a deferred recover, so a mutant that makes the
// question panic is a named failure, not a crash of the test binary.
func fallbackOf(t *testing.T, name, src string) (has bool) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s: guardsIn failed to answer: %v", name, r)
		}
	}()
	gs, err := guardsIn("x", "x.go", []byte(src), false)
	if err != nil || len(gs) != 1 {
		t.Fatalf("%s: %d guards, err %v", name, len(gs), err)
	}
	return gs[0].altFrom != ""
}

const shapeHead = "package g\n\nimport \"errors\"\n\ntype P struct{ n int }\ntype T2 struct{}\n\nfunc (T2) mk() error { return nil }\nfunc mk() error     { return nil }\nfunc h()            {}\n\nvar pz = P{}\nvar t2 T2\nvar holder struct{ in T2 }\nvar _ = errors.New\n\n"

// Each shape decides whether a default keeps its fallback mutant (it is shown to
// differ from the zero) or is not judged (it may be the zero): a statement before the
// return that is no plain declaration, a conversion or `new` that runs nothing, a
// function, a typed value in an interface, and every call that is not a sentinel.
func TestEachShapeOfADefaultDecidesWhetherItKeepsItsMutant(t *testing.T) {
	for _, tt := range []struct {
		name, fn string
		fallback bool
	}{
		{"a const before the return", "func F(s string) P {\n\tswitch s {\n\tdefault:\n\t\tconst k = 1\n\t\treturn *new(P)\n\t}\n}\n", true},
		{"a type before the return", "func F(s string) P {\n\tswitch s {\n\tdefault:\n\t\ttype Q int\n\t\treturn *new(P)\n\t}\n}\n", true},
		{"an assignment before the return", "func F(s string) P {\n\tswitch s {\n\tdefault:\n\t\tvar z P\n\t\tz = P{n: 1}\n\t\treturn z\n\t}\n}\n", true},
		{"a conversion runs nothing", "func F(s string) int64 {\n\tswitch s {\n\tdefault:\n\t\tz := int64(0)\n\t\treturn z\n\t}\n}\n", false},
		{"new runs nothing", "func F(s string) P {\n\tswitch s {\n\tdefault:\n\t\tz := new(P)\n\t\treturn *z\n\t}\n}\n", false},
		{"a call of the package runs code", "func F(s string) P {\n\tswitch s {\n\tdefault:\n\t\tz := mk()\n\t\treturn *new(P)\n\t}\n}\n", true},
		{"a function of the package", "func F(s string) func() {\n\tswitch s {\n\tdefault:\n\t\treturn h\n\t}\n}\n", true},
		{"a typed value in an interface", "func F(s string) any {\n\tswitch s {\n\tdefault:\n\t\treturn any(pz)\n\t}\n}\n", true},
		{"a pointer conversion of an address", "func F(s string) *P {\n\tswitch s {\n\tdefault:\n\t\treturn (*P)(&pz)\n\t}\n}\n", true},
		{"a value of a package not read in an interface", "func F(s string) error {\n\tswitch s {\n\tdefault:\n\t\treturn other.Err{}\n\t}\n}\n", true},
		{"a sentinel from a call of the package", "var e1 = mk()\n\nfunc F(s string) (int, error) {\n\tswitch s {\n\tdefault:\n\t\treturn 0, e1\n\t}\n}\n", false},
		{"a sentinel from a method", "var e1 = t2.mk()\n\nfunc F(s string) (int, error) {\n\tswitch s {\n\tdefault:\n\t\treturn 0, e1\n\t}\n}\n", false},
		{"a sentinel from a chain", "var e1 = holder.in.mk()\n\nfunc F(s string) (int, error) {\n\tswitch s {\n\tdefault:\n\t\treturn 0, e1\n\t}\n}\n", false},
		{"a sentinel from another call of the package errors", "var e1 = errors.Join(errors.New(\"x\"))\n\nfunc F(s string) (int, error) {\n\tswitch s {\n\tdefault:\n\t\treturn 0, e1\n\t}\n}\n", false},
	} {
		src := shapeHead + tt.fn
		if strings.Contains(tt.fn, "other.") {
			src = strings.Replace(src, "import \"errors\"", "import (\n\t\"errors\"\n\t\"other\"\n)", 1)
		}
		if got := fallbackOf(t, tt.name, src); got != tt.fallback {
			t.Errorf("%s: has a fallback mutant %v, want %v", tt.name, got, tt.fallback)
		}
	}
}

// A zero spelled out is no value proven to differ from the zero: a literal is non-zero
// only when an element is proven non-zero (a slice or a map literal never is nil), and
// a conversion to an interface only when its operand is proven non-nil.
func TestAZeroSpelledOutIsNotJudgedAndAProvenValueKeepsItsMutant(t *testing.T) {
	for _, tt := range []struct {
		name, fn string
		fallback bool
	}{
		{"a nil converted to error", "func F(s string) error {\n\tswitch s {\n\tdefault:\n\t\treturn error(nil)\n\t}\n}\n", false},
		{"a nil converted to any", "func F(s string) any {\n\tswitch s {\n\tdefault:\n\t\treturn any(nil)\n\t}\n}\n", false},
		{"a nil converted to a parenthesised interface", "func F(s string) error {\n\tswitch s {\n\tdefault:\n\t\treturn (error)(nil)\n\t}\n}\n", false},
		{"a nil interface variable converted to its interface", "func F(s string) error {\n\tswitch s {\n\tdefault:\n\t\tvar err error\n\t\treturn error(err)\n\t}\n}\n", false},
		{"a keyed struct literal of zero elements", "func F(s string) P {\n\tswitch s {\n\tdefault:\n\t\treturn P{n: 0}\n\t}\n}\n", false},
		{"a positional struct literal of zero elements", "func F(s string) P {\n\tswitch s {\n\tdefault:\n\t\treturn P{0}\n\t}\n}\n", false},
		{"an array literal of zero elements", "func F(s string) [2]int {\n\tswitch s {\n\tdefault:\n\t\treturn [2]int{0, 0}\n\t}\n}\n", false},
		{"a struct literal with a proven non-zero element", "func F(s string) P {\n\tswitch s {\n\tdefault:\n\t\treturn P{n: 1}\n\t}\n}\n", true},
		{"an array literal with a proven non-zero element", "func F(s string) [2]int {\n\tswitch s {\n\tdefault:\n\t\treturn [2]int{0, 1}\n\t}\n}\n", true},
		{"an empty slice literal is no nil", "func F(s string) []int {\n\tswitch s {\n\tdefault:\n\t\treturn []int{}\n\t}\n}\n", true},
		{"a constant converted to any", "func F(s string) any {\n\tswitch s {\n\tdefault:\n\t\treturn any(0)\n\t}\n}\n", true},
		{"a parameter interface converted to its interface", "func F(s string, e error) error {\n\tswitch s {\n\tdefault:\n\t\treturn error(e)\n\t}\n}\n", true},
		{"a struct literal of zero elements put in an interface", "func F(s string) any {\n\tswitch s {\n\tdefault:\n\t\treturn P{n: 0}\n\t}\n}\n", true},
		{"a struct literal with an element read from a parameter", "func F(s string) P {\n\tswitch s {\n\tdefault:\n\t\treturn P{n: len(s)}\n\t}\n}\n", true},
		{"a struct literal of an unread package with a zero element", "func F(s string) other.P {\n\tswitch s {\n\tdefault:\n\t\treturn other.P{N: 0}\n\t}\n}\n", false},
		{"a struct literal of an unread package with a non-zero element", "func F(s string) other.P {\n\tswitch s {\n\tdefault:\n\t\treturn other.P{N: 1}\n\t}\n}\n", true},
	} {
		src := shapeHead + tt.fn
		if strings.Contains(tt.fn, "other.") {
			src = strings.Replace(src, "import \"errors\"", "import (\n\t\"errors\"\n\t\"other\"\n)", 1)
		}
		if got := fallbackOf(t, tt.name, src); got != tt.fallback {
			t.Errorf("%s: has a fallback mutant %v, want %v", tt.name, got, tt.fallback)
		}
	}
}

// A result of a type parameter has its constraint, an interface, for underlying type,
// but is the zero of the type it is instantiated with: a literal, a conversion or a
// constant spelled out is no proof of a non-zero. A floating literal that underflows
// is the zero of its type, whatever its spelling says. A map literal is no nil, and a
// conversion of what the checker has no type of is not read.
func TestAZeroOfATypeParameterAndAnUnderflowIsNotJudged(t *testing.T) {
	const gen = "func F[T %s](s string) T {\n\tswitch s {\n\tdefault:\n\t\treturn %s\n\t}\n}\n"
	for _, tt := range []struct {
		name, fn string
		fallback bool
	}{
		{"a keyed literal of a type parameter", fmt.Sprintf(gen, "~struct{ n int }", "T{n: 0}"), false},
		{"an empty literal of a type parameter", fmt.Sprintf(gen, "~struct{ n int }", "T{}"), false},
		{"a positional array literal of a type parameter", fmt.Sprintf(gen, "~[2]int", "T{0, 0}"), false},
		{"a conversion of a constant to a type parameter", fmt.Sprintf(gen, "~int", "T(0)"), false},
		{"an integer constant of a type parameter", fmt.Sprintf(gen, "~int", "0"), false},
		{"a string constant of a type parameter", fmt.Sprintf(gen, "~string", `""`), false},
		{"a parameter of a type parameter", "func F[T any](s string, v T) T {\n\tswitch s {\n\tdefault:\n\t\treturn v\n\t}\n}\n", true},
		{"a call that returns a type parameter", "func zeroOf[T any]() T {\n\tvar z T\n\treturn z\n}\n\nfunc F[T any](s string) T {\n\tswitch s {\n\tdefault:\n\t\treturn zeroOf[T]()\n\t}\n}\n", true},
		{"a conversion of a parameter to a type parameter", fmt.Sprintf(gen, "~string", "T(s)"), true},
		{"a conversion of a constant string to a type parameter", fmt.Sprintf(gen, "~string", `T("")`), false},
		{"a builtin of a constant string converted to a type parameter", fmt.Sprintf(gen, "~int", `T(len(""))`), false},
		{"a builtin of a constant array converted to a type parameter", fmt.Sprintf(gen, "~int", "T(cap([0]int{}))"), false},
		{"a builtin of constants converted to a type parameter", fmt.Sprintf(gen, "~int", "T(min(0, 1))"), false},
		{"a complex builtin of a constant converted to a type parameter", fmt.Sprintf(gen, "~float64", "T(real(0i))"), false},
		{"a builtin of a parameter converted to a type parameter", fmt.Sprintf(gen, "~int", "T(len(s))"), true},
		{"a float literal put in an interface field", "func F(s string) struct{ v any } {\n\tswitch s {\n\tdefault:\n\t\treturn struct{ v any }{v: 1e-400}\n\t}\n}\n", true},
		{"a positional float literal put in an interface array", "func F(s string) [1]any {\n\tswitch s {\n\tdefault:\n\t\treturn [1]any{1e-400}\n\t}\n}\n", true},
		{"an integer zero put in an interface field", "func F(s string) struct{ v any } {\n\tswitch s {\n\tdefault:\n\t\treturn struct{ v any }{v: 0}\n\t}\n}\n", true},
		{"a keyed literal naming no field", "func F(s string) struct{ v any } {\n\tswitch s {\n\tdefault:\n\t\treturn struct{ v any }{w: 1e-400}\n\t}\n}\n", false},
		{"a float literal that underflows", "type PF struct{ f float64 }\n\nfunc F(s string) PF {\n\tswitch s {\n\tdefault:\n\t\treturn PF{f: 1e-400}\n\t}\n}\n", false},
		{"a parenthesised float literal that underflows", "type PF struct{ f float64 }\n\nfunc F(s string) PF {\n\tswitch s {\n\tdefault:\n\t\treturn PF{f: (1e-400)}\n\t}\n}\n", false},
		{"a float32 array literal that underflows", "func F(s string) [1]float32 {\n\tswitch s {\n\tdefault:\n\t\treturn [1]float32{1e-46}\n\t}\n}\n", false},
		{"a positional float32 literal that underflows", "type PG struct{ f float32 }\n\nfunc F(s string) PG {\n\tswitch s {\n\tdefault:\n\t\treturn PG{1e-50}\n\t}\n}\n", false},
		{"an imaginary literal that underflows", "type PC struct{ c complex128 }\n\nfunc F(s string) PC {\n\tswitch s {\n\tdefault:\n\t\treturn PC{c: 1e-400i}\n\t}\n}\n", false},
		{"a float literal of an unread package that underflows", "func F(s string) other.P {\n\tswitch s {\n\tdefault:\n\t\treturn other.P{F: 1e-400}\n\t}\n}\n", false},
		{"a float literal that is no zero", "type PF struct{ f float64 }\n\nfunc F(s string) PF {\n\tswitch s {\n\tdefault:\n\t\treturn PF{f: 0.5}\n\t}\n}\n", true},
		{"an imaginary literal that is no zero", "type PC struct{ c complex128 }\n\nfunc F(s string) PC {\n\tswitch s {\n\tdefault:\n\t\treturn PC{c: 1i}\n\t}\n}\n", true},
		{"an empty map literal is no nil", "func F(s string) map[string]int {\n\tswitch s {\n\tdefault:\n\t\treturn map[string]int{}\n\t}\n}\n", true},
		{"a function literal is no nil", "func F(s string) func() {\n\tswitch s {\n\tdefault:\n\t\treturn func() {}\n\t}\n}\n", true},
		{"a float literal put in an interface slice", "func F(s string) []any {\n\tswitch s {\n\tdefault:\n\t\treturn []any{1e-400}\n\t}\n}\n", true},
		{"a float literal put in an interface map", "func F(s string) map[string]any {\n\tswitch s {\n\tdefault:\n\t\treturn map[string]any{\"k\": 1e-400}\n\t}\n}\n", true},
	} {
		src := shapeHead + tt.fn
		if strings.Contains(tt.fn, "other.") {
			src = strings.Replace(src, "import \"errors\"", "import (\n\t\"errors\"\n\t\"other\"\n)", 1)
		}
		if got := fallbackOf(t, tt.name, src); got != tt.fallback {
			t.Errorf("%s: has a fallback mutant %v, want %v", tt.name, got, tt.fallback)
		}
	}
}

// An operand the checker recorded no type for is not read: the whole conversion is
// then not resolved either, so only a direct call reaches the guard, which answers
// unknown without looking at a type that is not there.
func TestAConversionToAnInterfaceOfAnOperandWithNoTypeIsUnknown(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("interfaceConversionKind failed to answer: %v", r)
		}
	}()
	r := fnResult{typ: types.Universe.Lookup("error").Type()}
	if got := interfaceConversionKind(ast.NewIdent("x"), r, newInfo(), nil); got != kindUnknown {
		t.Errorf("an operand with no type: kind %v, want unknown", got)
	}
}

// A floating literal is non-zero only by a value the checker holds with a type: none,
// no type, a value it could not compute and a type it never gave (untyped) are each
// not read, whereas a typed non-zero value is.
func TestAFloatingConstantIsReadOnlyByATypedValue(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("floatConstNonZero failed to answer: %v", r)
		}
	}()
	one := constant.MakeInt64(1)
	for _, tt := range []struct {
		name string
		tv   types.TypeAndValue
		want bool
	}{
		{"a typed non-zero value", types.TypeAndValue{Type: types.Typ[types.Float64], Value: one}, true},
		{"a typed zero value", types.TypeAndValue{Type: types.Typ[types.Float64], Value: constant.MakeInt64(0)}, false},
		{"no value", types.TypeAndValue{Type: types.Typ[types.Float64]}, false},
		{"no type", types.TypeAndValue{Value: one}, false},
		{"a value the checker could not compute", types.TypeAndValue{Type: types.Typ[types.Float64], Value: constant.MakeUnknown()}, false},
		{"an untyped value", types.TypeAndValue{Type: types.Typ[types.UntypedFloat], Value: one}, false},
	} {
		e := ast.NewIdent("x")
		info := newInfo()
		info.Types[e] = tt.tv
		if got := floatConstNonZero(e, info); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
	if floatConstNonZero(ast.NewIdent("x"), nil) {
		t.Error("no types: read as non-zero")
	}
}

// A question asked with no types, or about a place outside every function, is
// answered, not a crash.
func TestTheHelpersOfTheUnknownJudgementAnswerWithoutTypes(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", "package g\n\nimport \"errors\"\n\nvar a = errors.New(\"x\")\n\nfunc F(n int) int {\n\treturn n\n}\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	try := func(name string, fn func() bool) {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("%s failed to answer: %v", name, r)
			}
		}()
		if !fn() {
			t.Errorf("%s: wrong answer", name)
		}
	}
	try("conversionOrNew with no types", func() bool {
		return !conversionOrNew(&ast.CallExpr{Fun: ast.NewIdent("new")}, nil)
	})
	inF := f.Decls[len(f.Decls)-1].Pos() + 1 // inside F, which has a parameter
	try("paramsAt with no types", func() bool { return len(paramsAt(f, inF, nil)) == 0 })
	try("paramsAt outside a function", func() bool { return len(paramsAt(f, f.Package, newInfo())) == 0 })
	try("sentinelsOf with no types", func() bool { return len(sentinelsOf(f, nil)) == 0 })
}

// The parser gives every function type a parameter list, empty or not, which is why
// paramsAt does not test it for nil: a function with no parameter, a literal with none
// and one with one are all answered.
func TestAParsedFunctionTypeAlwaysHasAParameterList(t *testing.T) {
	const src = "package g\n\nfunc A() {}\n\nvar B = func() {}\n\nfunc C(n int) int { return n }\n"
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if ft, ok := n.(*ast.FuncType); ok && ft.Params == nil {
			t.Errorf("a function type at %v has no parameter list", fset.Position(ft.Pos()))
		}
		return true
	})
	info := checkedInfo("g", fset, []*ast.File{f})
	for i, want := range []int{0, 0, 1} {
		var pos token.Pos
		switch i {
		case 0:
			pos = f.Decls[0].Pos() + 1
		case 1:
			pos = f.Decls[1].(*ast.GenDecl).Specs[0].(*ast.ValueSpec).Values[0].Pos() + 1
		case 2:
			pos = f.Decls[2].Pos() + 1
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("paramsAt of function %d failed to answer: %v", i, r)
				}
			}()
			if got := len(paramsAt(f, pos, info)); got != want {
				t.Errorf("paramsAt of function %d: %d parameters, want %d", i, got, want)
			}
		}()
	}
}

// A sentinel built by errors.New or fmt.Errorf is shown not to be nil, so a default
// returning it keeps its mutant; a variable of unknown content is not judged.
func TestASentinelOfErrorsNewIsNonZeroAndAnyOtherPackageVariableIsUnknown(t *testing.T) {
	const head = "package g\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n)\n\n"
	const fn = "\nfunc F(s string) (int, error) {\n\tswitch s {\n\tdefault:\n\t\treturn 0, e\n\t}\n}\n"
	for _, tt := range []struct {
		decl     string
		fallback bool
	}{
		{"var e = errors.New(\"x\")\nvar _ = fmt.Sprint\n", true},
		{"var e = fmt.Errorf(\"x %d\", 1)\nvar _ = errors.New\n", true},
		{"var nilErr error\nvar e = nilErr\nvar _ = fmt.Sprint\nvar _ = errors.New\n", false},
		{"var e error\nvar _ = fmt.Sprint\nvar _ = errors.New\n", false},
	} {
		if got := fallbackOf(t, tt.decl, head+tt.decl+fn); got != tt.fallback {
			t.Errorf("%q: has a fallback mutant %v, want %v", tt.decl, got, tt.fallback)
		}
	}
}

// The type an element is put in is read from the checker, and a question the checker
// did not answer, or a position past the fields, answers nothing rather than crash.
func TestTheTypeAnElementIsPutInIsReadFromTheChecker(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("elementType or isInterfaceType failed to answer: %v", r)
		}
	}()
	anyT := types.NewInterfaceType(nil, nil)
	st := types.NewStruct([]*types.Var{
		types.NewField(token.NoPos, nil, "a", types.Typ[types.Int], false),
		types.NewField(token.NoPos, nil, "b", anyT, false),
	}, nil)
	lit := &ast.CompositeLit{}
	info := newInfo()
	if got := elementType(lit, 0, nil, nil); got != nil {
		t.Errorf("no types: %v, want nil", got)
	}
	if got := elementType(lit, 0, nil, info); got != nil {
		t.Errorf("a literal the checker did not see: %v, want nil", got)
	}
	info.Types[lit] = types.TypeAndValue{Type: st}
	if got := elementType(lit, 1, nil, info); got != anyT {
		t.Errorf("second field by position: %v, want the interface", got)
	}
	if got := elementType(lit, 2, nil, info); got != nil {
		t.Errorf("a position past the fields: %v, want nil", got)
	}
	if got := elementType(lit, 0, ast.NewIdent("b"), info); got != anyT {
		t.Errorf("a field by name: %v, want the interface", got)
	}
	if got := elementType(lit, 0, ast.NewIdent("zz"), info); got != nil {
		t.Errorf("a name no field has: %v, want nil", got)
	}
	for name, typ := range map[string]types.Type{
		"array": types.NewArray(anyT, 2),
		"slice": types.NewSlice(anyT),
		"map":   types.NewMap(types.Typ[types.String], anyT),
	} {
		info.Types[lit] = types.TypeAndValue{Type: typ}
		if got := elementType(lit, 1, nil, info); got != anyT {
			t.Errorf("%s element: %v, want the interface", name, got)
		}
	}
	if isInterfaceType(nil) {
		t.Error("nil read as an interface")
	}
	if !isInterfaceType(anyT) {
		t.Error("an interface not read as one")
	}
	if isInterfaceType(types.Typ[types.Int]) {
		t.Error("int read as an interface")
	}
	tp := types.NewTypeParam(types.NewTypeName(token.NoPos, nil, "T", nil), anyT)
	if isInterfaceType(tp) {
		t.Error("a type parameter read as an interface")
	}
}

// A sibling that is too big to read is left out of the package a file is checked with:
// a name only it declares is then unresolved, and with a readable sibling it resolves.
func TestAnOversizeSiblingIsLeftOutOfThePackageAFileIsCheckedWith(t *testing.T) {
	src := "package g\n\nfunc F() int { return N }\n"
	decl := "package g\n\nconst N = 1\n"
	for _, tt := range []struct {
		name string
		body string
		want bool
	}{
		{"a readable sibling", decl, true},
		{"a sibling over the limit", decl + "// " + strings.Repeat("x", siblingBytes), false},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "sib.go"), []byte(tt.body), 0o600); err != nil {
			t.Fatal(err)
		}
		fset, f := parsed(t, src)
		got := false
		if info := pkgInfo(dir, "a.go", fset, f); info != nil {
			ast.Inspect(f, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && id.Name == "N" {
					got = info.Types[id].Value != nil
				}
				return true
			})
		}
		if got != tt.want {
			t.Errorf("%s: the constant of the sibling is read %v, want %v", tt.name, got, tt.want)
		}
	}
}

// What was recorded for one parse of a file is carried to another parse of the same
// bytes, a parse that keeps its comments or not; with no types, or a walk that does not
// meet the same nodes, there is no answer.
func TestWhatWasRecordedForOneParseIsCarriedToAnother(t *testing.T) {
	text := "package g\n\n// a comment\nvar a = 1 // another\n"
	fset := token.NewFileSet()
	from, err := parser.ParseFile(fset, "g.go", text, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	to, err := parser.ParseFile(token.NewFileSet(), "g.go", text, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := checkedInfo("g", fset, []*ast.File{from})
	if info == nil {
		t.Fatal("the control file is not checked")
	}
	out := translate(info, from, to)
	if out == nil || len(out.Types) == 0 || len(out.Types) != len(info.Types) {
		t.Fatalf("a parse without comments: %v, want every recorded type carried", out)
	}
	if translate(nil, from, to) != nil {
		t.Error("no types: an answer")
	}
	other, err := parser.ParseFile(token.NewFileSet(), "g.go", text+"var b = 2\n", 0)
	if err != nil {
		t.Fatal(err)
	}
	if translate(info, from, other) != nil {
		t.Error("a file with other nodes: an answer")
	}
}

// panicFree is true of a name and of a name of an imported package, and of nothing
// else: a selector on anything but a name can panic.
func TestASelectorOnAnythingButANameCanPanic(t *testing.T) {
	for _, tt := range []struct {
		expr string
		want bool
	}{
		{"a.b.c", false},
		{"f().b", false},
		{"a", true},
	} {
		e, err := parser.ParseExpr(tt.expr)
		if err != nil {
			t.Fatal(err)
		}
		if got := panicFree(e, newInfo()); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.expr, got, tt.want)
		}
	}
}

// A name a type-switch clause declares, and a function literal, mean something else in
// another clause; a name declared outside the clause means the same.
func TestWhatAClauseDeclaresIsNotUsedOutsideIt(t *testing.T) {
	src := "package g\n\nvar lit = func() {}\n\nfunc F(x any) int {\n\tswitch v := x.(type) {\n\tcase int:\n\t\treturn v\n\t}\n\treturn 0\n}\n"
	fset, f := parsed(t, src)
	info := checkedInfo("g", fset, []*ast.File{f})
	if info == nil {
		t.Fatal("the control file is not checked")
	}
	var cl *ast.CaseClause
	var fl *ast.FuncLit
	var inner, outer *ast.Ident
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CaseClause:
			cl = x
			inner = x.Body[0].(*ast.ReturnStmt).Results[0].(*ast.Ident)
		case *ast.FuncLit:
			fl = x
		case *ast.TypeAssertExpr:
			outer = x.X.(*ast.Ident)
		}
		return true
	})
	if cl == nil || fl == nil || inner == nil || outer == nil {
		t.Fatal("the control file lacks a node")
	}
	for _, tt := range []struct {
		name string
		e    ast.Expr
		want bool
	}{
		{"the variable the clause declares", inner, false},
		{"a function literal", fl, false},
		{"a name declared outside the clause", outer, true},
	} {
		if got := usesOutside(tt.e, cl, info); got != tt.want {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}
