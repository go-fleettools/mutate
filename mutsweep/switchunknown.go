package main

import (
	"go/ast"
	"go/build/constraint"
	"go/token"
	"go/types"
	"strings"
)

// A default whose zero is not recognised must never get a mutant equal to its own
// source (#91 N1): the fallback returns the zero of every result in place of the body,
// and where the body already did, no test can tell the two apart, a survivor with no
// remedy. Imports are not resolved, so `time.Time{}`, `token.ILLEGAL` and
// `time.Duration(0)` are values the checker has nothing on, and a zero can hide in a
// parenthesis or in a `var zero T` that is returned. Where it cannot be told, the
// guard is NOT JUDGED, with the remedy below, and refuses: it never accepts.

// unknownRemedy is what a NOT JUDGED default of this kind says to do about it.
const unknownRemedy = "its default returns a value this tool cannot show to be zero or not (an import is not " +
	"resolved, a file of the package is constrained by a build tag): return a constant or a literal the " +
	"package declares, or `nil`, so that the zero is spelled where it can be read"

// zeroDefaultUnknown says whether the default clause cc, which is not shown to be a
// zero return, may still be one: its last statement is a return of results each of
// which is a zero or a value this tool cannot tell from one, and one at least is the
// latter. A result that is plainly something else (a parameter, a call of a function of
// the package, a non-zero constant) makes the fallback a mutant, as before.
func zeroDefaultUnknown(cc *ast.CaseClause, rs []fnResult, f *ast.File, info *types.Info) bool {
	if len(cc.Body) == 0 || len(rs) == 0 {
		return false
	}
	ret, isRet := cc.Body[len(cc.Body)-1].(*ast.ReturnStmt)
	if !isRet || len(ret.Results) != len(rs) {
		return false
	}
	// What comes before the return must not do anything a test sees but declare.
	for _, s := range cc.Body[:len(cc.Body)-1] {
		if d, ok := s.(*ast.DeclStmt); !ok || d.Decl.(*ast.GenDecl).Tok != token.VAR {
			return false
		}
	}
	bare := bareVars(f)
	unknown := false
	for i, e := range ret.Results {
		switch zeroKind(e, rs[i], info, bare) {
		case kindNonZero:
			return false
		case kindUnknown:
			unknown = true
		}
	}
	return unknown
}

type zeroness int

const (
	kindZero zeroness = iota
	kindUnknown
	kindNonZero
)

// zeroKind classifies e, the value of result r: its zero, a value that is not, or one
// this tool cannot say.
func zeroKind(e ast.Expr, r fnResult, info *types.Info, bare *bareSet) zeroness {
	if staticZero(e, r, info) {
		return kindZero
	}
	e = ast.Unparen(e)
	var tv types.TypeAndValue
	if info != nil {
		tv = info.Types[e]
	}
	resolved := tv.Type != nil && tv.Type != types.Typ[types.Invalid] && tv.Type.Underlying() != types.Typ[types.Invalid]
	if id, ok := e.(*ast.Ident); ok {
		var obj types.Object
		if info != nil {
			obj = info.Uses[id]
		}
		if bare.has(id, obj) {
			return kindUnknown
		}
		if obj == nil && !resolved {
			return kindUnknown // a name nothing declares here: a constant of a file left out
		}
		if _, isVar := obj.(*types.Var); isVar {
			return kindNonZero // a parameter or a variable: its value comes from the caller
		}
	}
	if resolved {
		// A constant that is no zero (staticZero said so), or what the checker has the
		// type of and no constant for: a value of the code.
		return kindNonZero
	}
	// The checker has nothing on e. A value put in an interface is no zero of it.
	if _, iface := r.typ.Underlying().(*types.Interface); iface {
		return kindNonZero
	}
	switch x := e.(type) {
	case *ast.SelectorExpr, *ast.Ident:
		return kindUnknown
	case *ast.CompositeLit:
		if len(x.Elts) == 0 {
			return kindUnknown
		}
	case *ast.CallExpr:
		// A conversion of a constant of a type of another package: `time.Duration(0)`.
		if len(x.Args) == 1 {
			switch ast.Unparen(x.Fun).(type) {
			case *ast.SelectorExpr, *ast.Ident, *ast.ArrayType, *ast.StarExpr:
				return kindUnknown
			}
		}
	}
	return kindNonZero
}

// bareSet holds the variables of a file that are declared with no value: `var zero T`.
type bareSet struct {
	pos   map[token.Pos]bool
	names map[string]bool
}

func bareVars(f *ast.File) *bareSet {
	b := &bareSet{pos: map[token.Pos]bool{}, names: map[string]bool{}}
	ast.Inspect(f, func(n ast.Node) bool {
		if vs, ok := n.(*ast.ValueSpec); ok && len(vs.Values) == 0 {
			for _, id := range vs.Names {
				b.pos[id.Pos()] = true
				b.names[id.Name] = true
			}
		}
		return true
	})
	return b
}

// has says whether id names such a variable: by where the checker says it is declared,
// by its name where the checker did not resolve it.
func (b *bareSet) has(id *ast.Ident, obj types.Object) bool {
	if b == nil {
		return false
	}
	if obj != nil {
		return b.pos[obj.Pos()]
	}
	return b.names[id.Name]
}

// platformFile says whether a file is read for one platform only: by the build
// constraint it opens with, or by the GOOS and GOARCH its name ends in. Which platform
// the sweep runs on differs from one machine to the next, so such a file is left out of
// the package this tool reads, and what only it declares is unresolved: never taken
// from whichever of two files that exclude each other came first (#91 N1b).
func platformFile(name string, f *ast.File) bool {
	base := strings.TrimSuffix(name, ".go")
	if _, rest, ok := strings.Cut(base, "_"); ok {
		parts := strings.Split(rest, "_")
		last := parts[len(parts)-1]
		if knownOS[last] || knownArch[last] {
			return true
		}
	}
	for _, cg := range f.Comments {
		if cg.Pos() >= f.Package {
			break
		}
		for _, c := range cg.List {
			if constraint.IsGoBuild(c.Text) || constraint.IsPlusBuild(c.Text) {
				return true
			}
		}
	}
	return false
}

var knownOS = setOf("aix", "android", "darwin", "dragonfly", "freebsd", "hurd", "illumos", "ios", "js", "linux",
	"nacl", "netbsd", "openbsd", "plan9", "solaris", "wasip1", "windows", "zos")

var knownArch = setOf("386", "amd64", "amd64p32", "arm", "armbe", "arm64", "arm64be", "loong64", "mips", "mipsle",
	"mips64", "mips64le", "mips64p32", "mips64p32le", "ppc", "ppc64", "ppc64le", "riscv", "riscv64", "s390",
	"s390x", "sparc", "sparc64", "wasm")

func setOf(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}
