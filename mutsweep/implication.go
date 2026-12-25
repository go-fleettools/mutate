package main

// # A CHANGED CONDITION ANSWERS ONLY WHAT IT IMPLIES (#119)
//
// A base refusal `if OLD { return E }` whose head has a guard `if NEW { return E }`
// elsewhere in the function (same returns) is answered only if the head refuses
// wherever the base refused: OLD => NEW. That is proven here, mechanically, or it
// is not: `err != nil` -> `x < 0` is a removal of the err check, whatever the body.
//
// What is proven, and nothing else:
//
//   - identical text, the whole text: a tree holding a node that types.ExprString
//     abbreviates (`T{…}`, `(func… literal)`, a bad expression, a struct type
//     whose field tags it drops) proves nothing
//     but byte equality of the two conditions;
//   - the same operand (an identifier or a selector chain) compared to integer
//     constants, by inclusion of the REAL intervals: n < 0 => n < 1,
//     a < 0 => a <= 0, x == 3 => x >= 0, x == 3 => x != 4. The operand's type is
//     not known here, so only what holds on every ordered type is proven: a
//     float64 `r > 0` does NOT imply `r >= 1`. Real inclusion is sound on the
//     integers (a subset), and on NaN: every comparison but != is false there, so
//     a true OLD other than != excludes NaN, and != implies only the same !=.
//     A constant past 2^24 in magnitude proves nothing: Go rounds it to a float
//     operand's type (review of c45d8e8, N1);
//   - `NEW = A || B`: OLD => A or OLD => B; `NEW = A && B`: both;
//     `OLD = A && B`: A => NEW or B => NEW; `OLD = A || B`: both.
//
// Anything else (calls, other operands, float literals, an overflowing bound) is
// changed.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strconv"
)

// implies says whether the condition text old being true makes the condition text
// new true, by the rules above. It fails closed: false when it cannot tell.
func implies(old, new string) bool {
	if old == new {
		return true
	}
	o, err := parser.ParseExpr(old)
	if err != nil {
		return false
	}
	n, err := parser.ParseExpr(new)
	if err != nil {
		return false
	}
	if abbreviated(o) || abbreviated(n) {
		return false
	}
	return impliesTerms(logicalTerms(o), logicalTerms(n))
}

// abbreviated says whether e holds a node types.ExprString does not print in
// full, so that two different trees could print alike.
func abbreviated(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.CompositeLit, *ast.FuncLit, *ast.BadExpr,
			*ast.StructType: // field tags are not printed

			found = true
		}
		return !found
	})
	return found
}

// maxTerms bounds the work: a side of more logical nodes (the operands of && and
// || and the connectives themselves) than this proves nothing. The table of
// impliesTerms is len(o) × len(n) cells, each filled once, so the walk costs at
// most maxTerms² cells whatever the shape (review of b76ae8b: the recursion it
// replaces split both sides at every level, 4× per level). A side of k leaves
// has 2k-1 nodes, always odd: 63 is 32 leaves, and an odd cap is one a test can
// sit on (an even one would make `>` and `>=` the same refusal).
const maxTerms = 63

// term is one logical node of a condition, its parentheses removed: a connective
// (op is && or ||, l and r index its operands) or a leaf (op is token.ILLEGAL).
type term struct {
	e      ast.Expr
	op     token.Token
	l, r   int
	text   string
	a      atom
	isAtom bool
}

// logicalTerms lists the logical nodes of e in post-order: every operand before
// its connective, the whole condition last; nil past maxTerms, before any text is
// printed, so a long condition costs one walk and no more. A connective is never
// an atom (atomOf's operator switch refuses && and ||).
func logicalTerms(e ast.Expr) []term {
	var ts []term
	var walk func(e ast.Expr) int
	walk = func(e ast.Expr) int {
		e = ast.Unparen(e)
		t := term{e: e}
		switch b := e.(type) {
		case *ast.BinaryExpr:
			switch b.Op {
			case token.LAND, token.LOR:
				t.op, t.l, t.r = b.Op, walk(b.X), walk(b.Y)
			}
		}
		ts = append(ts, t)
		return len(ts) - 1
	}
	walk(e)
	if len(ts) > maxTerms {
		return nil
	}
	for i := range ts {
		ts[i].text = types.ExprString(ts[i].e)
		ts[i].a, ts[i].isAtom = atomOf(ts[i].e)
	}
	return ts
}

// impliesTerms says whether the last term of o implies the last term of n:
// proven[i][j] is o[i] => n[j], filled in post-order so that every cell it reads
// is already filled. It is the recursion of the rules above, each pair once. An
// empty side (past maxTerms) fills no cell and proves nothing.
func impliesTerms(o, n []term) bool {
	root := false
	proven := make([][]bool, len(o))
	for i := range o {
		proven[i] = make([]bool, len(n))
		for j := range n {
			proven[i][j] = impliesCell(o, n, proven, i, j)
			root = proven[i][j] // the last cell filled is the whole of o => the whole of n
		}
	}
	return root
}

func impliesCell(o, n []term, proven [][]bool, i, j int) bool {
	a, b := o[i], n[j]
	if a.text == b.text {
		return true
	}
	switch b.op {
	case token.LOR:
		if proven[i][b.l] || proven[i][b.r] {
			return true
		}
	case token.LAND:
		if proven[i][b.l] && proven[i][b.r] {
			return true
		}
	}
	switch a.op {
	case token.LAND:
		return proven[a.l][j] || proven[a.r][j]
	case token.LOR:
		return proven[a.l][j] && proven[a.r][j]
	}
	// An atom's operand is never empty, so an operand equal to a.a's makes b an
	// atom too: one check refuses a non-atom on either side.
	if !a.isAtom || a.a.x != b.a.x {
		return false
	}
	return a.a.within(b.a)
}

// atom is `x op c` read as a set of reals: the interval from lo to hi, each end
// absent (infinite) or present, open or closed; or, when ne, every real but lo.
type atom struct {
	x              string
	lo, hi         int64
	loInf, hiInf   bool
	loOpen, hiOpen bool
	ne             bool
}

// atomOf reads a comparison of an identifier or selector chain with an integer
// literal, on either side.
func atomOf(e ast.Expr) (atom, bool) {
	switch b := e.(type) {
	case *ast.BinaryExpr:
		return comparisonAtom(b)
	}
	return atom{}, false
}

// comparisonAtom is atomOf for a binary expression. A type switch, not a type
// assertion under a guard: the guard's absence would be a nil dereference, which
// no test can tell from any other crash.
func comparisonAtom(b *ast.BinaryExpr) (atom, bool) {
	x, c, op := b.X, b.Y, b.Op
	k, isConst := intConst(c)
	if !isConst {
		k, isConst = intConst(x)
		if !isConst {
			return atom{}, false
		}
		x = c
		switch op { // c op x -> x op' c
		case token.LSS:
			op = token.GTR
		case token.LEQ:
			op = token.GEQ
		case token.GTR:
			op = token.LSS
		case token.GEQ:
			op = token.LEQ
		}
	}
	if !operand(x) {
		return atom{}, false
	}
	// Go converts k to the operand's type: past 2^24 a float32 (past 2^53 a
	// float64) rounds, and two literals become one bound (r <= 16777216 does not
	// imply r < 16777217 on a float32). Every integer of magnitude <= 2^24 is
	// exact in float32, float64 and every integer type that can hold it.
	if k > exactBound || k < -exactBound {
		return atom{}, false
	}
	a := atom{x: types.ExprString(x), lo: k, hi: k}
	switch op {
	case token.LSS:
		a.loInf, a.hiOpen = true, true
	case token.LEQ:
		a.loInf = true
	case token.GTR:
		a.hiInf, a.loOpen = true, true
	case token.GEQ:
		a.hiInf = true
	case token.EQL:
		a.lo, a.hi = k, k
	case token.NEQ:
		a.lo, a.hi, a.ne = k, k, true
	default:
		return atom{}, false
	}
	return a, true
}

// exactBound is the largest magnitude every Go numeric type able to hold an
// integer constant represents exactly (float32's 24-bit significand).
const exactBound = 1 << 24

func operand(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		return operand(x.X)
	}
	return false
}

func intConst(e ast.Expr) (int64, bool) {
	e = ast.Unparen(e)
	neg := false
	if u, ok := e.(*ast.UnaryExpr); ok && (u.Op == token.SUB || u.Op == token.ADD) {
		neg, e = u.Op == token.SUB, ast.Unparen(u.X)
	}
	// A type switch, not an assertion under a guard: a missing check then yields a
	// wrong answer, not a nil dereference. ParseInt (base 0) accepts exactly Go's
	// integer literals: a float, imaginary, rune or string literal fails it, and so
	// does an integer past int64, which exactBound would refuse anyway.
	switch l := e.(type) {
	case *ast.BasicLit:
		if v, err := strconv.ParseInt(l.Value, 0, 64); err == nil {
			if neg {
				v = -v
			}
			return v, true
		}
	}
	return 0, false
}

// within says whether every real of a is in b. An interval atom is never empty
// and never the whole line, so `!= k` is within nothing but `!= k`.
func (a atom) within(b atom) bool {
	switch {
	case !a.ne && !b.ne:
		lowOK := b.loInf || (!a.loInf && (a.lo > b.lo || (a.lo == b.lo && (a.loOpen || !b.loOpen))))
		highOK := b.hiInf || (!a.hiInf && (a.hi < b.hi || (a.hi == b.hi && (a.hiOpen || !b.hiOpen))))
		return lowOK && highOK
	case !a.ne && b.ne: // b.lo lies outside a
		k := b.lo
		below := !a.hiInf && (a.hi < k || (a.hi == k && a.hiOpen))
		above := !a.loInf && (a.lo > k || (a.lo == k && a.loOpen))
		return below || above
	case a.ne && !b.ne:
		return false
	}
	return a.lo == b.lo
}
