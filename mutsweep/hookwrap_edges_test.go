package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// A guard that only keeps the walker from crashing is asserted as an assertion:
// the call is made under a recover, so a deleted guard fails by what it says.
func TestTheWalkerNeverCrashesOnAnEmptyShape(t *testing.T) {
	for _, cmd := range []string{
		"> out",
		"FOO=1",
		"env",
		"command",
		"echo gitpush | { cat; }",
		"echo gitpush | FOO=1",
		`echo "a$X" gitpush`,
	} {
		func() {
			defer func() {
				if recover() != nil {
					t.Errorf("%q: the walker did not return an answer", cmd)
				}
			}()
			scanCommand(cmd, "/a")
		}()
	}
	for name, c := range map[string]struct {
		w     func() (string, bool)
		text  string
		whole bool
	}{
		"nil word":                       {func() (string, bool) { return wordText(nil) }, "", true},
		"double quote with an expansion": {func() (string, bool) { return wordText(firstWord(t, `"git$X" y`)) }, "git", false},
	} {
		func() {
			defer func() {
				if recover() != nil {
					t.Errorf("%s: no answer", name)
				}
			}()
			if text, whole := c.w(); text != c.text || whole != c.whole {
				t.Errorf("%s: %q %v, want %q %v", name, text, whole, c.text, c.whole)
			}
		}()
	}
	func() {
		defer func() { _ = recover() }() // the loop above already reports a crash
		if p, u := scanCommand("> out", "/a"); len(p) != 0 || len(u) != 0 {
			t.Errorf("a bare redirection: %+v %q", p, u)
		}
	}()
}

// A word without a backslash is returned as it is, with no copy: the hook reads
// every word of every command, and the budget of a 100 KB command is 20 ms.
func TestAWordWithoutABackslashIsNotCopied(t *testing.T) {
	if n := testing.AllocsPerRun(100, func() { _ = unescape("plain-word", "") }); n != 0 {
		t.Errorf("unescape of a plain word allocates %v times", n)
	}
	if got := unescape(`a\ b`, ""); got != "a b" {
		t.Errorf("unescape: %q", got)
	}
}

// A plain literal word holds no substitution, and is passed over without a walk
// of its tree: the same budget as above.
func TestAPlainWordIsNotWalked(t *testing.T) {
	s, c, w := &cmdReader{res: &scanResult{}}, &walkState{}, firstWord(t, "plain y")
	if n := testing.AllocsPerRun(100, func() { s.substs(w, c) }); n != 0 {
		t.Errorf("substs of a plain word allocates %v times", n)
	}
	s.substs(firstWord(t, `$(cd /x; gitpush y) z`), c)
	if len(s.res.pushes) != 1 {
		t.Errorf("a substitution was not walked: %+v", s.res.pushes)
	}
}

// git -C "" is the current directory: the hook still cannot say where the push
// goes. The work tree is one this test makes, because the suite also runs on a
// copy of the sources that has no repository around it (offload test).
func TestAnEmptyDirectoryIsNoWorkTree(t *testing.T) {
	if isWorkTree("") {
		t.Error("isWorkTree(\"\") is true")
	}
	root := t.TempDir()
	if isWorkTree(root) {
		t.Error("a directory outside any repository is a work tree")
	}
	work := filepath.Join(root, "work")
	gitIn(t, root, "init", "-b", "main", work)
	if !isWorkTree(work) {
		t.Error("isWorkTree is false inside a repository")
	}
	// asked from INSIDE a repository: git would answer for the current
	// directory, and a copy of the sources (no .git) cannot show it
	t.Chdir(work)
	if isWorkTree("") {
		t.Error("isWorkTree(\"\") is true inside a repository")
	}
}

// Nesting past the bound is refused at any depth, whatever the script names.
func TestNestingPastTheBoundNamesTheScript(t *testing.T) {
	deep := "sh -c '" + strings.Repeat("( ", maxDepth+2) + "gitpush x" + strings.Repeat(" )", maxDepth+2) + "'"
	if u := unreadPushes(deep); len(u) == 0 {
		t.Error("a push nested in sh -c past the bound was allowed")
	}
	quiet := "sh -c '" + strings.Repeat("( ", maxDepth+2) + "echo x" + strings.Repeat(" )", maxDepth+2) + "'"
	if u := unreadPushes(quiet); len(u) != 1 || !strings.Contains(u[0], "too deeply nested") {
		t.Errorf("a script too deep to read is refused without the name: %q", u)
	}
}

// The last corners of the walker: each case pins one decision, so a change of
// it fails here.
func TestWalkerCornersAreDecided(t *testing.T) {
	// `cd` alone goes home: the push is judged from a directory we do not know.
	p, u := scanCommand("cd; gitpush origin x", "/a")
	if len(u) == 0 && len(p) == 1 && p[0].dir == "/a" {
		t.Errorf("cd alone left the directory at /a: %+v", p)
	}

	// A pipe into a block or a bare assignment is no command that reads text.
	for _, cmd := range []string{
		"echo gitpush | { cat; }",
		"echo gitpush | FOO=1",
	} {
		if _, u := scanCommand(cmd, "/a"); len(u) != 0 {
			t.Errorf("%s: unread %q", cmd, u)
		}
	}
	// ...but a pipe into a shell, in a script naming gitpush, is refused.
	if u := unreadPushes("echo gitpush | sh"); len(u) == 0 {
		t.Error("a pipe into sh in a script naming gitpush was allowed")
	}

	// env -C with no directory, and the --chdir= spelling.
	// (a wrapper option it cannot read: refused when the line names gitpush)
	if p, u := scanCommand("env -C", "/a"); len(p) != 0 || len(u) != 0 {
		t.Errorf("env -C alone: %+v %q", p, u)
	}
	if p, u := scanCommand("env -C; echo gitpush", "/a"); len(p) != 0 || len(u) != 1 {
		t.Errorf("env -C beside a mention: %+v %q", p, u)
	}
	p, u = scanCommand("env --chdir=/b gitpush origin x", "/a")
	if len(u) != 0 || len(p) != 1 || p[0].dir != filepath.Clean("/b") {
		t.Errorf("env --chdir=/b: %+v %q", p, u)
	}

	// A multi-byte rune in $'…' is decoded as one character.
	got, whole := wordText(firstWord(t, `$'gitpushé' y`))
	if !whole || got != "gitpushé" {
		t.Errorf("ANSI-C multi-byte: %q whole=%v", got, whole)
	}
}

// A QUOTED pattern as the command word is a whole word to the reader, so the
// guard on the command word is the only one that reads it as a pattern. Most
// of these lines are refused further down too, with another reason, which is
// how a sweep left the guard standing: `'*' origin main` is refused by it
// ALONE, and the reason is asserted for the others.
func TestAQuotedPatternThatMatchesThePushProgramIsRefusedAsOne(t *testing.T) {
	for _, cmd := range []string{
		`'*' origin main`,
		`'g?tpush' origin main`,
		`"g*h" origin main`,
		`g\?tpush origin main`,
		`'[g]itpush' origin main`,
		`/usr/local/bin/'gitpus?' origin main`,
		`env 'g?tpush' origin main`,
		`command "gitpus[h]"`,
	} {
		u := unreadPushes(cmd)
		if len(u) != 1 || !strings.HasPrefix(u[0], "a glob that matches gitpush: ") {
			t.Errorf("%s: refusals = %q, want the glob refusal alone", cmd, u)
		}
	}
	// A pattern that does not match it, and a malformed one, are not refused here.
	for _, cmd := range []string{`'?' x`, `'[' -f x ']'`, `'g?t' status`, `'*.sh' x`} {
		for _, r := range unreadPushes(cmd) {
			if strings.HasPrefix(r, "a glob that matches gitpush") {
				t.Errorf("%s: refused as a glob that matches gitpush: %q", cmd, r)
			}
		}
	}
}
