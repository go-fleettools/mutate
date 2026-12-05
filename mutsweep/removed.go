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
// An `if` whose condition can never be true (`false && C`, `!true`, `x && !x`,
// `C && len(p) < 0`) is no refusal at all, so neutralising a guard that way is a
// removal too.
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
//   - a callee is found by its NAME among the package's functions, so two types
//     with a method of one name are one candidate: this errs toward allowing.
//   - one new function can answer the same refusal of two changed files.
//   - only the package's own directory is looked at, so a check moved to another
//     package is not found, and is a removal here.
//   - the trailer is matched by file and function exactly as the refusal prints
//     them; it covers every refusal deleted from that function in this push.
//   - `false` is read as the predeclared constant: a shadowed one is not seen.

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/constant"
	"go/parser"
	"go/printer"
	"go/scanner"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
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
	// swept marks a refusal that came from the ledger, not from the base's tree: a
	// guard of this branch's own, whose body is a draft's. See removedFrom.
	swept bool
}

func (r ref) id() string { return r.cond + "\x00" + r.body }

// fnRefusals is one function's refusals and what it calls.
type fnRefusals struct {
	bare  string // the name a call spells
	refs  []ref
	calls []string // the names it calls
}

// removal is one refusal of the base that the pushed tree no longer has.
type removal struct {
	file    string // repo-relative, slash-separated
	fn      string // Name, or Type.Name for a method, whatever its receiver's pointer-ness
	cond    string
	changed bool // the function still has the condition, but returns something else
}

func (r removal) String() string {
	s := r.file + ":" + r.fn + "  if " + r.cond
	if r.changed {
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
// function literal, an index expression).
func calleeName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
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

// andTerms is the operands of the top-level `&&` chain of a condition, each
// normalised; a condition that does not parse is one term of its own text.
func andTerms(cond string) []string {
	e, err := parser.ParseExpr(cond)
	if err != nil {
		return []string{cond}
	}
	fset := token.NewFileSet()
	var out []string
	var walk func(x ast.Expr)
	walk = func(x ast.Expr) {
		switch y := x.(type) {
		case *ast.ParenExpr:
			walk(y.X)
		case *ast.BinaryExpr:
			if y.Op == token.LAND {
				walk(y.X)
				walk(y.Y)
				return
			}
			out = append(out, norm(fset, x))
		default:
			out = append(out, norm(fset, x))
		}
	}
	walk(e)
	return out
}

// holds says whether the condition head still asks what the condition entry
// asked: the same condition, or the entry's `&&` operands all kept and another
// added (a strengthening). Never a weakening: `entry || x` is not held, and a
// text that merely CONTAINS the entry (`cerr != nil` for `err != nil`) is not.
func holds(head, entry string) bool {
	have := andTerms(head)
	for _, t := range andTerms(entry) {
		if !slices.Contains(have, t) {
			return false
		}
	}
	return true
}

// predeclaredTypes are the type names a conversion `T(x)` may spell.
var predeclaredTypes = []string{
	"any", "bool", "byte", "complex64", "complex128", "error", "float32", "float64",
	"int", "int8", "int16", "int32", "int64", "rune", "string",
	"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
}

// isTypeExpr says whether e can only be a type: the callee of a conversion.
func isTypeExpr(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return isTypeExpr(x.X)
	case *ast.Ident:
		return slices.Contains(predeclaredTypes, x.Name)
	case *ast.StarExpr, *ast.ArrayType, *ast.MapType, *ast.ChanType, *ast.FuncType, *ast.InterfaceType, *ast.StructType:
		return true
	}
	return false
}

// zeroExpr says whether e is a zero value, however it is spelled: nil, false, a
// numeric or string literal of zero, an empty composite literal (`T{}`), or a
// conversion of one (`error(nil)`, `int(0)`).
func zeroExpr(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return zeroExpr(x.X)
	case *ast.Ident:
		return x.Name == "nil" || x.Name == "false"
	case *ast.BasicLit:
		v := constant.MakeFromLiteral(x.Value, x.Kind, 0)
		switch v.Kind() {
		case constant.String:
			return constant.StringVal(v) == ""
		default: // numbers and characters; Sign reads an unknown value as 1
			return constant.Sign(v) == 0
		}
	case *ast.CompositeLit:
		return len(x.Elts) == 0
	case *ast.CallExpr:
		return len(x.Args) == 1 && isTypeExpr(x.Fun) && zeroExpr(x.Args[0])
	}
	return false
}

// bareZeroReturn says whether a refusal's body (bodyTokens, which parse as a
// block) does nothing but return zero values, whatever their spelling: a guard
// whose body became that no longer refuses. A body that does not parse is not one.
func bareZeroReturn(body string) bool {
	f, err := parser.ParseFile(token.NewFileSet(), "", "package p\nfunc _() "+body, 0)
	if err != nil {
		return false
	}
	fd := f.Decls[0].(*ast.FuncDecl)
	return fd.Body != nil && len(fd.Body.List) == 1 && zeroReturn(fd.Body.List[0])
}

// zeroReturn says whether s is a return of zero values only.
func zeroReturn(s ast.Stmt) bool {
	ret, ok := s.(*ast.ReturnStmt)
	return ok && !slices.ContainsFunc(ret.Results, func(e ast.Expr) bool { return !zeroExpr(e) })
}

// conjuncts is the operands of the top-level `&&` chain of e.
func conjuncts(e ast.Expr) []ast.Expr {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return conjuncts(x.X)
	case *ast.BinaryExpr:
		if x.Op == token.LAND {
			return append(conjuncts(x.X), conjuncts(x.Y)...)
		}
	}
	return []ast.Expr{e}
}

// unparen strips the parentheses around e.
func unparen(e ast.Expr) ast.Expr {
	for p, ok := e.(*ast.ParenExpr); ok; p, ok = e.(*ast.ParenExpr) {
		e = p.X
	}
	return e
}

// complement is the comparison operator that is true exactly when op is not.
var complement = map[token.Token]token.Token{
	token.EQL: token.NEQ, token.NEQ: token.EQL,
	token.LSS: token.GEQ, token.GEQ: token.LSS,
	token.GTR: token.LEQ, token.LEQ: token.GTR,
}

// neverBoth says whether no input makes a and b both true: one is the negation of
// the other, or they are the opposite comparisons of the same operands, or the same
// operand is asked equal to two different literals.
func neverBoth(a, b ast.Expr) bool {
	fset := token.NewFileSet()
	if negates(fset, a, b) || negates(fset, b, a) {
		return true
	}
	ca, aok := unparen(a).(*ast.BinaryExpr)
	cb, bok := unparen(b).(*ast.BinaryExpr)
	return aok && bok && norm(fset, ca.X) == norm(fset, cb.X) && contradict(fset, ca, cb)
}

// contradict says whether two comparisons of the same left operand are never both
// true: opposite operators over the same right operand, or `==` to two different
// literals of one kind.
func contradict(fset *token.FileSet, ca, cb *ast.BinaryExpr) bool {
	if norm(fset, ca.Y) == norm(fset, cb.Y) {
		return complement[ca.Op] == cb.Op
	}
	la, lok := ca.Y.(*ast.BasicLit)
	lb, mok := cb.Y.(*ast.BasicLit)
	return ca.Op == token.EQL && cb.Op == token.EQL && lok && mok && la.Kind == lb.Kind
}

// negates says whether n is `!x`, x being the expression it is asked against.
func negates(fset *token.FileSet, n, x ast.Expr) bool {
	u, ok := unparen(n).(*ast.UnaryExpr)
	return ok && u.Op == token.NOT && norm(fset, unparen(u.X)) == norm(fset, unparen(x))
}

// neverTrue says whether no input makes the single comparison e true: `x < x`, or
// a length or capacity below zero.
func neverTrue(e ast.Expr) bool {
	b, ok := unparen(e).(*ast.BinaryExpr)
	return ok && (selfOrdered(b) || negativeLen(b))
}

// selfOrdered says whether b is `x < x` or `x > x`.
func selfOrdered(b *ast.BinaryExpr) bool {
	return (b.Op == token.LSS || b.Op == token.GTR) && norm(token.NewFileSet(), b.X) == norm(token.NewFileSet(), b.Y)
}

// negativeLen says whether b is `len(..) < 0` or `cap(..) < 0`.
func negativeLen(b *ast.BinaryExpr) bool {
	call, isCall := unparen(b.X).(*ast.CallExpr)
	lit, isLit := unparen(b.Y).(*ast.BasicLit)
	return isCall && isLit && b.Op == token.LSS && lit.Value == "0" && lenOrCap(call.Fun)
}

func lenOrCap(e ast.Expr) bool {
	fn, isIdent := e.(*ast.Ident)
	return isIdent && (fn.Name == "len" || fn.Name == "cap")
}

// deadCond says whether the condition can never be true because of an operand of
// its `&&` chain: a constant false, a comparison no value passes, or two operands
// no input satisfies together (`x && !x`). A condition that does not parse is not.
// It reads syntax only: a `len(p) < 0` over a shadowed `len` is not seen.
func deadCond(cond string) bool {
	e, err := parser.ParseExpr(cond)
	if err != nil {
		return false
	}
	terms := conjuncts(e)
	for i, t := range terms {
		if alwaysFalse(t) || neverTrue(t) {
			return true
		}
		for _, u := range terms[:i] {
			if neverBoth(u, t) {
				return true
			}
		}
	}
	return false
}

// neutered says whether the HEAD guard r is the ledger entry b made to refuse
// nothing: its body became a bare return of zero values, which the entry's was not.
// (A condition no input satisfies is no refusal at all, see funcsOf.)
func neutered(r, b ref) bool {
	return bareZeroReturn(r.body) && !bareZeroReturn(b.body)
}

// holdSwept settles which of the ledger entries among rest HEAD's guards still hold:
// a guard holds an entry when its condition is the entry's, or the entry's with more
// `&&` operands, and it was not neutered. Each guard answers ONE entry, and the
// choice is a maximum bipartite matching (augmenting paths), so no entry is refused
// that another assignment would have kept. It returns, per entry of rest, whether it
// is held, and the guards no entry used.
func holdSwept(rest, spare []ref) (held []bool, left []ref) {
	held = make([]bool, len(rest))
	owner := make([]int, len(spare)) // the entry using each guard, or -1
	for j := range owner {
		owner[j] = -1
	}
	var augment func(i int, seen []bool) bool
	augment = func(i int, seen []bool) bool {
		for j, s := range spare {
			if seen[j] || !holds(s.cond, rest[i].cond) || neutered(s, rest[i]) {
				continue
			}
			seen[j] = true
			if owner[j] < 0 || augment(owner[j], seen) {
				owner[j] = i
				return true
			}
		}
		return false
	}
	for i, b := range rest {
		held[i] = b.swept && augment(i, make([]bool, len(spare)))
	}
	for j, s := range spare {
		if owner[j] < 0 {
			left = append(left, s)
		}
	}
	return held, left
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

// bodyTokens is what a refusal's block does, as tokens: whitespace and comments
// are gone, and a string or character literal is blanked, so a reworded message
// is the same refusal and `errors.New("x")` made `nil` is not.
func bodyTokens(fset *token.FileSet, src []byte, b *ast.BlockStmt) string {
	text := src[fset.Position(b.Pos()).Offset:fset.Position(b.End()).Offset]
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

// funcsOf groups the refusals of one file by their function.
func funcsOf(dir, name string, src []byte) (map[string]*fnRefusals, error) {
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
	ifAt := map[string]*ast.IfStmt{}
	ast.Inspect(f, func(n ast.Node) bool {
		if i, ok := n.(*ast.IfStmt); ok {
			ifAt[fmt.Sprint(fset.Position(i.Pos()).Line, "\x00", norm(fset, i.Cond))] = i
		}
		return true
	})
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			decls = append(decls, fd)
			fr := get(funcKey(fd), fd.Name.Name)
			ast.Inspect(fd, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					fr.calls = append(fr.calls, calleeName(c.Fun))
				}
				return true
			})
		}
	}
	for _, g := range guardsOfFile(dir, name, fset, f, src, false, false) {
		// guardsOfIf names an `if` by where it starts and what it asks, so the
		// statement is always found.
		ifs := ifAt[fmt.Sprint(g.line, "\x00", g.cond)]
		if deadCond(g.cond) {
			continue // a guard that cannot fire refuses nothing
		}
		fr := out[packageLevel]
		for _, fd := range decls {
			if g.line >= fset.Position(fd.Pos()).Line && g.line <= fset.Position(fd.End()).Line {
				fr = get(funcKey(fd), fd.Name.Name)
			}
		}
		fr.refs = append(fr.refs, ref{g.cond, bodyTokens(fset, src, ifs.Body), orsOf(fset, ifs.Cond), g.line, false})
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
			for _, c := range byName[name] {
				if seen[c] {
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
				if !done[i] && !slices.Contains(used, i) && u.cond == op && u.body == spare[si].body {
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
			gone = append(gone, removal{file, key, u.cond, true})
		case take(&spare, func(r ref) bool { return r.body == u.body }):
			// The condition was edited in place: the sweep judges the edited line.
		default:
			gone = append(gone, removal{file, key, u.cond, false})
		}
	}
	return gone
}

// removedFrom compares one file's base functions with the pushed package.
func removedFrom(file string, base, head pkgFuncs, fresh map[string]int) []removal {
	byName := map[string][]*fnRefusals{}
	var pool []ref // the refusals of functions the base did not have
	for f, fns := range head {
		for key, fn := range fns {
			byName[fn.bare] = append(byName[fn.bare], fn)
			if base[f][key] == nil {
				pool = append(pool, fn.refs...)
			}
		}
	}
	var gone []removal
	for _, key := range slices.Sorted(maps.Keys(base[file])) {
		was := base[file][key]
		now := head[file][key]
		if now == nil {
			// The function is gone, renamed, or moved to another file: its
			// refusals are answered only by the same refusal in a NEW function.
			for _, b := range was.refs {
				if !take(&pool, func(r ref) bool { return r.id() == b.id() }) {
					gone = append(gone, removal{file, key, b.cond, false})
				}
			}
			continue
		}
		spare := slices.Clone(now.refs)
		helped := newCallee(now, byName, fresh)
		var unmatched, rest []ref
		for _, b := range was.refs {
			if !take(&spare, func(r ref) bool { return r.id() == b.id() }) {
				rest = append(rest, b)
			}
		}
		// ⛔ A guard of the ledger that HEAD still holds, with the same condition or
		// strengthened by an `&&` (a draft edited before its commit), is not removed:
		// its body is a draft's, and the base never had it. Each HEAD guard answers
		// ONE entry (a maximum matching, holdSwept); a body made a bare return of
		// zero values, or a condition made one no input satisfies, which the draft's
		// was not, is a removal.
		held, spare := holdSwept(rest, spare)
		for i, b := range rest {
			switch {
			case held[i]:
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
		args := []string{"ls-tree", "--name-only", s.ref}
		if dir != "." {
			args = append(args, dir+"/")
		}
		list, err := gitOut(s.root, args...)
		return strings.Fields(string(list)), err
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
	for _, n := range slices.Sorted(maps.Keys(all)) {
		ok, err := ctx.MatchFile(dir, path.Base(n))
		if err != nil {
			return pkgRead{}, &parseError{n, err}
		}
		// ⛔ A file the build leaves out is judged all the same: a guard in
		// g_windows.go or behind a tag is a guard, and deleting it from a host that
		// does not build it must not pass. Only its PARSE failure is not a refusal.
		funcs, err := funcsOf(dir, path.Base(n), all[n])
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
func removalsIn(was, now source, f string, swept []ledgerEntry) (gone []removal, broken bool, err error) {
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
	// What a callee ADDED is read against the real base, before the ledger.
	fresh := freshConds(old.funcs, cur.funcs)
	// What this branch's sweeps asked about counts as the base's: see ledger.go.
	overlay(old.funcs, f, swept)
	if isGenerated(oldSrc) && isGenerated(cur.src[f]) {
		return nil, false, nil // regenerated, not edited: the generator is what holds it
	}
	return removedFrom(f, old.funcs, cur.funcs, fresh), false, nil
}

// removalTrailers reads the Refusal-Removed trailers of the pushed commits:
// "<file>:<func>: <reason>" becomes the key "<file>:<func>" and the reason. A
// trailer without a reason answers nothing.
func removalTrailers(root, base string) (map[string]string, error) {
	out, err := gitOut(root, "log", "--format=%(trailers:key="+trailerKey+",valueonly,unfold)", base+"..HEAD")
	if err != nil {
		return nil, err
	}
	why := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.SplitN(line, ":", 3)
		if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
			why[strings.TrimSpace(parts[0])+":"+strings.TrimSpace(parts[1])] = strings.TrimSpace(parts[2])
		}
	}
	return why, nil
}

// touchedFiles is the Go files the push names. It asks for the commits' own names,
// not the net diff, so a guard added and deleted inside the push is still named;
// -z, so a non-ASCII name is the raw one the ledger holds; and a merge commit is
// shown against its FIRST parent (what the merge brought onto this branch), so a
// file only an evil merge changed is named, without the noise of every file the
// other side changed (those are named by their own commits when the push holds
// them). With worktree the commit being made is not in the range: the index and
// working tree against base are named too, added files included.
func touchedFiles(root, base string, worktree bool) ([]string, error) {
	out, err := gitOut(root, "log", "-z", "--format=", "--name-only", "--no-renames", "--diff-merges=first-parent", base+"..HEAD", "--", "*.go")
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
	var names []string
	for _, n := range strings.Split(all, "\x00") {
		names = append(names, judgedFiles([]byte(n))...)
	}
	return names, nil
}

// pkgReadOf is a package read once: its refusals, or why it could not be.
type pkgReadOf struct {
	read pkgRead
	err  error
}

// movedTo says whether a file of the push, in f's directory, now defines a
// function that a ledger entry of f guards: the draft's function was committed
// in another file. A package that cannot be read answers true, so that f is
// judged and the unreadable package is said there.
func movedTo(root, head, f string, touched []string, entries []ledgerEntry, pkgs map[string]pkgReadOf) bool {
	dir := path.Dir(f)
	var near []string
	for _, t := range touched {
		if path.Dir(t) == dir {
			near = append(near, t)
		}
	}
	if len(near) == 0 {
		return false
	}
	p, ok := pkgs[dir]
	if !ok {
		p.read, p.err = pkgOf(source{root, head}, dir)
		pkgs[dir] = p
	}
	if p.err != nil {
		return true
	}
	for _, t := range near {
		for _, e := range entries {
			if p.read.funcs[t][e.Fn] != nil {
				return true
			}
		}
	}
	return false
}

// judgeRemoved fills v.removed, v.allowed and v.broken from what the push
// deletes. With worktree the HEAD side is the working tree, for a push the hook
// meets before the commit it sends exists.
func judgeRemoved(v *verdictOf, base string, worktree bool) {
	head, args := "HEAD", []string{"diff", "--name-only", "--no-renames", "--diff-filter=MD", base, "HEAD", "--", "*.go"}
	if worktree {
		head, args = "", []string{"diff", "--name-only", "--no-renames", "--diff-filter=MD", base, "--", "*.go"}
	}
	list, err := gitOut(v.root, args...)
	if err != nil {
		v.failed = append(v.failed, "refusals removed: "+err.Error())
		return
	}
	swept, err := branchLedger(v.root)
	if err != nil {
		v.unread = append(v.unread, err.Error())
	}
	files := judgedFiles(list)
	var touched []string // what the push changes at all, asked once and only if needed
	asked := false
	pkgs := map[string]pkgReadOf{}
	for _, f := range slices.Sorted(maps.Keys(swept)) {
		if slices.Contains(files, f) {
			continue
		}
		if !asked {
			asked = true
			if touched, err = touchedFiles(v.root, base, worktree); err != nil {
				v.failed = append(v.failed, "refusals removed: "+err.Error())
				return
			}
		}
		// ⛔ A ledger entry's file the push does not touch holds no guard the push
		// removed, whatever a sibling branch swept there. A function the push
		// moved to another file of the package is the file's own removal.
		if slices.Contains(touched, f) || movedTo(v.root, head, f, touched, swept[f], pkgs) {
			files = append(files, f)
		}
	}
	var gone []removal
	for _, f := range files {
		g, broken, err := removalsIn(source{v.root, base}, source{v.root, head}, f, swept[f])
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
	if len(gone) == 0 {
		return
	}
	why, err := removalTrailers(v.root, base)
	if err != nil {
		v.failed = append(v.failed, "refusals removed: "+err.Error())
		return
	}
	for _, r := range gone {
		if reason, ok := why[r.trailerKeyOf()]; ok {
			v.allowed = append(v.allowed, fmt.Sprintf("refusal REMOVED, allowed by %s: %s — %s", trailerKey, r, reason))
			continue
		}
		v.removed = append(v.removed, r)
	}
}
