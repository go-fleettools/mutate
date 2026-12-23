package main

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// siblingLimits bound what the package view reads next to a file: a directory is
// untrusted input, and the type checker runs on whatever it holds.
const (
	siblingFiles = 200
	siblingBytes = 1 << 20
)

// pkgInfoRuns counts the package reads and checks, which a test holds to one for each file.
var pkgInfoRuns atomic.Int64

// pkgView is the answer of pkgInfo for one file, asked for at most once: it costs a
// read of the siblings and a type check of the package, and a switch asks for it once
// for each of its clauses.
type pkgView struct {
	load func() *types.Info
	info *types.Info
	done bool
}

func (v *pkgView) get() *types.Info {
	if !v.done {
		v.info, v.done = v.load(), true
	}
	return v.info
}

// pkgInfo is what the type checker says of f read together with the other non-test
// files of its package in its directory, nil where it could not say: the package did
// not check within its budget, or was a bomb, or the checker failed. Nil is "unknown",
// never an answer: every caller treats it as "do not decide from types" (#91 F1).
//
// Imports are not resolved, so a type from another package stays the invalid type and
// what is written with it is read from its constants alone.
func pkgInfo(dir, p string, fset *token.FileSet, f *ast.File) *types.Info {
	pkgInfoRuns.Add(1)
	files := []*ast.File{f}
	where := filepath.Dir(filepath.Join(dir, p))
	ents, _ := os.ReadDir(where) // a directory that cannot be read has no siblings
	for _, e := range ents {
		n := e.Name()
		if len(files) > siblingFiles || e.IsDir() || !strings.HasSuffix(n, ".go") ||
			strings.HasSuffix(n, "_test.go") || n == filepath.Base(p) {
			continue
		}
		full := filepath.Join(where, n)
		text := readSibling(full)
		if text == nil {
			continue
		}
		sib, err := parser.ParseFile(fset, full, text, parser.SkipObjectResolution|parser.ParseComments)
		if err == nil && sib.Name.Name == f.Name.Name && !platformFile(n, sib) {
			files = append(files, sib)
		}
	}
	return checkedInfo(f.Name.Name, fset, files)
}

// readSibling is the content of the regular file at path, nil for anything else: a
// symlink (whose target is outside what the directory holds and may have no end), a
// device, a pipe, or a file over siblingBytes. The bound is on the bytes read, not on
// a size looked at before, so no change between the check and the read can lift it.
func readSibling(path string) []byte {
	// openSibling never follows a link and never waits on a pipe (#91 N5). Its error is
	// not looked at here because it cannot change the answer: every openSibling returns a
	// nil *os.File with its error, and Stat and Close on a nil *os.File return
	// os.ErrInvalid, so the check below returns nil for a failed open. A separate
	// `if err != nil` was a mutant no test could kill (the 5406c78 sweep);
	// TestReadSiblingFailedOpenIsNil holds both facts it relies on.
	fh, _ := openSibling(path)
	defer fh.Close()
	// The kind is read from the handle that is read, not from the name before the open.
	if fi, err := fh.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	return readSiblingBounded(fh)
}

// readSiblingBounded is what r holds, nil when it holds more than siblingBytes or fails. At
// most siblingBytes+1 bytes are ever asked of r: the limit is on the memory held, not
// on a length looked at after the whole of r was read (#91 N4; a test counts the bytes
// asked of a reader that has no end).
func readSiblingBounded(r io.Reader) []byte {
	text, err := io.ReadAll(io.LimitReader(r, siblingBytes+1))
	if err != nil || len(text) > siblingBytes {
		return nil
	}
	return text
}

// newInfo is what the checks record: the type of each expression, the object each name
// uses or declares, and the object a clause of a type switch declares for its variable.
// Objects are compared by identity, never by their position: the package a file is read
// with may be parsed into a file set of its own (#91 review of 3bac6ec, H1).
func newInfo() *types.Info {
	return &types.Info{
		Types:     map[ast.Expr]types.TypeAndValue{},
		Uses:      map[*ast.Ident]types.Object{},
		Defs:      map[*ast.Ident]types.Object{},
		Implicits: map[ast.Node]types.Object{},
	}
}

// checkedInfo type-checks files and returns what it recorded, nil when the checker
// did not finish or failed.
func checkedInfo(name string, fset *token.FileSet, files []*ast.File) *types.Info {
	info := newInfo()
	if checked(name, fset, files, info) != nil {
		return nil
	}
	return info
}

// constZero says whether a constant is the zero of its kind: 0, "" or false.
func constZero(v constant.Value) bool {
	switch v.Kind() {
	case constant.Bool:
		return !constant.BoolVal(v)
	case constant.String:
		return constant.StringVal(v) == ""
	}
	// A number; any other kind (an unknown value) has the sign 1, which is no zero.
	return constant.Sign(v) == 0
}

// staticZero says whether e, as the value of result r, is shown by the type checker to
// be its zero value: nil, a constant that is zero (a named one included, whatever
// its type is called and wherever it is declared), or an empty composite literal of a
// struct or an array. A constant or a literal is no zero of an interface (`return 0`
// of an `any` is the int 0, `return T{}` of an `error` a non-nil one), and an expression the checker has nothing on is no answer.
func staticZero(e ast.Expr, r fnResult, info *types.Info) bool {
	if info == nil {
		return false
	}
	tv, ok := info.Types[e]
	if !ok {
		return false
	}
	if tv.IsNil() {
		return true
	}
	// A value put in an interface is not the zero of it, which is nil: neither a
	// constant nor a literal of a type that implements it is.
	if _, iface := r.typ.Underlying().(*types.Interface); iface {
		return false
	}
	if tv.Value != nil {
		return constZero(tv.Value)
	}
	if lit, isLit := ast.Unparen(e).(*ast.CompositeLit); isLit && len(lit.Elts) == 0 && tv.Type != nil {
		switch tv.Type.Underlying().(type) {
		case *types.Struct, *types.Array:
			return true
		}
	}
	return false
}

// typedZero is zeroReturn read through the type checker: a clause that is nothing
// but a return of values it shows to be the zero of each result. Unlike zeroReturn it
// is not only called on what caseGuards admits (a test hands it any clause), so it
// reads for itself that the clause has one statement and that it is a return.
func typedZero(cc *ast.CaseClause, rs []fnResult, info *types.Info) bool {
	if len(cc.Body) != 1 {
		return false
	}
	ret, isRet := cc.Body[0].(*ast.ReturnStmt)
	if !isRet || len(ret.Results) != len(rs) {
		return false
	}
	for i, e := range ret.Results {
		if !staticZero(e, rs[i], info) {
			return false
		}
	}
	return true
}

// constAlt is a literal of the kind of the constant e that is not its zero: untyped,
// so any type the zero is assignable to takes it, resolved or not (a Duration, a
// named integer, a string type).
func constAlt(e ast.Expr, info *types.Info) string {
	if info == nil {
		return ""
	}
	tv := info.Types[e]
	if tv.Value == nil || !constZero(tv.Value) {
		return ""
	}
	switch tv.Value.Kind() {
	case constant.Bool:
		return "1 == 1"
	case constant.String:
		return `"mutsweep"`
	}
	// The zero of a number: constZero holds no other kind.
	return "1"
}

// siblingValue is the text of result i of another clause of the switch that ends in
// a return of as many values, which is not the default's own and which the default
// can spell: it uses nothing the clause declares. It stands for the values of a type
// that has no literal (a function, a non-empty interface) where the default returns
// nil. "" where none is there.
func siblingValue(src []byte, off func(token.Pos) int, cg caseGuard, i, arity int, own string, info *types.Info) string {
	if info == nil {
		return ""
	}
	for _, o := range cg.stmt.Body.List {
		cl := o.(*ast.CaseClause)
		if cl == cg.clause || len(cl.Body) == 0 {
			continue
		}
		ret, isRet := cl.Body[len(cl.Body)-1].(*ast.ReturnStmt)
		if !isRet || len(ret.Results) != arity {
			continue
		}
		e := ret.Results[i]
		txt := string(src[off(e.Pos()):off(e.End())])
		if txt != own && panicFree(e, info) && usesOutside(e, cl, info) && !staticNil(e, info) {
			return txt
		}
	}
	return ""
}

// panicFree says whether e is a name, or a name of an imported package, that no input
// can make panic: a value that stands for itself where it is read. An index, a
// dereference, a field of a pointer or a call is safe only under the condition of the
// clause it is written in, and on the inputs of the default it panics: the suite then
// goes red whatever it asserts, and "caught by PANIC" is said of a test that merely
// reaches the default (#91 N2).
func panicFree(e ast.Expr, info *types.Info) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		id, ok := x.X.(*ast.Ident)
		if !ok {
			return false
		}
		_, pkg := info.Uses[id].(*types.PkgName)
		return pkg
	}
	return false
}

// staticNil says whether the checker shows e to be nil.
func staticNil(e ast.Expr, info *types.Info) bool {
	return info.Types[e].IsNil()
}

// usesOutside says whether every name e uses is one the checker resolved to something
// declared outside cl (by identity: no object the clause itself declares), so that the expression means the same in another clause of the
// switch. A name it did not resolve is not one.
func usesOutside(e ast.Expr, cl *ast.CaseClause, info *types.Info) bool {
	inside := map[types.Object]bool{}
	ast.Inspect(cl, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Ident:
			if obj := info.Defs[x]; obj != nil {
				inside[obj] = true
			}
		case *ast.CaseClause:
			if obj := info.Implicits[x]; obj != nil {
				inside[obj] = true
			}
		}
		return true
	})
	ok := true
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			ok = false
		case *ast.Ident:
			obj := info.Uses[x]
			if obj == nil || inside[obj] {
				ok = false
			}
		}
		return ok
	})
	return ok
}
