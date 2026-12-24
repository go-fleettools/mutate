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
	return impliesExpr(o, n, 0)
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

func impliesExpr(o, n ast.Expr, depth int) bool {
	if depth > 32 {
		return false
	}
	o, n = ast.Unparen(o), ast.Unparen(n)
	if types.ExprString(o) == types.ExprString(n) {
		return true
	}
	if b, ok := n.(*ast.BinaryExpr); ok && (b.Op == token.LOR || b.Op == token.LAND) {
		l, r := impliesExpr(o, b.X, depth+1), impliesExpr(o, b.Y, depth+1)
		if b.Op == token.LOR {
			if l || r {
				return true
			}
		} else if l && r {
			return true
		}
	}
	if b, ok := o.(*ast.BinaryExpr); ok && (b.Op == token.LOR || b.Op == token.LAND) {
		l, r := impliesExpr(b.X, n, depth+1), impliesExpr(b.Y, n, depth+1)
		if b.Op == token.LAND {
			return l || r
		}
		return l && r
	}
	oa, oOK := atomOf(o)
	na, nOK := atomOf(n)
	if !oOK || !nOK || oa.x != na.x {
		return false
	}
	return oa.within(na)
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
	// Accept, rather than refuse, so that a missing check yields a wrong answer
	// (no constant is ever read) and not a nil dereference.
	if l, ok := e.(*ast.BasicLit); ok && l.Kind == token.INT {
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
