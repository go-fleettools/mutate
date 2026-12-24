package main

import "testing"

// floorDirs names each directory once, in line order, however many floor
// pushes ran there and in whatever order they interleave.
func TestFloorDirsNamesEachDirectoryOnceInLineOrder(t *testing.T) {
	for _, c := range []struct {
		dirs []string
		want string
	}{
		{nil, ""},
		{[]string{"a"}, "a"},
		{[]string{"a", "a"}, "a"},
		{[]string{"a", "b"}, "a, b"},
		{[]string{"b", "a", "b", "a"}, "b, a"},
		{[]string{"a", "b", "c", "b"}, "a, b, c"},
	} {
		var floors []push
		for _, d := range c.dirs {
			floors = append(floors, push{dir: d})
		}
		if got := floorDirs(floors); got != c.want {
			t.Errorf("floorDirs(%q) = %q, want %q", c.dirs, got, c.want)
		}
	}
}

// Past the end of the line the shell sees the end of a word: the look-ahead
// of lexable reads a blank there, so an operator or a brace that ends the line
// is judged as if a blank followed it.
func TestLexableLooksPastTheEndOfTheLineAsABlank(t *testing.T) {
	for _, c := range []struct {
		line string
		want bool
	}{
		{"echo $", true},  // `$` then the end: a literal dollar, no `$(`
		{"echo >", true},  // a redirection with its target missing, no `>(`
		{"echo <", true},  // no `<<` and no `<(`
		{"echo a;", true}, // `;` then the end, not `;;`
		// A shell reads `{` and `}` as reserved words only where a command
		// starts, so `echo {` just prints a brace; lexable does not track the
		// command position and refuses any brace word, which only refuses more.
		{"echo {", false},
		{"echo }", false},
		{"echo $'", false},
		{`echo $"`, false},
		{"echo x{", true}, // not at a word start: a letter of the word
	} {
		if got := lexable(c.line); got != c.want {
			t.Errorf("lexable(%q) = %v, want %v", c.line, got, c.want)
		}
	}
}
