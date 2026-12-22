package main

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
