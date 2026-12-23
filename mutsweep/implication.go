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
//   - identical text;
//   - the same operand (an identifier or a selector chain) compared to integer
//     constants, by inclusion of the integer sets: n < 0 => n < 1, a < 0 => a <= 0,
//     x == 3 => x >= 0, x == 3 => x != 4;
//   - `NEW = A || B`: OLD => A or OLD => B; `NEW = A && B`: both;
//     `OLD = A && B`: A => NEW or B => NEW; `OLD = A || B`: both.
//
// Anything else (calls, other operands, floats, an overflowing bound) is changed.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"math"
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
	return impliesExpr(o, n, 0)
}

func unparen(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}

func impliesExpr(o, n ast.Expr, depth int) bool {
	if depth > 32 {
		return false
	}
	o, n = unparen(o), unparen(n)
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
	oa, ok := atomOf(o)
	if !ok {
		return false
	}
	na, ok := atomOf(n)
	if !ok || oa.x != na.x {
		return false
	}
	return oa.within(na)
}

// atom is `x op c` read as a set of integers: the interval [lo, hi], or, when ne,
// every integer but lo.
type atom struct {
	x      string
	lo, hi int64
	ne     bool
}

// atomOf reads a comparison of an identifier or selector chain with an integer
// literal, on either side.
func atomOf(e ast.Expr) (atom, bool) {
	b, ok := e.(*ast.BinaryExpr)
	if !ok {
		return atom{}, false
	}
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
	a := atom{x: types.ExprString(x), lo: math.MinInt64, hi: math.MaxInt64}
	switch op {
	case token.LSS:
		if k == math.MinInt64 {
			return atom{}, false
		}
		a.hi = k - 1
	case token.LEQ:
		a.hi = k
	case token.GTR:
		if k == math.MaxInt64 {
			return atom{}, false
		}
		a.lo = k + 1
	case token.GEQ:
		a.lo = k
	case token.EQL:
		a.lo, a.hi = k, k
	case token.NEQ:
		a.lo, a.hi, a.ne = k, k, true
	default:
		return atom{}, false
	}
	return a, true
}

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
	e = unparen(e)
	neg := false
	if u, ok := e.(*ast.UnaryExpr); ok && (u.Op == token.SUB || u.Op == token.ADD) {
		neg, e = u.Op == token.SUB, unparen(u.X)
	}
	l, ok := e.(*ast.BasicLit)
	if !ok || l.Kind != token.INT {
		return 0, false
	}
	v, err := strconv.ParseInt(l.Value, 0, 64)
	if err != nil {
		return 0, false
	}
	if neg {
		v = -v
	}
	return v, true
}

// within says whether every integer of a is in b.
func (a atom) within(b atom) bool {
	switch {
	case !a.ne && !b.ne:
		return b.lo <= a.lo && a.hi <= b.hi
	case !a.ne && b.ne:
		return b.lo < a.lo || b.lo > a.hi
	case a.ne && !b.ne:
		return b.lo == math.MinInt64 && b.hi == math.MaxInt64
	}
	return a.lo == b.lo
}
