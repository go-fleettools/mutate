package main

import (
	"fmt"
	"go/ast"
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
		gs, err := guardsIn("x", "x.go", []byte(head+tt.decl+fn), false)
		if err != nil {
			t.Fatal(err)
		}
		if len(gs) != 1 {
			t.Fatalf("%q: %d guards", tt.decl, len(gs))
		}
		if got := gs[0].altFrom != ""; got != tt.fallback {
			t.Errorf("%q: has a fallback mutant %v, want %v", tt.decl, got, tt.fallback)
		}
	}
}
