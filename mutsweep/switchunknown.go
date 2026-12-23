package main

import (
	"go/ast"
	"go/build/constraint"
	"go/constant"
	"go/token"
	"go/types"
	"strings"
)

// A default whose value is not PROVEN to differ from the zero must never get a mutant
// equal to its own source (#91 N1, and its review M1): the fallback returns the zero
// of every result in place of the body, and where the body already did, no test can
// tell the two apart, a survivor with no remedy. Imports are not resolved, so
// `time.Time{}`, `token.ILLEGAL` and `time.Duration(0)` are values the checker has
// nothing on, and a zero hides as easily in a parenthesis, in a `var zero T`, in
// `z := P{}`, in `*new(P)`, in a variable of the package or in `[]int(nil)`. The
// decision is the inverse of listing those spellings: the fallback is a mutant only
// where the value is shown to be something else (a non-zero constant, a literal that
// holds values, a parameter, what a call returns); any other value the guard is NOT
// JUDGED, with the remedy below, and refuses: it never accepts.

// unknownRemedy is what a NOT JUDGED default of this kind says to do about it.
const unknownRemedy = "its default returns a value this tool cannot show to be zero or not (an import is not " +
	"resolved, a variable or a conversion holds it, a file of the package is constrained by a build tag): " +
	"return a constant or a literal the package declares, or `nil`, so that the zero is spelled where it can be read"

// zeroDefaultUnknown says whether the default clause cc, which is not shown to be a
// zero return, may still be one: its last statement is a return of results each of
// which is a zero or a value this tool cannot tell from one, and one at least is the
// latter. A result that is shown to be something else (a parameter, what a call of
// the package returns, a non-zero constant) makes the fallback a mutant, as before.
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
		if !declaresOnly(s, info) {
			return false
		}
	}
	params := paramsAt(f, cc.Pos(), info)
	for obj := range sentinelsOf(f, info) {
		params[obj] = true
	}
	unknown := false
	for i, e := range ret.Results {
		switch zeroKind(e, rs[i], info, params) {
		case kindNonZero:
			return false
		case kindUnknown:
			unknown = true
		}
	}
	return unknown
}

// declaresOnly says whether s only declares variables from values that run no code:
// `var z T`, `var z = P{}`, `z := P{}`.
func declaresOnly(s ast.Stmt, info *types.Info) bool {
	var values []ast.Expr
	switch x := s.(type) {
	case *ast.DeclStmt:
		gd, ok := x.Decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			return false
		}
		for _, sp := range gd.Specs {
			values = append(values, sp.(*ast.ValueSpec).Values...)
		}
	case *ast.AssignStmt:
		if x.Tok != token.DEFINE {
			return false
		}
		values = x.Rhs
	default:
		return false
	}
	for _, v := range values {
		if runsCode(v, info) {
			return false
		}
	}
	return true
}

// runsCode says whether evaluating e calls anything but a conversion or the builtin
// `new`, which a test could see.
func runsCode(e ast.Expr, info *types.Info) bool {
	runs := false
	ast.Inspect(e, func(n ast.Node) bool {
		if c, ok := n.(*ast.CallExpr); ok && !conversionOrNew(c, info) {
			runs = true
		}
		return !runs
	})
	return runs
}

// conversionOrNew says whether the call c is a conversion to a type or a call of
// the builtin `new`.
func conversionOrNew(c *ast.CallExpr, info *types.Info) bool {
	if info == nil {
		return false
	}
	if info.Types[c.Fun].IsType() {
		return true
	}
	if id, ok := ast.Unparen(c.Fun).(*ast.Ident); ok {
		b, isBuiltin := info.Uses[id].(*types.Builtin)
		return isBuiltin && b.Name() == "new"
	}
	return false
}

// paramsAt is the receiver and the parameters of every function that holds pos, by
// object: the values the caller of the function chooses.
func paramsAt(f *ast.File, pos token.Pos, info *types.Info) map[types.Object]bool {
	params := map[types.Object]bool{}
	if info == nil {
		return params
	}
	// What every function around pos is given: the receiver and the parameters of the
	// one it is in, and of those it is a closure of, are chosen by a caller.
	add := func(fields []*ast.Field) {
		for _, fld := range fields {
			for _, id := range fld.Names {
				if obj := info.Defs[id]; obj != nil {
					params[obj] = true
				}
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			if x.Pos() <= pos && pos < x.End() {
				if x.Recv != nil {
					add(x.Recv.List)
				}
				add(x.Type.Params.List) // a parsed FuncType always has Params
			}
		case *ast.FuncLit:
			if x.Pos() <= pos && pos < x.End() {
				add(x.Type.Params.List)
			}
		}
		return true
	})
	return params
}

// sentinelsOf is the package-level variables of f that are shown not to be nil: each
// is declared from `errors.New(...)` or `fmt.Errorf(...)`, which never return nil. A
// variable declared any other way holds whatever was put in it, so it is not here.
func sentinelsOf(f *ast.File, info *types.Info) map[types.Object]bool {
	out := map[types.Object]bool{}
	if info == nil {
		return out
	}
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, sp := range gd.Specs {
			vs := sp.(*ast.ValueSpec)
			if len(vs.Values) != len(vs.Names) {
				continue
			}
			for i, v := range vs.Values {
				if !neverNilConstructor(v, info) {
					continue
				}
				if obj := info.Defs[vs.Names[i]]; obj != nil {
					out[obj] = true
				}
			}
		}
	}
	return out
}

// neverNilConstructor says whether e is a call of errors.New or fmt.Errorf.
func neverNilConstructor(e ast.Expr, info *types.Info) bool {
	c, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	// The imports are not read (noImports), so the call itself is unresolved: the
	// package it names is, by the import the file declares.
	x, _ := ast.Unparen(sel.X).(*ast.Ident) // nil if it is not a name: Uses[nil] holds nothing
	pn, ok := info.Uses[x].(*types.PkgName)
	if !ok {
		return false
	}
	switch pn.Imported().Path() + "." + sel.Sel.Name {
	case "errors.New", "fmt.Errorf":
		return true
	}
	return false
}

type zeroness int

const (
	kindZero zeroness = iota
	kindUnknown
	kindNonZero
)

// zeroKind classifies e, the value of result r: its zero, a value that is shown not
// to be, or one this tool cannot say. params is the set of parameters of the function.
func zeroKind(e ast.Expr, r fnResult, info *types.Info, params map[types.Object]bool) zeroness {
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
		if obj == nil && !resolved {
			return kindUnknown // a name nothing declares here: a constant of a file left out
		}
		if _, isFunc := obj.(*types.Func); isFunc && resolved {
			return kindNonZero // a function of the package is never nil
		}
		if _, isVar := obj.(*types.Var); isVar {
			if params[obj] {
				return kindNonZero // its value comes from the caller
			}
			// A local or a variable of the package holds whatever was put in it: `var
			// zero T`, `z := P{}`, `var pz = P{}`.
			return kindUnknown
		}
	}
	// A type parameter's underlying type is its constraint, an interface: `T{}`,
	// `T(0)`, `return 0` and `return ""` of a result of type T are the zero of the type
	// it is instantiated with, so no value spelled out is shown non-zero.
	if _, isParam := r.typ.(*types.TypeParam); isParam {
		// A value the caller or a call decides still proves a mutant (`T(s)`, `mk[T]()`).
		if _, isLit := e.(*ast.CompositeLit); !isLit && resolved && tv.Value == nil && dependsOnInput(e, info, params) {
			return kindNonZero
		}
		return kindUnknown
	}
	if resolved {
		return resolvedKind(e, r, tv, info, params)
	}
	// The checker has nothing on e. A value put in an interface is no zero of it.
	if _, iface := r.typ.Underlying().(*types.Interface); iface {
		return kindNonZero
	}
	switch x := e.(type) {
	case *ast.SelectorExpr, *ast.Ident:
		return kindUnknown
	case *ast.CompositeLit:
		return elementsKind(x, info, params)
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

// resolvedKind is zeroKind for an expression the checker has the type of, which
// staticZero did not show to be a zero: non-zero only where something shows it.
func resolvedKind(e ast.Expr, r fnResult, tv types.TypeAndValue, info *types.Info, params map[types.Object]bool) zeroness {
	if tv.Value != nil {
		return kindNonZero // a constant, and staticZero said it is no zero of this result
	}
	switch x := e.(type) {
	case *ast.FuncLit:
		return kindNonZero // a function is never nil
	case *ast.CompositeLit:
		return literalKind(x, r, tv, info, params)
	case *ast.UnaryExpr:
		if x.Op == token.AND {
			return kindNonZero // the address of something is no nil
		}
	case *ast.CallExpr:
		// A conversion keeps what it converts: `[]int(nil)` is the zero its operand is.
		if len(x.Args) == 1 && info.Types[x.Fun].IsType() {
			if _, iface := r.typ.Underlying().(*types.Interface); iface {
				return interfaceConversionKind(x.Args[0], r, info, params)
			}
			if zeroKind(x.Args[0], r, info, params) == kindNonZero {
				return kindNonZero
			}
			// A zero the conversion hides is not one staticZero reads, so the clause
			// is no zero return that can be taken out: it is not judged either.
			return kindUnknown
		}
	}
	if dependsOnInput(e, info, params) {
		return kindNonZero
	}
	return kindUnknown
}

// literalKind is the kind of a composite literal staticZero did not show to be a zero:
// non-zero when it is a value put in an interface, or a slice or a map (never nil, even
// empty), or when one of its elements is PROVEN non-zero. `P{n: 0}` and `[2]int{0, 0}`
// are the zero of their type spelled out, which this tool does not read: not judged.
func literalKind(lit *ast.CompositeLit, r fnResult, tv types.TypeAndValue, info *types.Info, params map[types.Object]bool) zeroness {
	if _, iface := r.typ.Underlying().(*types.Interface); iface {
		return kindNonZero // a value of any type in an interface is no nil
	}
	switch tv.Type.Underlying().(type) {
	case *types.Slice, *types.Map:
		return kindNonZero
	}
	return elementsKind(lit, info, params)
}

// elementsKind is kindNonZero when an element of lit is proven non-zero, else
// kindUnknown: a literal whose elements are all zero, or unread, may be the zero.
func elementsKind(lit *ast.CompositeLit, info *types.Info, params map[types.Object]bool) zeroness {
	for i, el := range lit.Elts {
		var key ast.Expr
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			key, el = kv.Key, kv.Value
		}
		if bl, ok := ast.Unparen(el).(*ast.BasicLit); ok {
			if isInterfaceType(elementType(lit, i, key, info)) {
				return kindNonZero // a value put in an interface is no nil, whatever it rounds to
			}
			if floatingKind(bl.Kind) {
				// `1e-400` spells a non-zero and is rounded to the zero of its type:
				// only the value the checker holds for the type says.
				if floatConstNonZero(el, info) {
					return kindNonZero
				}
				continue
			}
			// An integer, a character or a string is exact in its spelling.
			if v := constant.MakeFromLiteral(bl.Value, bl.Kind, 0); v.Kind() != constant.Unknown && !constZero(v) {
				return kindNonZero
			}
			continue
		}
		var typ types.Type = types.Typ[types.Invalid]
		if info != nil {
			if tv, ok := info.Types[el]; ok && tv.Type != nil {
				typ = tv.Type
			}
		}
		if zeroKind(el, fnResult{expr: el, typ: typ}, info, params) == kindNonZero {
			return kindNonZero
		}
	}
	return kindUnknown
}

// elementType is the type the i-th element of lit (named by key, in a keyed struct
// literal) is put in, nil when the checker has not said.
func elementType(lit *ast.CompositeLit, i int, key ast.Expr, info *types.Info) types.Type {
	if info == nil {
		return nil
	}
	t := info.Types[lit].Type
	if t == nil {
		return nil
	}
	switch u := t.Underlying().(type) {
	case *types.Struct:
		if id, ok := key.(*ast.Ident); ok {
			for f := range u.NumFields() {
				if u.Field(f).Name() == id.Name {
					return u.Field(f).Type()
				}
			}
			return nil
		}
		if i < u.NumFields() {
			return u.Field(i).Type()
		}
	case *types.Array:
		return u.Elem()
	case *types.Slice:
		return u.Elem()
	case *types.Map:
		return u.Elem()
	}
	return nil
}

// isInterfaceType says whether t is an interface type, not a type parameter.
func isInterfaceType(t types.Type) bool {
	if t == nil {
		return false
	}
	if _, isParam := t.(*types.TypeParam); isParam {
		return false
	}
	_, iface := t.Underlying().(*types.Interface)
	return iface
}

func floatingKind(k token.Token) bool { return k == token.FLOAT || k == token.IMAG }

// floatConstNonZero says whether the checker holds, for the typed literal e, a value
// that is not zero: rounded to its type, so an underflow is the zero. A literal it has
// not given a type (an unresolved composite) is not read.
func floatConstNonZero(e ast.Expr, info *types.Info) bool {
	if info == nil {
		return false
	}
	tv := info.Types[e]
	if tv.Value == nil || tv.Type == nil || tv.Value.Kind() == constant.Unknown {
		return false
	}
	if b, isBasic := tv.Type.(*types.Basic); isBasic && b.Info()&types.IsUntyped != 0 {
		return false // never converted to a type: the exact value, not the rounded one
	}
	return !constZero(tv.Value)
}

// interfaceConversionKind is the kind of a conversion of operand to an interface: a
// value of a concrete type is no nil in it (a typed nil pointer included), but an
// operand that is nil, or an interface value, is non-zero only when proven non-nil.
func interfaceConversionKind(operand ast.Expr, r fnResult, info *types.Info, params map[types.Object]bool) zeroness {
	tv := info.Types[operand]
	if tv.IsNil() || tv.Type == nil {
		return kindUnknown
	}
	if _, isIface := tv.Type.Underlying().(*types.Interface); !isIface {
		return kindNonZero
	}
	if zeroKind(operand, r, info, params) == kindNonZero {
		return kindNonZero
	}
	return kindUnknown
}

// dependsOnInput says whether e reads a parameter or runs a call (other than `new`
// and the conversions): a value a test can choose or that code decides, not one fixed
// by the source, which `*new(P)` and a package variable are.
func dependsOnInput(e ast.Expr, info *types.Info, params map[types.Object]bool) bool {
	depends := false
	ast.Inspect(e, func(n ast.Node) bool {
		if sub, isExpr := n.(ast.Expr); isExpr && info.Types[sub].Value != nil {
			return false // a constant the checker folded (`len("")`, `min(0, 1)`): fixed by the source
		}
		switch x := n.(type) {
		case *ast.Ident:
			if params[info.Uses[x]] {
				depends = true
			}
		case *ast.CallExpr:
			if !conversionOrNew(x, info) {
				depends = true
			}
		}
		return !depends
	})
	return depends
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
