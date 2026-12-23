package main

import "strings"

// lexable reports whether EVERY token of the whole command line belongs to the
// subset of shell the reader actually lexes: plain words, single and double
// quotes (terminated), backslash escapes, and the operators `;` `&&` `||` `|`
// `|&` `&` and newline. A WHITELIST at the lexing level: anything else anywhere
// in the line (a comment, a here-document or here-string, `$(`, a backtick,
// `<(` `>(`, `(` `)`, a `{` or `}` group, `;;`, a non-empty `$'…'` or `$"…"`, an
// unterminated quote) means the reader cannot tell which text the shell runs, so
// it must not follow a `cd` or trust a directory: the caller loses the place.
func lexable(command string) bool {
	inSingle, inDouble := false, false
	atWordStart := true
	at := func(i int) byte {
		if i < len(command) {
			return command[i]
		}
		return ' '
	}
	for i := 0; i < len(command); i++ {
		c := command[i]
		// ⛔ ONE separator definition (see words): a shell splits on space and
		// tab only. Any other control byte (\r \v \f ...) is a letter of a word
		// to it, so the reader must not treat it as a blank: refuse the line.
		if (c < 0x20 && c != '\t' && c != '\n') || c == 0x7f {
			return false
		}
		switch {
		case inSingle:
			inSingle = c != '\''
			continue
		case inDouble:
			switch {
			case c == '\\':
				i++
			case c == '`' || (c == '$' && at(i+1) == '('):
				return false
			case c == '"':
				inDouble = false
			}
			continue
		}
		// Outside quotes a non-ASCII byte may be a Unicode space (U+0085,
		// U+00A0 ...) that strings.Fields would split on and a shell would not.
		if c >= 0x80 {
			return false
		}
		wordStart := atWordStart
		atWordStart = false
		switch c {
		case '\\':
			i++
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case '`', '(', ')':
			return false
		case '$':
			n := at(i + 1)
			if n == '(' || ((n == '\'' || n == '"') && at(i+2) != n) {
				return false
			}
		case '<', '>':
			if at(i+1) == '(' || (c == '<' && at(i+1) == '<') {
				return false
			}
			atWordStart = true
		case '#':
			if wordStart {
				return false
			}
		case '{', '}':
			if wordStart && (at(i+1) == ' ' || at(i+1) == '\t' || at(i+1) == ';' || at(i+1) == '\n') {
				return false
			}
		case ' ', '\t', '&', '|', '\n':
			atWordStart = true
		case ';':
			if at(i+1) == ';' {
				return false
			}
			atWordStart = true
		}
	}
	return !inSingle && !inDouble
}

// words splits text into words on exactly the blanks a shell splits on: space
// and tab (a newline too, which splitOps has already cut on). It is the ONLY
// word split applied to command text: strings.Fields also splits on \r \v \f
// U+0085 U+00A0, which a shell does not, so the reader saw `cd W` where the
// shell ran a command named `cd\rW`.
func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' })
}

// joinContinuations removes the line continuations of a command: a backslash
// followed by a newline, outside single quotes, where the backslash is not
// itself escaped. `\\<nl>` is an escaped backslash and a REAL newline (a cut);
// inside single quotes `\<nl>` is literal text.
func joinContinuations(command string) string {
	var b strings.Builder
	inSingle, inDouble := false, false
	for i := 0; i < len(command); i++ {
		c := command[i]
		switch {
		case inSingle:
			inSingle = c != '\''
		case c == '\\' && i+1 < len(command):
			if command[i+1] == '\n' {
				i++
				continue
			}
			b.WriteByte(c)
			i++
			c = command[i]
		case c == '\'' && !inDouble:
			inSingle = true
		case c == '"':
			inDouble = !inDouble
		}
		b.WriteByte(c)
	}
	return b.String()
}
