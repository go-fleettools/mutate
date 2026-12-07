package main

// Brace expansion of a COMMAND WORD, read as zsh and Bash do (zsh manual,
// Expansion, "Brace Expansion"): `foo{xx,yy}bar` is `fooxxbar fooyybar`, nested
// and left to right; `{n1..n2[..step]}` counts, padded with zeroes when an end
// starts with one; `{c1..c2}` runs over characters; a quoted or backslashed
// `{`, `}`, `,` or `..` takes no part; a brace expression of none of those forms
// is left unchanged (BRACE_CCL is off by default).
//
// `gitp{ush,} x` runs `gitpush gitp x`, so the word is expanded and judged: any
// expansion whose base is `gitpush` is a push the reader refuses (the name is
// then to be written plainly). RULE: a command word holding more than maxBrace
// expansions is unreadable and refused, since it could form the name; nobody
// writes such a command word by hand.

import (
	"fmt"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// maxBrace bounds the words one brace expression may expand into.
const maxBrace = 64

// protected stand-ins for a `{`, `}`, `,` and `.` that take no part in an expansion.
var (
	protect   = strings.NewReplacer("{", "\x01", "}", "\x02", ",", "\x03", ".", "\x04")
	unprotect = strings.NewReplacer("\x01", "{", "\x02", "}", "\x03", ",", "\x04", ".")
)

// braceForms expands the brace expressions of a word made only of literals and
// quotes. known is false when the expansion passes maxBrace words; a word with
// no brace, or with a variable or substitution in it, answers (nil, true): the
// caller already treats it as a word it cannot read.
func braceForms(w *syntax.Word) (forms []string, known bool) {
	var b strings.Builder
	hasBrace := false
	for _, p := range w.Parts {
		switch x := p.(type) {
		case *syntax.Lit:
			hasBrace = hasBrace || strings.Contains(x.Value, "{")
			b.WriteString(protectLit(x.Value))
		case *syntax.SglQuoted:
			v := x.Value
			if x.Dollar {
				d, ok := ansiC(v)
				if !ok {
					return nil, true
				}
				v = d
			}
			b.WriteString(protect.Replace(v))
		case *syntax.DblQuoted:
			for _, q := range x.Parts {
				if l, ok := q.(*syntax.Lit); ok {
					b.WriteString(protect.Replace(unescape(l.Value, "$`\"\\")))
					continue
				}
				return nil, true // a variable or substitution: the caller reads it as unreadable
			}
		default:
			return nil, true
		}
	}
	if !hasBrace {
		return nil, true
	}
	out, ok := expandBraces(b.String(), 0)
	if !ok {
		return nil, false
	}
	for i := range out {
		out[i] = unprotect.Replace(out[i])
	}
	return out, true
}

// protectLit protects the character a backslash escapes.
func protectLit(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			b.WriteString(protect.Replace(s[i : i+1]))
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// expandBraces expands the first brace expression of s at or after from, then
// the rest; ok is false when more than maxBrace words come out.
func expandBraces(s string, from int) ([]string, bool) {
	for i := from; i < len(s); i++ {
		if s[i] != '{' {
			continue
		}
		j, parts := braceBody(s, i)
		if j < 0 {
			break // no closing brace: the rest stays as written
		}
		var alts []string
		switch {
		case len(parts) > 1:
			alts = parts
		case len(parts) == 1:
			seq, ok, fit := sequence(parts[0])
			if ok && !fit {
				return nil, false
			}
			alts = seq
		}
		if alts == nil { // not a form: this brace stays, look further
			return expandBraces(s, i+1)
		}
		var out []string
		for _, a := range alts {
			sub, ok := expandBraces(s[:i]+a+s[j+1:], i)
			if !ok {
				return nil, false
			}
			out = append(out, sub...)
			if len(out) > maxBrace {
				return nil, false
			}
		}
		return out, true
	}
	return []string{s}, true
}

// braceBody finds the `}` closing the `{` at i and splits the inside at its
// top-level commas; end is -1 when none closes it.
func braceBody(s string, i int) (end int, parts []string) {
	depth, start := 0, i+1
	for k := i; k < len(s); k++ {
		switch s[k] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return k, append(parts, s[start:k])
			}
		case ',':
			if depth == 1 {
				parts = append(parts, s[start:k])
				start = k + 1
			}
		}
	}
	return -1, nil
}

// sequence expands `n1..n2[..step]` or `c1..c2`. ok is false when the text is no
// such form; fit is false when it holds more than maxBrace words.
func sequence(t string) (words []string, ok, fit bool) {
	f := strings.Split(t, "..")
	if len(f) > 3 {
		return nil, false, true
	}
	given := len(f)
	for len(f) < 3 {
		f = append(f, "") // a missing end is no number and no character: no form
	}
	step := 1
	if given == 3 {
		n, err := strconv.Atoi(f[2])
		if err != nil || n == 0 {
			return nil, false, true
		}
		step = max(n, -n)
	}
	a, errA := strconv.Atoi(f[0])
	b, errB := strconv.Atoi(f[1])
	if errA == nil && errB == nil {
		span := max(a-b, b-a)/max(step, 1) + 1
		if span > maxBrace {
			return nil, true, false
		}
		width := 0
		if padded(f[0]) || padded(f[1]) {
			width = max(len(f[0]), len(f[1]))
		}
		dir := 1
		if b < a {
			dir = -1
		}
		for k := 0; k < span; k++ {
			words = append(words, fmt.Sprintf("%0*d", width, a+dir*step*k))
		}
		return words, true, true
	}
	ra, rb := []rune(f[0]), []rune(f[1])
	if len(ra) == 1 && len(rb) == 1 && ra[0] >= 0x20 && ra[0] < 0x80 && rb[0] >= 0x20 && rb[0] < 0x80 {
		dir := 1
		if rb[0] < ra[0] {
			dir = -1
		}
		span := int(max(ra[0]-rb[0], rb[0]-ra[0]))/max(step, 1) + 1
		if span > maxBrace {
			return nil, true, false
		}
		for k := 0; k < span; k++ {
			words = append(words, string(ra[0]+rune(dir*step*k)))
		}
		return words, true, true
	}
	return nil, false, true
}

// padded reports a number written with a leading zero.
func padded(n string) bool {
	n = strings.TrimPrefix(n, "-")
	return len(n) > 1 && n[0] == '0'
}
