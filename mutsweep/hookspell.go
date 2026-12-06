package main

// WHETHER A WORD SPELLS THE PUSH PROGRAM, AS THE SHELL DECODES IT
//
// The invariant of hookwrap.go asks one question of every word of a command:
// could the shell make `gitpush` out of what THIS WORD WRITES? The raw text
// cannot answer it (`$'\x67itpush'`, `git$'p'ush`, a backslash-newline inside
// the name, `git${nope}push` all run gitpush and none holds the token), so the
// answer is computed on the parsed word:
//
//   - quotes, backslashes, line continuations and `$'…'` are decoded (zshmisc(1),
//     QUOTING: "`\' followed by a newline is ignored", `$'…'` "is processed the
//     same way as the string arguments of the print builtin"; bash(1), QUOTING:
//     the pair "is removed from the input stream", `$'…'` follows ANSI C);
//   - a part the reader cannot evaluate (a parameter, a command or arithmetic
//     substitution, a process substitution) is a GAP: it may expand to nothing
//     or to anything (zshexpn(1), PARAMETER EXPANSION: "null words are elided
//     from unquoted parameters' expansions"; bash(1), Word Splitting: "unquoted
//     implicit null arguments … are removed"), so the pieces around it are read
//     both glued and apart, and the words a parameter expansion carries
//     (`${x:-p}`) are pieces too;
//   - a brace expression is expanded (hookbrace.go), and a word with more forms
//     than the reader follows spells the name;
//   - what the shell leaves quoted is read AGAIN as its next reader may decode
//     it (a shell behind a runner, printf, echo -e, and `$'…'` itself): quotes
//     dropped, escapes decoded both ways (`\0NNN` of four digits and of three),
//     `$…` a gap, braces and globs live, repeated until nothing changes; text
//     still changing after maxLoosen readings spells the name;
//   - a glob (zshexpn(1), FILENAME GENERATION: `*`, `?`, `[…]`) spells the name
//     when its last path component matches it and writes at least one character
//     of it; a glob that writes none (`*`, `bin/*`) takes its names from a
//     directory, which is not text (the stated limit of hookwrap.go). The
//     operators `^`, `~` and `#` "require EXTENDED_GLOB to be set" (same
//     section) and are read as plain characters; zsh's `(a|b)` and `<1-9>` do
//     not parse here, and what does not parse is refused.
//
// The answer only WIDENS: a word that spells the name is still allowed where
// the reader knows it to be data (hookinert.go). It is never used to allow.

import (
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"mvdan.cc/sh/v3/syntax"
)

// Stand-ins, inside a flattened word, for a gap and for the characters that a
// quote or a backslash keeps from being a brace or a glob operator. The first
// four are those of hookbrace.go, so that expandBraces reads the same text.
const (
	gapByte   = "\x00"
	firstFree = 0x09 // a control byte under it, in the text itself, is read as a space
)

var (
	quotedMeta = strings.NewReplacer("{", "\x01", "}", "\x02", ",", "\x03", ".", "\x04", "*", "\x05", "?", "\x06", "[", "\x07", `\`, "\x08")
	plainMeta  = strings.NewReplacer("\x01", "{", "\x02", "}", "\x03", ",", "\x04", ".", "\x05", "*", "\x06", "?", "\x07", "[", "\x08", `\`)
	globQuoted = strings.NewReplacer("\x01", "{", "\x02", "}", "\x03", ",", "\x04", ".", "\x05", `\*`, "\x06", `\?`, "\x07", `\[`, "\x08", `\\`, gapByte, "*")
)

// flat is a word being flattened: its decoded text, gaps and stand-ins in.
type flat struct {
	b    strings.Builder
	data bool // a here-document body: no brace, no glob, every character plain
}

// put writes decoded text; quoted text takes no part in braces or globs.
func (f *flat) put(s string, quoted bool) {
	for i := 0; i < len(s); i++ {
		c := s[i : i+1]
		if s[i] < firstFree {
			c = " "
		}
		if quoted || f.data {
			c = quotedMeta.Replace(c)
		}
		f.b.WriteString(c)
	}
}

// lit writes an unquoted literal: a backslash-newline is removed, any other
// backslash quotes the character after it.
func (f *flat) lit(s string) {
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			f.put(s[i:i+1], false)
			continue
		}
		i++
		if s[i] != '\n' {
			f.put(s[i:i+1], true)
		}
	}
}

// word flattens a word. nested is true for a word carried by a parameter
// expansion of the word being read: its own expansions are gaps and no more.
func (f *flat) word(w *syntax.Word, nested bool) {
	if w == nil {
		return
	}
	for _, p := range w.Parts {
		switch x := p.(type) {
		case *syntax.Lit:
			if f.data {
				f.put(x.Value, true)
				continue
			}
			f.lit(x.Value)
		case *syntax.SglQuoted:
			// the escapes of `$'…'` are left in: every reading of them is tried
			// by loosen, the shell's being one
			f.put(x.Value, true)
		case *syntax.DblQuoted:
			for _, q := range x.Parts {
				if l, isLit := q.(*syntax.Lit); isLit {
					f.put(unescape(l.Value, "$`\"\\"), true)
					continue
				}
				f.gap(q, nested)
			}
		default:
			f.gap(p, nested)
		}
	}
}

// gap writes a part the reader cannot evaluate, and after it the words a
// parameter expansion carries: `git${x:-p}ush` writes every letter of the name.
func (f *flat) gap(p syntax.WordPart, nested bool) {
	f.b.WriteString(gapByte)
	if g, isGlob := p.(*syntax.ExtGlob); isGlob {
		f.put(g.Pattern.Value, true)
		f.b.WriteString(gapByte)
	}
	pe, ok := p.(*syntax.ParamExp)
	if !ok || nested {
		return
	}
	var carried []*syntax.Word
	if pe.Exp != nil {
		carried = append(carried, pe.Exp.Word)
	}
	if pe.Repl != nil {
		carried = append(carried, pe.Repl.Orig, pe.Repl.With)
	}
	for _, w := range carried {
		f.word(w, true)
		f.b.WriteString(gapByte)
	}
}

// spellsWord reports whether a word spells gitpush: see the top of this file.
// data is true for a here-document body.
func spellsWord(w *syntax.Word, data bool) bool {
	// Nearly every word of every command is one literal with nothing to decode:
	// every reading below is then the text itself, and the hook runs before
	// every command of the machine.
	if w != nil && len(w.Parts) == 1 {
		if l, isLit := w.Parts[0].(*syntax.Lit); isLit && !strings.ContainsAny(l.Value, decodable) {
			return hasToken(l.Value, "gitpush")
		}
	}
	f := flat{data: data}
	f.word(w, false)
	if reads(f.b.String()) {
		return true
	}
	// What the shell leaves quoted may be decoded AGAIN by what receives it (a
	// shell given the word behind a runner, printf, echo -e, the `$'…'` kept
	// above): each reading of the escapes, repeated until nothing changes.
	for _, zero4 := range []bool{false, true} {
		t := plainMeta.Replace(f.b.String())
		for pass := 0; ; pass++ {
			// read with the quoted braces and globs live again: the second
			// reader expands them
			if pass == maxLoosen || reads(t) {
				return true // spelled, or encoded deeper than the reader follows
			}
			next := loosen(t, zero4)
			if next == t {
				break
			}
			t = next
		}
	}
	return false
}

// decodable holds every character that some reading of a literal treats as
// more than itself: a quote or an escape, an expansion, a brace, a glob, and
// the control bytes that are stand-ins here.
const decodable = "\\'\"$`{}*?[\x00\x01\x02\x03\x04\x05\x06\x07\x08"

// maxLoosen bounds the decodings of one word: text still changing after them
// spells the name.
const maxLoosen = 8

// reads reports whether a flattened text spells gitpush: as written, as a glob,
// or as one of the words its braces expand into (more of them than the reader
// follows spell it).
func reads(text string) bool {
	forms := []string{text}
	if strings.Contains(text, "{") {
		var known bool
		if forms, known = expandBraces(text, 0); !known {
			return true
		}
	}
	return slices.ContainsFunc(forms, func(form string) bool {
		// a quoted text holds several words for its next reader: each may be a glob
		return spelled(strings.Split(form, gapByte)) || slices.ContainsFunc(strings.FieldsFunc(form, betweenWords), globSpells)
	})
}

// betweenWords reports a character that ends a word for a shell.
func betweenWords(r rune) bool { return strings.ContainsRune(" \t\n;|&()<>", r) }

// loosen decodes a text once, as any reader of escapes might: quotes are
// dropped; a backslash-newline is removed; `\xHH`, `\uHHHH`, `\UHHHHHHHH` and
// octal `\NNN` are the character they name (`\0NNN` when zero4: zshbuiltins(1),
// echo, reads the digits after the zero, where bash(1), QUOTING, reads "one to
// three digits" in all); any other backslash is dropped; `$name`,
// `${…}`, `$(…)` and a backquote are gaps, and inside the brackets everything
// that is not a name character is one too (`git${x:-p}ush`).
func loosen(s string, zero4 bool) string {
	if !strings.ContainsAny(s, "\\'\"$`") {
		return s
	}
	var b strings.Builder
	closer, open := byte(0), 0 // inside ${…} or $(…)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\'' || c == '"':
		case c == '`':
			b.WriteString(gapByte)
		case c == '$':
			b.WriteString(gapByte)
			if i+1 == len(s) {
				break
			}
			switch n := s[i+1]; {
			case closer == 0 && (n == '{' || n == '('):
				closer, open = "})"[strings.IndexByte("{(", n)], 1
				i++
			case isNameChar(n):
				for i+1 < len(s) && isNameChar(s[i+1]) {
					i++
				}
			case strings.IndexByte("*@#?-!", n) >= 0:
				i++
			}
		case c == '\\' && i+1 < len(s) && s[i+1] == '\n':
			i++
		case c == '\\' && i+1 < len(s):
			r, size := escaped(s[i+1:], zero4)
			i += size
			if r < firstFree {
				r = ' '
			}
			b.WriteRune(r)
		case closer != 0 && !isNameChar(c):
			switch c {
			case closer:
				open--
			case "{("[strings.IndexByte("})", closer)]:
				open++
			}
			if open == 0 {
				closer = 0
			}
			b.WriteString(gapByte)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func isNameChar(b byte) bool { return isWordChar(b) && b != '.' && b != '-' }

// escaped reads what follows a backslash: the character it stands for and the
// bytes it takes.
func escaped(s string, zero4 bool) (rune, int) {
	digits := func(from, most int, base uint32) (rune, int) {
		v, n := uint32(0), from
		for ; n < len(s) && n < from+most; n++ {
			d := strings.IndexByte("0123456789abcdef", s[n]|0x20)
			if s[n] >= '0' && s[n] <= '9' {
				d = int(s[n] - '0')
			}
			if d < 0 || uint32(d) >= base {
				break
			}
			v = v*base + uint32(d)
		}
		return rune(v), n
	}
	switch c := s[0]; {
	case c == 'x' || c == 'u' || c == 'U':
		most := map[byte]int{'x': 2, 'u': 4, 'U': 8}[c]
		if r, n := digits(1, most, 16); n > 1 {
			return r, n
		}
	case c == '0' && zero4:
		return digits(0, 4, 8)
	case c >= '0' && c <= '7':
		return digits(0, 3, 8)
	}
	return rune(s[0]), 1
}

// spelled reports whether pieces of text, read in order, each one glued to the
// next, apart from it, or left out, hold the token gitpush: the end of a piece,
// then whole pieces, then the start of one. A piece boundary is a token boundary,
// since what stands there may be a `/`.
func spelled(pieces []string) bool {
	const tok = "gitpush"
	var have [len(tok)]bool // have[k]: the first k letters end an earlier piece
	for _, raw := range pieces {
		c := asciiFold(plainMeta.Replace(raw))
		if hasToken(c, tok) {
			return true
		}
		next := have
		for k := 1; k < len(tok); k++ {
			rest := tok[k:]
			switch {
			case !have[k]:
			case len(c) >= len(rest):
				if strings.EqualFold(c[:len(rest)], rest) && (len(c) == len(rest) || !isWordChar(c[len(rest)])) {
					return true
				}
			case c != "" && strings.EqualFold(c, rest[:len(c)]):
				next[k+len(c)] = true
			}
		}
		for m := 1; m < len(tok) && m <= len(c); m++ {
			if strings.EqualFold(c[len(c)-m:], tok[:m]) && (m == len(c) || !isWordChar(c[len(c)-m-1])) {
				next[m] = true
			}
		}
		have = next
	}
	return false
}

// globSpells reports a glob whose last path component matches gitpush and
// writes at least one character of it. A gap is `*`.
func globSpells(form string) bool {
	if !strings.ContainsAny(form, "*?[") {
		return false
	}
	pat := strings.ToLower(asciiFold(globQuoted.Replace(form)))
	pat = widenPattern(strings.TrimPrefix(pat[strings.LastIndexByte(pat, '/')+1:], "="))
	return strings.Trim(pat, "*?") != "" && patternMatches(pat)
}

// patternMatches reports whether a pattern widenPattern has read matches the
// name of the push program.
func patternMatches(pat string) bool {
	for _, name := range []string{"gitpush", "gitpush.exe"} {
		if m, err := filepath.Match(pat, name); err == nil && m {
			return true
		}
	}
	return false
}

// widenPattern rewrites one path component of a shell pattern into a pattern
// filepath.Match reads the way the shell does, and that matches AT LEAST what
// the shell's matches. zshexpn(1), FILENAME GENERATION, Glob Operators, has
// forms filepath.Match reads otherwise or not at all: `[!…]` and `[^…]`
// negate, `[[:alpha:]]` is a class, `]` may stand first in the brackets, and
// under EXTENDED_GLOB `x#` repeats, `^x` negates and `x~y` excludes. None of
// it is re-implemented: what is not a letter, a digit, `*`, `?`, a backslash
// pair or brackets around letters and digits alone is replaced by `*` as far
// as its reach can go, so a pattern the reader is not sure of can spell the
// name.
//
//   - brackets holding anything else: `*` from the `[` to the LAST `]` of the
//     component, wherever the shell ends them; with no `]` the text is left
//     for filepath.Match to refuse, as the shell does;
//   - `#`: `*` for everything before it, which it may repeat;
//   - `^`: `*` for everything after it;
//   - `~` past the first character: the exclusion is dropped.
func widenPattern(pat string) string {
	var b strings.Builder
	for i := 0; i < len(pat); i++ {
		switch c := pat[i]; {
		case c == '\\' && i+1 < len(pat):
			b.WriteString(pat[i : i+2])
			i++
		case c == '#':
			b.Reset()
			b.WriteByte('*')
		case c == '^':
			b.WriteByte('*')
			return b.String()
		case c == '~' && i > 0:
			return b.String()
		case c == '[':
			last := strings.LastIndexByte(pat, ']')
			if last < i {
				b.WriteString(pat[i:])
				return b.String()
			}
			end := i + strings.IndexByte(pat[i:], ']')
			if end > i+1 && !strings.ContainsFunc(pat[i+1:end], notLetterOrDigit) {
				b.WriteString(pat[i : end+1])
				i = end
			} else {
				b.WriteByte('*')
				i = last
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// notLetterOrDigit reports a character that is not an ASCII letter or digit.
func notLetterOrDigit(r rune) bool {
	return (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z')
}

// asciiFold replaces every character that Unicode simple case folding makes
// equal to an ASCII one by that one, in whichever case the fold reaches first:
// U+017F LATIN SMALL LETTER LONG S becomes `S` and U+212A KELVIN SIGN `K`. A
// case-insensitive volume (APFS by default) resolves `gitpuſh` to gitpush, so
// a name is compared after this, and without regard to case.
func asciiFold(s string) string {
	return strings.Map(func(r rune) rune {
		if r < utf8.RuneSelf {
			return r
		}
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			if f < utf8.RuneSelf {
				return f
			}
		}
		return r
	}, s)
}

// spelledAt lists, in order, the offsets of the words of a script that spell
// gitpush.
func spelledAt(f *syntax.File) []int {
	var at []int
	data := map[*syntax.Word]bool{}
	syntax.Walk(f, func(n syntax.Node) bool {
		switch x := n.(type) {
		case *syntax.Redirect:
			if x.Hdoc != nil {
				data[x.Hdoc] = true
			}
		case *syntax.Word:
			if spellsWord(x, data[x]) {
				at = append(at, int(x.Pos().Offset()))
			}
		}
		return true
	})
	slices.Sort(at)
	return at
}

// spells reports whether a word under a node spells gitpush.
func (s *cmdReader) spells(n syntax.Node) bool {
	from, to := int(n.Pos().Offset()), int(n.End().Offset())
	i, _ := slices.BinarySearch(s.spelled, from)
	return i < len(s.spelled) && s.spelled[i] < to
}

// names reports whether a node names gitpush: in its text as written, or in a
// word as the shell decodes it.
func (s *cmdReader) names(n syntax.Node) bool {
	return mentions(s.text(n)) || s.spells(n)
}
