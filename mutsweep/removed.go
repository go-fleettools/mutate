package main

// # A REFUSAL THE PUSH DELETES
//
// The gate (hook.go) judges the refusals a push has. It could not see one the
// push no longer has: delete the guard, and there is nothing left to sweep, so
// the survivor that would have refused the push is gone with it. The standing
// rule ("we do not go around a problem, we solve it") recorded this as its 5th,
// 7th and 10th occurrence -- a guard removed, or a tool deleted, to quiet this
// very tool. The waiver variable has a gate of its own (guard-bash, a REASON and
// not a boolean); this is the other half: the DELETION has one too.
//
// # WHAT A REFUSAL IS HERE
//
// A refusal is a condition AND what it returns: the pair (function, condition)
// names it, and its body, as tokens with the string and character literals
// blanked, says what it does. `return 0, errors.New("x")` made `return 0, nil` is
// the refusal turned into a success, which is a removal; a changed MESSAGE is not.
// An `if` whose condition can never be true (`false && C`, `!true`) is no refusal
// at all, so neutralising a guard that way is a removal too.
//
// # WHAT IS "GONE", AND WHAT IS NOT
//
// For every non-test Go file the push modifies or deletes, the refusals of the
// BASE (the merge base with the remote's default branch) are read with the very
// walk the sweep uses (guardsOfFile), grouped by the function around them, and
// compared with the pushed tree. A base refusal is NOT gone when:
//
//   - the same function still has it, same condition and same body;
//   - a function it calls (transitively, within the package) has a refusal with
//     that condition that the BASE's functions of that name did not have: moving a
//     check into a helper is the restructure the refusal text itself recommends,
//     but a helper that already had the check does not answer a deletion;
//   - the function is gone or renamed, or moved to another file, and a function
//     that did not exist in the base has the same refusal (condition and body);
//   - its condition was edited in place, and the function still has a refusal
//     with that body the base did not have: the sweep judges the edited line;
//   - it was merged with others into one `a || b`, every operand being one of the
//     removed conditions with the same body.
//
// Only the files the NATIVE build includes are read, on either side (go/build,
// exactly as the sweep and the go tool agree). A file the build leaves out is not
// part of the package. But a file it includes that does not PARSE at HEAD makes
// the package unreadable, and that is a refusal: it is the way to turn the check
// off (a broken sibling, a constraint typo). A base that does not parse is only
// said, because refusing it would deadlock the very push that repairs it.
//
// ⚠ LIMITS, stated because a gate that overstates itself is the next lie:
//
//   - the condition is compared as TEXT (whitespace normalised). A check moved
//     into a helper under another name for its variables (`n < 0` becomes `v < 0`)
//     is read as deleted, and the remedy is a trailer with that reason. The
//     direction is deliberate: a false refusal costs a sentence in public, a false
//     allowance costs the guard.
//   - the count lets one thing through: deleting a guard while ADDING one with the
//     same body to the same function reads as an edit. The new one is a changed
//     refusal, so it is swept and must be held, but the deletion is not seen.
//   - a callee is found by its NAME among the package's functions, so `a.Close()`
//     on one type is a call of the `Close` of another type: this errs toward
//     allowing, and it has effect since selector calls are followed. A selector
//     whose qualifier no declaration binds, and that no file the build selects declares
//     at package level, is an import (the spec forbids one name in both blocks): it is
//     never a local callee, whatever the package calls itself; the one exception is
//     `error.Error`, the only predeclared name with a method set and its only
//     method, read as the type's (`error.Run` is an import whose package is named
//     error); an import renamed to error is always an import. A file the build leaves out is judged
//     by its own names alone (erring toward refusing). A push that adds a package-level
//     declaration named like an import (code that does not compile) hides a deletion
//     the same way: the name reads as local.
//   - one new function can answer the same refusal of two changed files.
//   - only the package's own directory is looked at, so a check moved to another
//     package is not found, and is a removal here.
//   - the trailer is matched by file and function exactly as the refusal prints
//     them; it covers every refusal deleted from that function in this push.
//   - `false` is read as the predeclared constant: a shadowed one is not seen.

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/printer"
	"go/scanner"
	"go/token"
	"go/types"
	"hash/fnv"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
)

// trailerKey is the commit trailer that answers a removal, in public.
const trailerKey = "Refusal-Removed"

// packageLevel names the refusals that sit in no function: a func literal in a
// package-level var.
const packageLevel = "(package level)"

// readDir is os.ReadDir behind a name: a directory that was listed and cannot be
// read is a race no test can arrange.
var readDir = os.ReadDir

// ref is one refusal: its condition, what its body does, and the operands of a
// top-level `||` in the condition.
type ref struct {
	cond string
	body string
	ors  []string
	line int // where the `if` starts; not part of what the refusal is (id)
	// in is the statements the `if` sits in, outermost first: what tells two copies
	// of one guard of a function apart when no line number can (not part of id).
	in string
	// skel and rets are the body without the results of its returns, and those
	// results (bodyShape): what sameBody compares when a function gained results.
	skel string
	rets []retRes
}

// nestingsOf is, for every `if` of fd, the kinds of the statements of fd that
// enclose it, in one walk (a walk per `if` would square the work on a long function).
func nestingsOf(fd *ast.FuncDecl) map[*ast.IfStmt]string {
	out := map[*ast.IfStmt]string{}
	kinds := map[reflect.Type]string{}
	var path []string
	ast.Inspect(fd, func(n ast.Node) bool {
		if n == nil {
			path = path[:len(path)-1]
			return true
		}
		if ifs, ok := n.(*ast.IfStmt); ok {
			out[ifs] = strings.Join(path, ">")
		}
		kind := ""
		if _, ok := n.(ast.Stmt); ok {
			rt := reflect.TypeOf(n)
			if kind, ok = kinds[rt]; !ok {
				kind = fmt.Sprintf("%T", n)
				kinds[rt] = kind
			}
		}
		path = append(path, kind)
		return true
	})
	return out
}

func (r ref) id() string { return r.cond + "\x00" + r.body }

// fnRefusals is one function's refusals and what it calls.
type fnRefusals struct {
	bare  string // the name a call spells
	refs  []ref
	calls []string // the names it calls
	// method is a function with a receiver: the only kind a selector call (".m")
	// can name on the package's own types.
	method bool
	// ord is the rank, among the func literals of the blank vars of the file taken in
	// source order, of a blank var's literal (pairBlank); 0 for anything else.
	ord int
}

// removal is one refusal of the base that the pushed tree no longer has.
type removal struct {
	file    string // repo-relative, slash-separated
	fn      string // Name, or Type.Name for a method, whatever its receiver's pointer-ness
	cond    string
	changed bool // the function still has the condition, but returns something else
	// unswept is a guard of the condition that ANOTHER function of the head
	// gained and that no sweep of its file as committed holds: where the refusal
	// went, and why it does not answer yet (ledger.go, invariant 4). It is said,
	// and it answers nothing.
	unswept spot
}

// spot is where a guard is, as a refusal names it.
type spot struct {
	file, fn string
	line     int
}

func (r removal) String() string {
	s := r.file + ":" + r.fn + "  if " + r.cond
	switch {
	case r.unswept != spot{}:
		s += fmt.Sprintf("  (a guard of this condition is at %s:%s, line %d, which no sweep of %s as committed holds)",
			r.unswept.file, r.unswept.fn, r.unswept.line, r.unswept.file)
	case r.changed:
		s += "  (its returned value or error changed)"
	}
	return s
}

// trailerKeyOf is how a trailer names a removal.
func (r removal) trailerKeyOf() string { return r.file + ":" + r.fn }

// parseError is a file the build includes that does not parse.
type parseError struct {
	file string
	err  error
}

func (e *parseError) Error() string { return e.file + ": " + e.err.Error() }

// funcKey names a function the way a trailer does.
func funcKey(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	recv := strings.TrimLeft(types.ExprString(fd.Recv.List[0].Type), "(*")
	recv, _, _ = strings.Cut(recv, "[")
	return strings.TrimRight(recv, ")") + "." + fd.Name.Name
}

// calleeName is the name a call spells, or "" for a call of anything else (a
// function literal). An explicit instantiation, f[T](x) or f[T, U](x), calls f.
func calleeName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return "." + f.Sel.Name // a method, or a name of another package: never a function of this one
	case *ast.IndexExpr:
		return calleeName(f.X)
	case *ast.IndexListExpr:
		return calleeName(f.X)
	}
	return ""
}

// norm is an expression as guardsOfIf renders a condition.
func norm(fset *token.FileSet, e ast.Expr) string {
	var b strings.Builder
	printer.Fprint(&b, fset, e)
	return strings.Join(strings.Fields(b.String()), " ")
}

// orsOf is the operands of the top-level `||` of a condition.
func orsOf(fset *token.FileSet, e ast.Expr) []string {
	if b, ok := e.(*ast.BinaryExpr); ok && b.Op == token.LOR {
		return append(orsOf(fset, b.X), orsOf(fset, b.Y)...)
	}
	return []string{norm(fset, e)}
}

// alwaysFalse reads the conditions that no input makes true: `false`, and the
// constant folds of && || ! over true and false.
func alwaysFalse(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return alwaysFalse(x.X)
	case *ast.Ident:
		return x.Name == "false"
	case *ast.UnaryExpr:
		return x.Op == token.NOT && alwaysTrue(x.X)
	case *ast.BinaryExpr:
		switch x.Op {
		case token.LAND:
			return alwaysFalse(x.X) || alwaysFalse(x.Y)
		case token.LOR:
			return alwaysFalse(x.X) && alwaysFalse(x.Y)
		}
	}
	return false
}

// alwaysTrue is alwaysFalse's mirror.
func alwaysTrue(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return alwaysTrue(x.X)
	case *ast.Ident:
		return x.Name == "true"
	case *ast.UnaryExpr:
		return x.Op == token.NOT && alwaysFalse(x.X)
	case *ast.BinaryExpr:
		switch x.Op {
		case token.LAND:
			return alwaysTrue(x.X) && alwaysTrue(x.Y)
		case token.LOR:
			return alwaysTrue(x.X) || alwaysTrue(x.Y)
		}
	}
	return false
}

// tokensOf is src as tokens: whitespace and comments are gone, and a string or
// character literal is blanked, so a reworded message is the same refusal and
// `errors.New("x")` made `nil` is not.
func tokensOf(text []byte) string {
	var s scanner.Scanner
	s.Init(token.NewFileSet().AddFile("", -1, len(text)), text, nil, 0)
	var out []string
	for {
		_, tok, lit := s.Scan()
		switch {
		case tok == token.EOF:
			return strings.Join(out, " ")
		case tok == token.STRING || tok == token.CHAR:
			out = append(out, `""`)
		case tok.IsLiteral():
			out = append(out, lit)
		default:
			out = append(out, tok.String())
		}
	}
}

// bodyTokens is what a refusal's block does, as tokens (see tokensOf).
func bodyTokens(fset *token.FileSet, src []byte, b *ast.BlockStmt) string {
	return tokensOf(src[fset.Position(b.Pos()).Offset:fset.Position(b.End()).Offset])
}

// retRes is the results of one return of a refusal's block: each one's tokens,
// and whether it is a zero value (nil, false, or the zero literal of a number or a
// string).
type retRes struct {
	toks  []string
	zeros []bool
}

// bodyShape is a refusal's block with the results of its returns taken out: the
// block as tokens with each return's results replaced by a mark (skel), and the
// results of each return, in walk order. A block whose returns hold a function
// literal has no shape (skel is empty): it is compared exactly.
func bodyShape(fset *token.FileSet, src []byte, b *ast.BlockStmt) (string, []retRes) {
	start, end := fset.Position(b.Pos()).Offset, fset.Position(b.End()).Offset
	var text []byte
	var rets []retRes
	from := start
	plain := true
	ast.Inspect(b, func(n ast.Node) bool {
		r, ok := n.(*ast.ReturnStmt)
		if !ok {
			return true
		}
		var rr retRes
		for _, e := range r.Results {
			ast.Inspect(e, func(m ast.Node) bool {
				if _, lit := m.(*ast.FuncLit); lit {
					plain = false
				}
				return plain
			})
			rr.toks = append(rr.toks, tokensOf(src[fset.Position(e.Pos()).Offset:fset.Position(e.End()).Offset]))
			rr.zeros = append(rr.zeros, zeroResult(e))
		}
		rets = append(rets, rr)
		if len(r.Results) > 0 {
			text = append(append(text, src[from:fset.Position(r.Results[0].Pos()).Offset]...), " R "...)
			from = fset.Position(r.Results[len(r.Results)-1].End()).Offset
		}
		return false
	})
	if !plain {
		return "", nil
	}
	return tokensOf(append(text, src[from:end]...)), rets
}

// zeroResult says whether e is a zero value a signature may add before the
// results a return already had: nil, false, or the zero literal of a number or a
// string.
func zeroResult(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name == "nil" || x.Name == "false"
	case *ast.BasicLit:
		return x.Value == "0" || x.Value == `""` || x.Value == "``" || x.Value == "0.0"
	}
	return false
}

// sameBody says whether a head refusal does what a base one did (#80). Exactly the
// same tokens do. Otherwise only a function that GAINED results does: every return
// of the head has at least as many results as the base's, the base's are the head's
// last ones token for token, and each one added at the left is a zero value, so
// `return nil, err` made `return nil, nil, err` still refuses with err. A result
// that is lost, or changed, or a value added that is not a zero, is another refusal.
func sameBody(base, head ref) bool {
	if base.body == head.body {
		return true
	}
	if base.skel == "" || base.skel != head.skel || len(base.rets) != len(head.rets) {
		return false
	}
	for i, b := range base.rets {
		h := head.rets[i]
		if len(b.toks) == 0 || len(h.toks) < len(b.toks) {
			return false
		}
		extra := len(h.toks) - len(b.toks)
		if !slices.Equal(b.toks, h.toks[extra:]) || slices.Contains(h.zeros[:extra], false) {
			return false
		}
	}
	return true
}

// bodyCalls is the names fd's body calls that can run, a local closure or parameter
// excepted.
func bodyCalls(fd *ast.FuncDecl, declared, aliases map[string]bool) []string {
	var out []string
	locals := localNames(fd)
	liveCalls(nil, fd.Body, func(c *ast.CallExpr) {
		if id, ok := ast.Unparen(c.Fun).(*ast.Ident); ok && locals[id.Name] {
			return // a local closure or parameter, not the package's function
		}
		fun := c.Fun
		for {
			if ix, ok := fun.(*ast.IndexExpr); ok {
				fun = ix.X
			} else if il, ok := fun.(*ast.IndexListExpr); ok {
				fun = il.X
			} else {
				break
			}
		}
		if sel, ok := fun.(*ast.SelectorExpr); ok {
			// pkg.F is a function of another package, whatever this one names its methods.
			// Obj is nil for a name no declaration of this file binds (an import, or a
			// package-level name of any file): a local variable or parameter of the
			// same name is not the import, and neither is a name the package declares
			// (the spec keeps the file and package blocks apart) or `error`
			// (`error.Error`): of the predeclared identifiers only the type error has a
			// method set, so it alone can be X in X.M; any other predeclared name
			// (copy, max, print...) there is an unrenamed import's package name.
			// An import the file renames explicitly (aliases) is always the import:
			// `error "x"` shadows the predeclared error in that file.
			if id, ok := sel.X.(*ast.Ident); ok && id.Obj == nil && (aliases[id.Name] || !declared[id.Name] && (id.Name != "error" || sel.Sel.Name != "Error")) {
				return
			}
		}
		out = append(out, calleeName(c.Fun))
	})
	return out
}

// importAliases is the names the imports of f rename explicitly in f (always the
// import, even when the name is predeclared).
func importAliases(f *ast.File) map[string]bool {
	out := map[string]bool{}
	for _, im := range f.Imports {
		if im.Name != nil && im.Name.Name != "_" && im.Name.Name != "." {
			out[im.Name.Name] = true
		}
	}
	return out
}

// declaredNames is the package-level names a file declares: its funcs (not methods,
// not init), vars, consts and types. The spec forbids a name in the file block (an
// import) and the package block both, so a qualifier that is none of them, in any
// file of the package, is an import whatever the package it names calls itself.
func declaredNames(f *ast.File) map[string]bool {
	out := map[string]bool{}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				out[d.Name.Name] = true
			}
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.ValueSpec:
					for _, n := range s.Names {
						out[n.Name] = true
					}
				case *ast.TypeSpec:
					out[s.Name.Name] = true
				}
			}
		}
	}
	return out
}

// shapeHash is a hash of what an expression says -- every token it prints,
// operators, slice bounds and statement keywords included -- and nothing of where
// it sits: it is the go/printer text of the node under a file set that knows no
// position, so moving the node, or inserting a line before it, leaves it unchanged.
func shapeHash(n ast.Node) string {
	h := fnv.New64a()
	cfg := printer.Config{Mode: printer.RawFormat, Tabwidth: 8}
	if err := cfg.Fprint(h, token.NewFileSet(), n); err != nil {
		fmt.Fprintf(h, "\x00%v", err)
	}
	return fmt.Sprintf("%016x", h.Sum64())
}

// litKeys names every func literal of a package-level declaration by the var it
// initialises and where in the initialiser it sits, by something that survives an
// entry being inserted or deleted beside it: `(package level) h["a"]` for a map key
// (or struct field `h.Name`, or a constant's name), `h(0)` for the first argument of
// a call, and a position (`h[1]`) only where nothing names the element (a slice).
// A blank var (`var _ = register(func...)`) has no name: it is `_<hash>` of its
// initialiser's shape (shapeHash, every printed token), and a `#N` tells apart
// identical ones. Editing one changes its hash, so removedFrom re-pairs it (pairBlank);
// the price is that an honest edit of such a guard's condition (n < 0 to n <= 0)
// reads as a removal, which a Refusal-Removed trailer lifts.
// What a literal calls then answers for the guards of that literal only, and a
// sibling that moves does not change which guard is whose. funcsOf and callEdges
// both key on it.
func litKeys(gd *ast.GenDecl) map[*ast.FuncLit]string {
	out := map[*ast.FuncLit]string{}
	used := map[string]int{}
	var visit func(n ast.Node, key string)
	visit = func(n ast.Node, key string) {
		ast.Inspect(n, func(n ast.Node) bool {
			if lit, ok := n.(*ast.FuncLit); ok {
				if used[key]++; used[key] > 1 {
					out[lit] = key + "#" + fmt.Sprint(used[key]-1)
				} else {
					out[lit] = key
				}
				return false
			}
			switch n := n.(type) {
			case *ast.CompositeLit:
				for i, el := range n.Elts {
					at := "[" + fmt.Sprint(i) + "]"
					if kv, ok := el.(*ast.KeyValueExpr); ok {
						switch k := kv.Key.(type) {
						case *ast.BasicLit:
							at = "[" + k.Value + "]"
						case *ast.Ident:
							at = "." + k.Name
						}
						el = kv.Value
					}
					visit(el, key+at)
				}
				return false
			case *ast.CallExpr:
				visit(n.Fun, key+"()")
				for i, a := range n.Args {
					visit(a, key+"("+fmt.Sprint(i)+")")
				}
				return false
			}
			return true
		})
	}
	for _, s := range gd.Specs {
		vs, ok := s.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, v := range vs.Values {
			name := vs.Names[0].Name
			if i < len(vs.Names) {
				name = vs.Names[i].Name
			}
			if name == "_" {
				// A blank var is named by nothing: not by its name (every one is
				// `_`, so separate declarations would share a key) and not by its
				// place (an entry inserted before it would shift it). What it IS
				// names it: a hash of the initialiser's shape, so two blank vars
				// of different content never meet, and a `#N` only separates
				// literally identical ones, which are interchangeable.
				name += "<" + shapeHash(v) + ">"
			}
			visit(v, packageLevel+" "+name)
		}
	}
	return out
}

// funcsOf groups the refusals of one file by their function, knowing only the
// package-level names that file declares.
func funcsOf(dir, name string, src []byte) (map[string]*fnRefusals, error) {
	return funcsIn(dir, name, src, nil)
}

// funcsIn is funcsOf given the package-level names of the other files of the package.
func funcsIn(dir, name string, src []byte, siblings map[string]bool) (map[string]*fnRefusals, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path.Join(dir, name), src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	out := map[string]*fnRefusals{}
	get := func(key, bare string) *fnRefusals {
		if out[key] == nil {
			out[key] = &fnRefusals{bare: bare}
		}
		return out[key]
	}
	// Every file has its package level, empty or not: a file whose last
	// package-level refusal is deleted must still HAVE one to compare with.
	get(packageLevel, packageLevel)
	var decls []*ast.FuncDecl
	type litSpan struct {
		lit *ast.FuncLit
		key string
	}
	var lits []litSpan
	blanks := 0
	pkgs := map[string]bool{}
	maps.Copy(pkgs, siblings)
	maps.Copy(pkgs, declaredNames(f))
	aliases := importAliases(f)
	ifAt := map[string]*ast.IfStmt{}
	ast.Inspect(f, func(n ast.Node) bool {
		if i, ok := n.(*ast.IfStmt); ok {
			ifAt[fmt.Sprint(fset.PositionFor(i.Pos(), false).Line, "\x00", norm(fset, i.Cond))] = i
		}
		return true
	})
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			decls = append(decls, fd)
			fr := get(funcKey(fd), fd.Name.Name)
			fr.method = fd.Recv != nil
			if fd.Body != nil {
				fr.calls = append(fr.calls, bodyCalls(fd, pkgs, aliases)...)
			}
		}
		// A func literal of a package-level var is a function of its own (litKeys):
		// what IT calls answers for the guards IT had, not what a sibling calls.
		if gd, ok := d.(*ast.GenDecl); ok {
			keys := litKeys(gd)
			addLit := func(lit *ast.FuncLit) {
				fr := get(keys[lit], packageLevel)
				if blankKey(keys[lit]) && fr.ord == 0 {
					blanks++
					fr.ord = blanks
				}
				fr.calls = append(fr.calls, bodyCalls(&ast.FuncDecl{Type: lit.Type, Body: lit.Body}, pkgs, aliases)...)
				lits = append(lits, litSpan{lit, keys[lit]})
			}
			ast.Inspect(gd, func(n ast.Node) bool {
				if lit, ok := n.(*ast.FuncLit); ok {
					addLit(lit)
					return false
				}
				return true
			})
		}
	}
	nest := map[*ast.FuncDecl]map[*ast.IfStmt]string{}
	for _, g := range guardsOfFile(dir, name, fset, f, src, false, false) {
		// guardsOfIf names an `if` by where it starts and what it asks, so the
		// statement is always found.
		ifs := ifAt[fmt.Sprint(g.line, "\x00", g.cond)]
		if alwaysFalse(ifs.Cond) {
			continue // a guard that cannot fire refuses nothing
		}
		fr, in := out[packageLevel], ""
		for _, l := range lits {
			// By offset, not line: two literals on one line are two functions.
			if ifs.Pos() >= l.lit.Pos() && ifs.Pos() < l.lit.End() {
				fr = out[l.key]
			}
		}
		for _, fd := range decls {
			if ifs.Pos() >= fd.Pos() && ifs.Pos() < fd.End() {
				fr = get(funcKey(fd), fd.Name.Name)
				if nest[fd] == nil {
					nest[fd] = nestingsOf(fd)
				}
				in = nest[fd][ifs]
			}
		}
		skel, rets := bodyShape(fset, src, ifs.Body)
		fr.refs = append(fr.refs, ref{g.cond, bodyTokens(fset, src, ifs.Body), orsOf(fset, ifs.Cond), g.line, in, skel, rets})
	}
	return out, nil
}

// pkgFuncs is the refusals of a package: file (repo-relative) -> function key.
type pkgFuncs map[string]map[string]*fnRefusals

// take removes the first ref that ok accepts, and says whether there was one.
func take(refs *[]ref, ok func(ref) bool) bool {
	if i := slices.IndexFunc(*refs, ok); i >= 0 {
		*refs = slices.Delete(*refs, i, i+1)
		return true
	}
	return false
}

// freshConds counts, per function name and condition, the refusals the head has
// beyond the base: what a callee ADDED, as opposed to what it always had.
func freshConds(base, head pkgFuncs) map[string]int {
	count := map[string]int{}
	for sign, pkg := range map[int]pkgFuncs{1: head, -1: base} {
		for _, fns := range pkg {
			for _, fn := range fns {
				for _, r := range fn.refs {
					count[fn.bare+"\x00"+r.cond] += sign
				}
			}
		}
	}
	return count
}

// newCallee is the conditions of the refusals that every function fn calls,
// transitively, among the package's, has ADDED (see freshConds).
func newCallee(fn *fnRefusals, byName map[string][]*fnRefusals, fresh map[string]int) map[string]int {
	left := maps.Clone(fresh)
	got := map[string]int{}
	seen := map[*fnRefusals]bool{fn: true}
	for queue := []*fnRefusals{fn}; len(queue) > 0; queue = queue[1:] {
		for _, name := range queue[0].calls {
			// A selector call (".m") names a method of the package's own types, never
			// one of its plain functions (os.Getenv is not func Getenv); a bare call
			// names a plain function, never a method.
			bare, selector := strings.CutPrefix(name, ".")
			for _, c := range byName[bare] {
				if seen[c] || selector != c.method {
					continue
				}
				seen[c] = true
				for _, r := range c.refs {
					if k := c.bare + "\x00" + r.cond; left[k] > 0 {
						left[k]--
						got[r.cond]++
					}
				}
				queue = append(queue, c)
			}
		}
	}
	return got
}

// answered settles the base refusals of a function that still exists and that
// neither it nor its callees kept as they were. spare is what the function has
// that the base did not.
func answered(file, key string, unmatched, spare []ref) []removal {
	done := make([]bool, len(unmatched))
	// Merged: `if a {X}; if b {X}` made `if a || b {X}`.
	for si := 0; si < len(spare); si++ {
		if len(spare[si].ors) < 2 {
			continue
		}
		var used []int
		for _, op := range spare[si].ors {
			j := -1
			for i, u := range unmatched {
				if !done[i] && !slices.Contains(used, i) && u.cond == op && sameBody(u, spare[si]) {
					j = i
					break
				}
			}
			if j < 0 {
				break
			}
			used = append(used, j)
		}
		if len(used) == len(spare[si].ors) {
			for _, j := range used {
				done[j] = true
			}
			spare = slices.Delete(spare, si, si+1)
			si--
		}
	}
	var gone []removal
	for i, u := range unmatched {
		switch {
		case done[i]:
		case take(&spare, func(r ref) bool { return r.cond == u.cond }):
			gone = append(gone, removal{file: file, fn: key, cond: u.cond, changed: true})
		case take(&spare, func(r ref) bool { return sameBody(u, r) }):
			// The condition was edited in place: the sweep judges the edited line.
		default:
			gone = append(gone, removal{file: file, fn: key, cond: u.cond})
		}
	}
	return gone
}

// blankKey says whether a function key is that of a literal of a blank var
// (`var _ = register(func...)`), named by what it says (litKeys), so an edit of it
// renames it.
func blankKey(key string) bool { return strings.HasPrefix(key, packageLevel+" _<") }

// pairBlank pairs the blank-var literals of a file's base that the head no longer
// has under their key (they were edited, so they were renamed) with the head's new
// ones, the likeliest first: what shares most refusal conditions. A pair is judged
// like a function that kept its name, with its callees, which is what a named
// function gets; a literal left unpaired is a function that is gone.
//
// A literal is paired only with one that sits in the same gap, between the same
// literals both sides still have under their key (the anchors): a literal deleted
// and a new one added elsewhere are not one literal edited. Among those, every
// candidate is ranked and none is dropped: the one that kept more of the
// conditions comes first, then one that kept some or has no refusal of its own (it
// may have handed them to a callee). Dropping a candidate would leave the base
// literal to the pool, where any new function with the same condition answers for
// it. A literal moved past an anchor cannot be told from one deleted while another
// is added, and is read as the latter (a guard it handed to an existing helper is
// then a removal a trailer lifts).
func pairBlank(base, head map[string]*fnRefusals) map[string]string {
	type pair struct {
		b, h  string
		score int
	}
	gap := func(side, other map[string]*fnRefusals, ord int) int {
		n := 0
		for k, fr := range side {
			if blankKey(k) && other[k] != nil && fr.ord < ord {
				n++
			}
		}
		return n
	}
	var pairs []pair
	for bk, was := range base {
		if !blankKey(bk) || head[bk] != nil || len(was.refs) == 0 {
			continue
		}
		for hk, now := range head {
			if !blankKey(hk) || base[hk] != nil || gap(base, head, was.ord) != gap(head, base, now.ord) {
				continue
			}
			spare, score := slices.Clone(now.refs), 0
			for _, b := range was.refs {
				if take(&spare, func(r ref) bool { return r.cond == b.cond }) {
					score++
				}
			}
			rank := score * 2
			if score > 0 || len(now.refs) == 0 {
				rank++
			}
			pairs = append(pairs, pair{bk, hk, rank})
		}
	}
	slices.SortFunc(pairs, func(a, b pair) int {
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.b, b.b), cmp.Compare(a.h, b.h))
	})
	out, taken := map[string]string{}, map[string]bool{}
	for _, p := range pairs {
		if out[p.b] == "" && !taken[p.h] {
			out[p.b], taken[p.h] = p.h, true
		}
	}
	return out
}

// removedFrom compares one file's base functions with the pushed package.
func removedFrom(file string, base, head pkgFuncs, fresh map[string]int) []removal {
	byName := map[string][]*fnRefusals{}
	paired := pairBlank(base[file], head[file])
	claimed := map[string]bool{}
	for _, hk := range paired {
		claimed[hk] = true
	}
	var pool []ref // the refusals of functions the base did not have
	for f, fns := range head {
		for key, fn := range fns {
			byName[fn.bare] = append(byName[fn.bare], fn)
			if base[f][key] == nil && !(f == file && claimed[key]) {
				pool = append(pool, fn.refs...)
			}
		}
	}
	newBlank := false // a blank literal the head has and neither the base nor a pairing accounts for
	for key := range head[file] {
		if blankKey(key) && base[file][key] == nil && !claimed[key] {
			newBlank = true
		}
	}
	var gone []removal
	for _, key := range slices.Sorted(maps.Keys(base[file])) {
		was := base[file][key]
		now := head[file][key]
		if now == nil && paired[key] != "" {
			now = head[file][paired[key]]
		}
		if now == nil {
			// The function is gone, renamed, or moved to another file: its
			// refusals are answered only by the same refusal in a NEW function,
			// token for token (not sameBody: a function that gained results keeps its
			// key, so an unrelated new one with an extra zero is not the same guard).
			for _, b := range was.refs {
				if blankKey(key) && newBlank {
					// A new blank literal this one could not be paired with (it moved
					// past an anchor, say) may be it, edited: no unrelated new function
					// answers for it.
					gone = append(gone, removal{file: file, fn: key, cond: b.cond})
				} else if !take(&pool, func(r ref) bool { return r.cond == b.cond && r.body == b.body }) {
					gone = append(gone, removal{file: file, fn: key, cond: b.cond})
				}
			}
			continue
		}
		spare := slices.Clone(now.refs)
		helped := newCallee(now, byName, fresh)
		var unmatched []ref
		for _, b := range was.refs {
			switch {
			case take(&spare, func(r ref) bool { return r.cond == b.cond && sameBody(b, r) }):
			case helped[b.cond] > 0:
				helped[b.cond]--
			default:
				unmatched = append(unmatched, b)
			}
		}
		gone = append(gone, answered(file, key, unmatched, spare)...)
	}
	return gone
}

// source is where a package is read from: a git ref's tree, or, with ref "", the
// working tree.
type source struct{ root, ref string }

// names lists the entries of dir, repo-relative.
func (s source) names(dir string) ([]string, error) {
	if s.ref != "" {
		// -z: a name is what git printed up to its NUL, so a path holding white space
		// or a newline is read whole (strings.Fields lost it, and the push was only
		// `failed`, which a waiver passes, where a removal is refused whatever the waiver).
		args := []string{"ls-tree", "-z", "--name-only", s.ref}
		if dir != "." {
			args = append(args, dir+"/")
		}
		list, err := gitOut(s.root, args...)
		var out []string
		for _, n := range strings.Split(string(list), "\x00") {
			if n != "" {
				out = append(out, n)
			}
		}
		return out, err
	}
	entries, err := readDir(filepath.Join(s.root, filepath.FromSlash(dir)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil // a directory the push deletes
	}
	var out []string
	for _, e := range entries {
		out = append(out, path.Join(dir, e.Name()))
	}
	return out, err
}

// read is one file, by the repo-relative name names gave.
func (s source) read(name string) ([]byte, error) {
	if s.ref != "" {
		return gitOut(s.root, "show", s.ref+":"+name)
	}
	return readSource(filepath.Join(s.root, filepath.FromSlash(name)))
}

// pkgRead is a package as one source holds it: the refusals and the bytes of every
// file the native build includes.
type pkgRead struct {
	funcs pkgFuncs
	src   map[string][]byte
}

// pkgOf reads every non-test Go file of dir, whatever its build constraint. A file
// the native build includes that does not parse is a *parseError; one it leaves
// out and that does not parse holds no refusal anyone can read, and is skipped.
func pkgOf(s source, dir string) (pkgRead, error) {
	names, err := s.names(dir)
	if err != nil {
		return pkgRead{}, err
	}
	all := map[string][]byte{}
	for _, n := range names {
		if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		if all[n], err = s.read(n); err != nil {
			return pkgRead{}, err
		}
	}
	ctx := build.Default
	ctx.OpenFile = func(p string) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(all[filepath.ToSlash(p)])), nil
	}
	out := pkgRead{funcs: pkgFuncs{}, src: map[string][]byte{}}
	// Which files the build selects, then the package-level names of THOSE files
	// (one that does not parse names nothing): a qualifier among them is no import
	// (see declaredNames). A file the build leaves out declares nothing the package
	// has, so it never hides an import of a selected file.
	built := map[string]bool{}
	for _, n := range slices.Sorted(maps.Keys(all)) {
		ok, err := ctx.MatchFile(dir, path.Base(n))
		if err != nil {
			return pkgRead{}, &parseError{n, err}
		}
		built[n] = ok
	}
	declared := map[string]bool{}
	for _, n := range slices.Sorted(maps.Keys(all)) {
		if !built[n] {
			continue
		}
		if f, err := parser.ParseFile(token.NewFileSet(), n, all[n], parser.SkipObjectResolution); err == nil {
			maps.Copy(declared, declaredNames(f))
		}
	}
	for _, n := range slices.Sorted(maps.Keys(all)) {
		ok := built[n]
		// ⛔ A file the build leaves out is judged all the same: a guard in
		// g_windows.go or behind a tag is a guard, and deleting it from a host that
		// does not build it must not pass. Only its PARSE failure is not a refusal.
		// It is judged by its own names alone (it may not see the others'): an
		// unknown qualifier is then an import, which errs toward refusing.
		siblings := declared
		if !ok {
			siblings = nil
		}
		funcs, err := funcsIn(dir, path.Base(n), all[n], siblings)
		if err != nil {
			if ok {
				return pkgRead{}, &parseError{n, err}
			}
			continue
		}
		out.funcs[n], out.src[n] = funcs, all[n]
	}
	return out, nil
}

// removalsIn is what the push removes from one file it modifies or deletes.
// broken says err is a file of the HEAD side that the build includes and that does
// not parse: a refusal, where any other err is only said.
//
// It reads the base's tree against the pushed one and nothing else: what a sweep
// of the branch asked about is judged on its own, by content (ledger.go).
func removalsIn(was, now source, f string) (gone []removal, broken bool, err error) {
	dir := path.Dir(f)
	old, err := pkgOf(was, dir)
	if err != nil {
		return nil, false, err
	}
	// A file the base does not hold (new, or unparsable and left out of its build)
	// has nothing to lose, but its HEAD side is still read: it may be built, and
	// broken, now.
	oldSrc := old.src[f]
	cur, err := pkgOf(now, dir)
	if err != nil {
		var pe *parseError
		return nil, errors.As(err, &pe), err
	}
	fresh := freshConds(old.funcs, cur.funcs)
	if isGenerated(oldSrc) && isGenerated(cur.src[f]) {
		return nil, false, nil // regenerated, not edited: the generator is what holds it
	}
	return removedFrom(f, old.funcs, cur.funcs, fresh), false, nil
}

// splitTrailer reads "<file>:<func>: <reason>" into the key "<file>:<func>" and the
// reason, both empty for a line without a reason. A function key can hold a colon
// (a map key `h["a:b"]`), so the reason starts at the first ": " that follows a
// colon of the key; a line spelled "<file>:<func>:<reason>" keeps splitting at its
// second colon.
func splitTrailer(s string) (key, reason string) {
	if i := strings.Index(s, ": "); i > 0 && strings.Contains(s[:i], ":") {
		file, fn, _ := strings.Cut(s[:i], ":")
		key, reason = strings.TrimSpace(file)+":"+strings.TrimSpace(fn), strings.TrimSpace(s[i+2:])
	} else if parts := strings.SplitN(s, ":", 3); len(parts) == 3 {
		key, reason = strings.TrimSpace(parts[0])+":"+strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
	}
	if reason == "" {
		return "", ""
	}
	return key, reason
}

// removalTrailers reads the Refusal-Removed trailers of the pushed commits:
// "<file>:<func>: <reason>" becomes the key "<file>:<func>" and the reason. A
// trailer without a reason answers nothing. Of two commits that answer for one
// key, the newest is the one read.
func removalTrailers(root, base string) (map[string]string, error) {
	out, err := gitOut(root, "log", "--format=%(trailers:key="+trailerKey+",valueonly,unfold)", base+"..HEAD")
	if err != nil {
		return nil, err
	}
	why := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		key, reason := splitTrailer(line)
		if key == "" {
			continue
		}
		// git log lists the newest commit first, and its word is the last one: a
		// reason a later commit corrects must not be answered by the stale one.
		if _, said := why[key]; !said {
			why[key] = reason
		}
	}
	return why, nil
}

// strayTrailers is the keys ("<file>:<func>") of the lines of the pushed commits'
// messages that spell a Refusal-Removed trailer and that git does not read as one:
// a trailer block is the LAST paragraph of a message (git-interpret-trailers(1)), so
// a line in a paragraph above it, say above a separate Co-Authored-By paragraph,
// answers nothing. It is only used to say so: it never answers a removal.
func strayTrailers(root, base string) (map[string]bool, error) {
	out, err := gitOut(root, "log", "-z", "--format=%B", base+"..HEAD")
	if err != nil {
		return nil, err
	}
	stray := map[string]bool{}
	for _, msg := range strings.Split(string(out), "\x00") {
		for _, line := range strings.Split(msg, "\n") {
			head, rest, ok := strings.Cut(strings.TrimSpace(line), ":")
			if !ok || !strings.EqualFold(strings.TrimSpace(head), trailerKey) {
				continue
			}
			if key, _ := splitTrailer(strings.TrimSpace(rest)); key != "" {
				stray[key] = true
			}
		}
	}
	return stray, nil
}

// touchedFiles is the Go files the push names. It asks for the commits' own names,
// not the net diff, so a guard added and deleted inside the push is still named;
// -z, so a non-ASCII name is the raw one; and a merge commit is shown against its
// FIRST parent (what the merge brought onto this branch). With worktree the commit
// being made is not in the range: the index and working tree against base are
// named too, added files included.
func touchedFiles(root, base string, worktree bool) ([]string, error) {
	out, err := gitOut(root, "log", "-z", "--format=", "--name-only", "--no-renames", "--full-history", "--diff-merges=first-parent", base+"..HEAD", "--", "*.go")
	if err != nil {
		return nil, err
	}
	all := string(out)
	if worktree {
		more, err := gitOut(root, "diff", "-z", "--name-only", "--no-renames", base, "--", "*.go")
		if err != nil {
			return nil, err
		}
		all += "\x00" + string(more)
	}
	files := judgedFilesZ(all)
	slices.Sort(files)
	return slices.Compact(files), nil
}

// judgedFilesZ is judgedFiles for the NUL-separated names of a `-z` listing, used as
// git printed them: judgedFiles trims and splits on newlines, which would lose a
// directory whose name starts with white space or holds a newline.
func judgedFilesZ(list string) []string {
	var out []string
	for _, n := range strings.Split(list, "\x00") {
		if strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") && !underSkippedDir(n) {
			out = append(out, n)
		}
	}
	return out
}

// mergeSwept adds the removals a sweep vouched for to those the base side says.
// The base side may already say one. Where it is the same refusal, said with or
// without where the guard went, it is said once: with where, which the base
// side cannot know.
func mergeSwept(gone, swept []removal) []removal {
	for _, r := range swept {
		at := slices.IndexFunc(gone, func(g removal) bool {
			g.unswept = spot{}
			plain := r
			plain.unswept = spot{}
			return g == plain
		})
		switch {
		case at < 0:
			gone = append(gone, r)
		case r.unswept != spot{} && gone[at].unswept == spot{}:
			gone[at].unswept = r.unswept
		}
	}
	return gone
}

// judgeRemoved fills v.removed, v.allowed and v.broken from what the push
// deletes. With worktree the HEAD side is the working tree, for a push the hook
// meets before the commit it sends exists.
func judgeRemoved(v *verdictOf, base string, worktree bool) {
	head, args := "HEAD", []string{"diff", "-z", "--name-only", "--no-renames", "--diff-filter=MD", base, "HEAD", "--", "*.go"}
	if worktree {
		head, args = "", []string{"diff", "-z", "--name-only", "--no-renames", "--diff-filter=MD", base, "--", "*.go"}
	}
	list, err := gitOut(v.root, args...)
	if err != nil {
		v.failed = append(v.failed, "refusals removed: "+err.Error())
		return
	}
	// What a sweep vouched for and the push committed, then dropped: by content alone.
	swept, err := sweptRemovals(v.root, base, worktree)
	if err != nil {
		// ⛔ Not judged is refused: a ledger that cannot be read against the push
		// vouches for nothing, and excuses nothing.
		v.unread = append(v.unread, err.Error())
		return
	}
	var gone []removal
	for _, f := range judgedFilesZ(string(list)) {
		g, broken, err := removalsIn(source{v.root, base}, source{v.root, head}, f)
		switch {
		case broken:
			v.broken = append(v.broken, err.Error()) // a *parseError names its file
		case errors.As(err, new(*parseError)):
			// A BASE that does not parse is said: refusing it would deadlock the
			// push that repairs it. Git failing to answer is not that.
			v.unjudged = append(v.unjudged, f+": "+err.Error())
		case err != nil:
			v.failed = append(v.failed, f+": "+err.Error())
		}
		gone = append(gone, g...)
	}
	gone = mergeSwept(gone, swept)
	if len(gone) == 0 {
		return
	}
	why, err := removalTrailers(v.root, base)
	if err != nil {
		v.failed = append(v.failed, "refusals removed: "+err.Error())
		return
	}
	strays, err := strayTrailers(v.root, base)
	if err != nil {
		v.failed = append(v.failed, "refusals removed: "+err.Error())
		return
	}
	for _, r := range gone {
		if _, ok := why[r.trailerKeyOf()]; !ok && strays[r.trailerKeyOf()] && !slices.Contains(v.stray, r.trailerKeyOf()) {
			v.stray = append(v.stray, r.trailerKeyOf())
		}
		if reason, ok := why[r.trailerKeyOf()]; ok {
			v.allowed = append(v.allowed, fmt.Sprintf("refusal REMOVED, allowed by %s: %s — %s", trailerKey, r, reason))
			continue
		}
		v.removed = append(v.removed, r)
	}
}
