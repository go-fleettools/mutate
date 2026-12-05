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
	"strconv"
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
	// dead marks a guard no input makes fire (deadCond). It is read on the HEAD side
	// only (removedFrom): the base's and the ledger's refusals are never dropped for it.
	dead bool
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
	if !(ca.Op == token.EQL && cb.Op == token.EQL && lok && mok && la.Kind == lb.Kind) {
		return false
	}
	// ⛔ Compared as VALUES (go/constant), not as spellings: `x == 1 && x == 0x1` and
	// "a" against `a` are one value, and satisfiable.
	va, vb := constant.MakeFromLiteral(la.Value, la.Kind, 0), constant.MakeFromLiteral(lb.Value, lb.Kind, 0)
	return constant.Compare(va, token.NEQ, vb) // false when either is Unknown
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

// pureCond says whether evaluating e twice gives the same value and does nothing
// else: identifiers, literals, selectors (a field or a qualified name) and operators,
// and the builtin len and cap of such operands. A call, a receive, or an index or
// slice of one (`f()[0]`) is not pure: `next() == 1 && next() == 2` is satisfiable,
// and `more() && !more()` too (go.dev/ref/spec#Order_of_evaluation: operands are
// evaluated left to right, each call is its own evaluation). A method value is a
// selector and cannot be told from a field by syntax; it can only be compared with
// nil, which is the same value both times.
func pureCond(e ast.Expr) bool {
	pure := true
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if !lenOrCap(x.Fun) || len(x.Args) != 1 {
				pure = false
			}
		case *ast.UnaryExpr:
			if x.Op == token.ARROW {
				pure = false
			}
		}
		return pure
	})
	return pure
}

// deadCond says whether the condition can never be true because of an operand of
// its `&&` chain: a constant false, a comparison no value passes, or two operands
// no input satisfies together (`x && !x`). A condition that does not parse is not,
// and neither is one that is not pureCond: it can give another value the second time.
// It reads syntax only: a `len(p) < 0` over a shadowed `len` is not seen.
//
// ⛔ It is used on the HEAD side only (removalsIn): a dead HEAD guard cannot answer a
// refusal. It never drops or excuses a refusal of the base or of the ledger: a
// base guard such as `next() == 1 && next() == 2` that a branch deletes is refused.
func deadCond(cond string) bool {
	e, err := parser.ParseExpr(cond)
	if err != nil || !pureCond(e) {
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

// refusesBody says whether a guard body (bodyTokens) is SEEN to refuse (strict): its
// LAST statement is a panic of a value that is not zero, a t.Fatal*, log.Fatal* or an
// os.Exit of a non-zero literal (by value), or a return whose last result is a call
// with at least one argument that is not nil (`fmt.Errorf("x")`, `errors.New("x")`,
// a wrapping call). A name or selector never counts (`return e`, `return x.err`: the
// AST does not say it is not a nil error declared elsewhere), nor a literal (its type
// is unknown), nor `errors.Join()`. A denylist of the spellings of "success" cannot be
// completed, so what is not seen to refuse is not one. A body that does not parse is
// not one.
func refusesBody(body string) bool {
	f, err := parser.ParseFile(token.NewFileSet(), "", "package p\nfunc _() "+body, 0)
	if err != nil {
		return false
	}
	fd := f.Decls[0].(*ast.FuncDecl)
	if fd.Body == nil || len(fd.Body.List) == 0 {
		return false
	}
	switch last := fd.Body.List[len(fd.Body.List)-1].(type) {
	case *ast.ReturnStmt:
		return len(last.Results) > 0 && refusingResult(last.Results[len(last.Results)-1])
	case *ast.ExprStmt:
		c, ok := last.X.(*ast.CallExpr)
		return ok && refusingCall(c)
	}
	return false
}

// refusingResult says whether e, the last result of a return, is seen to be a
// refusal: a CALL with at least one argument that is not nil, and that is not the
// conversion of a zero value (`fmt.Errorf("x")`, `errors.New("x")`, a wrapping call).
// A bare name or selector never counts (`return e` may be a nil error declared
// elsewhere), nor a call with no argument (`errors.Join()` is nil), nor a literal:
// the AST does not say whether the result is an error.
func refusingResult(e ast.Expr) bool {
	c, ok := unparen(e).(*ast.CallExpr)
	return ok && !zeroExpr(c) && slices.ContainsFunc(c.Args, func(a ast.Expr) bool {
		id, isID := unparen(a).(*ast.Ident)
		return !isID || id.Name != "nil"
	})
}

// refusingCall says whether c ends the path in failure: panic of a value that is not
// zero, t.Fatal, t.Fatalf, t.Fatalln (or log's), or os.Exit of a non-zero literal,
// compared by value (`0x0` and `00` are zero).
func refusingCall(c *ast.CallExpr) bool {
	switch fn := c.Fun.(type) {
	case *ast.Ident:
		// Only a nil panics with nothing worth the name: a message is no zero value, and
		// bodyTokens blanks every string to "", so a string is never read as zero here.
		if fn.Name != "panic" || len(c.Args) != 1 {
			return false
		}
		id, isID := unparen(c.Args[0]).(*ast.Ident)
		return !isID || id.Name != "nil"
	case *ast.SelectorExpr:
		x, ok := fn.X.(*ast.Ident)
		if !ok {
			return false
		}
		switch fn.Sel.Name {
		case "Fatal", "Fatalf", "Fatalln":
			return slices.Contains([]string{"t", "b", "f", "tb", "log"}, x.Name)
		case "Exit":
			if x.Name != "os" || len(c.Args) != 1 {
				return false
			}
			lit, isLit := unparen(c.Args[0]).(*ast.BasicLit)
			return isLit && lit.Kind == token.INT && !zeroExpr(lit)
		}
	}
	return false
}

// neutered says whether the HEAD guard r, of a condition that holds the ledger entry
// b, does NOT answer it. It answers only when (a) its body is byte-identical to the
// entry's, or (b) to that of a guard the base holds (unchanged is the set of the
// bodies of the base's own guards of the function: the push did not change it), or (c) it is seen to refuse (refusesBody, strict). (A condition no
// input satisfies is no refusal at all, see funcsOf.)
func neutered(r, b ref, unchanged map[string]bool) bool {
	return r.body != b.body && !unchanged[r.body] && !refusesBody(r.body)
}

// holdSwept settles which of the ledger entries among rest HEAD's guards still hold:
// a guard holds an entry when its condition is the entry's, or the entry's with more
// `&&` operands, and it was not neutered. Each guard answers ONE entry, and the
// choice is a maximum bipartite matching (augmenting paths), so no entry is refused
// that another assignment would have kept. It returns, per entry of rest, whether it
// is held, and the guards no entry used.
func holdSwept(rest, spare []ref, unchanged map[string]bool) (held []bool, left []ref) {
	held = make([]bool, len(rest))
	owner := make([]int, len(spare)) // the entry using each guard, or -1
	for j := range owner {
		owner[j] = -1
	}
	var augment func(i int, seen []bool) bool
	augment = func(i int, seen []bool) bool {
		for j, s := range spare {
			if seen[j] || !holds(s.cond, rest[i].cond) || neutered(s, rest[i], unchanged) {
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
		fr := out[packageLevel]
		for _, fd := range decls {
			if g.line >= fset.Position(fd.Pos()).Line && g.line <= fset.Position(fd.End()).Line {
				fr = get(funcKey(fd), fd.Name.Name)
			}
		}
		fr.refs = append(fr.refs, ref{g.cond, bodyTokens(fset, src, ifs.Body), orsOf(fset, ifs.Cond), g.line, false, deadCond(g.cond)})
	}
	return out, nil
}

// live is refs without the guards that cannot fire.
func live(refs []ref) []ref {
	return slices.DeleteFunc(slices.Clone(refs), func(r ref) bool { return r.dead })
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
				for _, r := range live(fn.refs) {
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
				for _, r := range live(c.refs) {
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
		// ⛔ A HEAD guard that no input fires (deadCond, pure operands only) is the
		// base's own when it is unchanged (the exact matching above), and answers
		// nothing else.
		spare = live(spare)
		unchanged := map[string]bool{}
		for _, b := range was.refs {
			if !b.swept {
				unchanged[b.body] = true
			}
		}
		held, spare := holdSwept(rest, spare, unchanged)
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
	overlay(old.funcs, f, seenInRange(was.root, was.ref, now.ref, f, swept))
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
			parts := strings.SplitN(rest, ":", 3)
			if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
				stray[strings.TrimSpace(parts[0])+":"+strings.TrimSpace(parts[1])] = true
			}
		}
	}
	return stray, nil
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
	return judgedFilesZ(all), nil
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

// maxRangeCommits bounds the commits seenInRange reads; past it every entry stays.
const maxRangeCommits = 300

// seenInRange keeps of the entries of file f those a push can remove. The base's
// guards are judged on the base itself, so an entry stands for a guard BEYOND the
// ones the base holds: it is kept only when some commit of base..head held more
// guards of that function and condition than the base does AND the head holds fewer
// than that commit did (committed in the push, dropped by a later commit of it). A
// guard no commit of the push ever held is a draft swept and reverted before any
// commit; one the head still holds is an addition, whatever body an earlier commit
// gave it: the push neither adds nor removes the first, and removes none of the second.
// While a key may lose a guard, EVERY entry of it is kept, not as many as may be lost:
// which entry stands for the dropped guard is the body comparison's to say, and keeping
// all of them sends more entries to it, so none is excused by a count (round 7).
// The condition alone counts, not the body: a commit that held the guard with
// another body held it, and the removal is judged on the body after. Any doubt (git
// failing, a file that does not parse, too many commits) keeps every entry.
func seenInRange(root, base, head, f string, extra []ledgerEntry) []ledgerEntry {
	if len(extra) == 0 {
		return extra
	}
	headRev, to := head, head // headRev "" is the working tree, which the range ends at HEAD
	if to == "" {
		to = "HEAD"
	}
	out, err := gitOut(root, "rev-list", "--max-count="+strconv.Itoa(maxRangeCommits+1), base+".."+to)
	if err != nil {
		return extra
	}
	commits := strings.Fields(string(out))
	if len(commits) > maxRangeCommits {
		return extra
	}
	counts := func(rev string) (map[[2]string]int, error) {
		var src []byte
		var err error
		if rev == "" { // the working tree
			src, err = readSource(filepath.Join(root, filepath.FromSlash(f)))
		} else {
			src, err = gitOut(root, "show", rev+":"+f)
		}
		if err != nil {
			return nil, nil // the file is absent from this revision
		}
		fns, err := funcsOf(".", f, src)
		if err != nil {
			return nil, err
		}
		n := map[[2]string]int{}
		for fn, refs := range fns {
			for _, r := range refs.refs {
				n[[2]string{fn, r.cond}]++
			}
		}
		return n, nil
	}
	held, err := counts(base)
	if err != nil {
		return extra
	}
	atHead, err := counts(headRev)
	if err != nil {
		return extra
	}
	peak := map[[2]string]int{} // the most guards of a key any commit of the range held
	for _, c := range commits {
		n, err := counts(c)
		if err != nil {
			return extra
		}
		for k, v := range n {
			peak[k] = max(peak[k], v)
		}
	}
	// What a push can remove of a key: the guards beyond the base's that a commit
	// held (peak - base) and the head no longer holds (peak - head), whichever is
	// fewer. A guard the base never held and the head still holds is an addition,
	// whatever body an earlier commit gave it.
	beyond := map[[2]string]int{}
	for k, v := range peak {
		beyond[k] = max(0, min(v-held[k], v-atHead[k]))
	}
	var res []ledgerEntry
	for _, e := range extra {
		k := [2]string{e.Fn, e.Cond}
		if beyond[k] > 0 { // which of several entries stands for the dropped guard is the body's to say
			res = append(res, e)
		}
	}
	return res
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
	swept, err := v.ledger()
	if err != nil {
		v.unread = append(v.unread, err.Error())
	}
	files := judgedFilesZ(string(list))
	var touched []string // what the push changes at all, asked once and only if needed
	asked := false
	pkgs := map[string]pkgReadOf{}
	for _, f := range slices.Sorted(maps.Keys(swept)) {
		if slices.Contains(files, f) {
			continue
		}
		// A file the push does not touch loses nothing: a guard the base holds is
		// still there, and one the base lacks that some commit of the push held would
		// be removed by a commit naming the file (seenInRange). Content decides, never
		// a branch name.
		if !asked {
			asked = true
			if touched, err = touchedFiles(v.root, base, worktree); err != nil {
				v.failed = append(v.failed, "refusals removed: "+err.Error())
				return
			}
		}
		// A file the base does not hold has no guard to lose unless the push names it.
		// A function the push moved to another file of the package is the file's own
		// removal.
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
