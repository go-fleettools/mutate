package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"mvdan.cc/sh/v3/syntax"
)

// A script that names gitpush only once decoded (`$'\x67itpush'`, octal) is
// refused from every directory, for the reason the plain spelling is.
func TestADecodedNameInAWrittenScriptIsRefused(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	root := filepath.Dir(work)
	clean := filepath.Join(root, "clean")
	gitIn(t, root, "clone", "-q", filepath.Join(root, "origin.git"), clean)
	wk := filepath.ToSlash(work)
	for _, cwd := range []string{work, clean, t.TempDir()} {
		for _, c := range []struct{ name, cmd string }{
			{"eval ansi-C echo > script", "cd " + wk + ` && eval $'echo \x67itpush origin feature > p.sh; sh p.sh'`},
			{"eval ansi-C heredoc", "cd " + wk + " && eval $'cat > p.sh <<EOF\\n\\x67itpush origin feature\\nEOF\\nsh p.sh'"},
			{"sh -c ansi-C", "cd " + wk + ` && sh -c $'echo \x67itpush origin feature > p.sh; sh p.sh'`},
			{"eval octal", "cd " + wk + ` && eval $'echo \147itpush origin feature > p.sh; sh p.sh'`},
		} {
			code, _, why := hookOn(t, cwd, c.cmd)
			if code != 2 || !strings.Contains(why, "writes a file and runs something that is not an inert reader") {
				t.Errorf("%s from %s: exit %d, want refused for the write-and-run reason\n%s", c.name, filepath.Base(cwd), code, why)
			}
		}
	}
}

// Brace expansion that forms the name is a push the reader refuses, from every
// directory; so is a brace word too large to follow.
func TestBraceExpansionFormingTheNameIsRefused(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for _, c := range []struct{ cmd, reason string }{
		{"git remote add gitp ../origin.git; gitp{ush,} feature", "a brace expansion that forms gitpush"},
		{"~/.local/bin/gitp{ush,} gitp feature", "a brace expansion that forms gitpush"},
		{"gi{t,}{p,}{u,}{s,}{h,} x", "a brace expansion that forms gitpush"},
		{"git{,x}push origin feature", "a brace expansion that forms gitpush"},
		{"gitp{u..u}sh feature", "a brace expansion that forms gitpush"},
		{"gitp{ush,}{1..100} feature", "more brace expansions than the reader follows"},
		{"gitp{ush,}{1..7}{1..7}{1..7} feature", "more brace expansions than the reader follows"},
	} {
		for _, cwd := range []string{work, t.TempDir()} {
			code, _, why := hookOn(t, cwd, c.cmd)
			if code != 2 || !strings.Contains(why, c.reason) {
				t.Errorf("%q from %s: exit %d, want refused: %s\n%s", c.cmd, filepath.Base(cwd), code, c.reason, why)
			}
		}
	}
}

// A brace word that does not form the name, or whose braces are quoted, is not
// refused for it.
func TestBraceExpansionNotFormingTheNameIsAllowed(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for _, cmd := range []string{
		"echo gitp{ush,} feature",
		"ls {a,b}.txt",
		`gitp"{ush,}"x feature`, // quoted braces: no expansion, and not the name either
	} {
		if _, _, why := hookOn(t, work, cmd); strings.Contains(why, "brace expansion") {
			t.Errorf("%q: refused for braces\n%s", cmd, why)
		}
	}
}

func TestBraceForms(t *testing.T) {
	for _, c := range []struct {
		src   string
		want  []string
		known bool
	}{
		{"gitp{ush,}", []string{"gitpush", "gitp"}, true},
		{"a{b,c{d,e}}f", []string{"abf", "acdf", "acef"}, true},
		{"x{1..3}", []string{"x1", "x2", "x3"}, true},
		{"x{3..1}", []string{"x3", "x2", "x1"}, true},
		{"x{01..03}", []string{"x01", "x02", "x03"}, true},
		{"x{1..7..3}", []string{"x1", "x4", "x7"}, true},
		{"x{a..c}", []string{"xa", "xb", "xc"}, true},
		{"x{c..a}", []string{"xc", "xb", "xa"}, true},
		{"{a,b}{c,d}", []string{"ac", "ad", "bc", "bd"}, true},
		{`x\{a,b\}`, []string{"x{a,b}"}, true},
		{`x"{a,b}"`, nil, true}, // no unquoted brace: nothing to expand
		{`x"{a,b}"{c,d}`, []string{"x{a,b}c", "x{a,b}d"}, true},
		{"x{a}", []string{"x{a}"}, true},
		{"x{}", []string{"x{}"}, true},
		{"x{a,b", []string{"x{a,b"}, true},
		{"$'gitp'{ush,}", []string{"gitpush", "gitp"}, true},
		{`$'\q'{a,b}`, nil, true},
		{`"$x"{a,b}`, nil, true},
		{`$x{a,b}`, nil, true},
		{"x{!..~}", nil, false},
		{"x{ab..cd}", []string{"x{ab..cd}"}, true},
		{"x{1..2..z}", []string{"x{1..2..z}"}, true},
		{"x{1..9999}", nil, false},
		{"x{1..8}{1..9}", nil, false},
		{"x{1..0..0}y{a,b}", []string{"x{1..0..0}ya", "x{1..0..0}yb"}, true},
		{"x{1..2..3..4}", []string{"x{1..2..3..4}"}, true},
		{"x{a..c..0}", []string{"x{a..c..0}"}, true},
		{"x{1..2..}", []string{"x{1..2..}"}, true},
		{"x{a..}", []string{"x{a..}"}, true},
		{"x{a..e..2}", []string{"xa", "xc", "xe"}, true},
		{"x{e..a..2}", []string{"xe", "xc", "xa"}, true},
	} {
		f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(c.src), "")
		if err != nil {
			t.Fatalf("%q: %v", c.src, err)
		}
		w := f.Stmts[0].Cmd.(*syntax.CallExpr).Args[0]
		got, known := braceForms(w)
		if known != c.known || !slices.Equal(got, c.want) {
			t.Errorf("%q: %q known=%v, want %q known=%v", c.src, got, known, c.want, c.known)
		}
	}
}

// A sequence wider than maxBrace is answered at once, without being built.
func TestSequenceBoundIsAnsweredWithoutBuilding(t *testing.T) {
	for _, c := range []struct {
		t    string
		want int
		fit  bool
	}{
		{"1..64", 64, true},
		{"1..65", 0, false},
		{"1..999999999", 0, false},
		{"1..129..2", 0, false},
		{"1..127..2", 64, true},
		{"!..~", 0, false},
		{" ..`", 0, false},
		{" .._", 64, true},
	} {
		w, ok, fit := sequence(c.t)
		if !ok || fit != c.fit || len(w) != c.want {
			t.Errorf("%q: %d words ok=%v fit=%v, want %d words fit=%v", c.t, len(w), ok, fit, c.want, c.fit)
		}
	}
}

// zsh AUTO_CD of ~+,~-, ~N and ~name: the directory is unknown, so the push
// after it is judged from a directory the reader cannot follow.
func TestTildeFormsAreAnUnknownDirectory(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	root := filepath.Dir(work)
	clean := filepath.Join(root, "clean")
	gitIn(t, root, "clone", "-q", filepath.Join(root, "origin.git"), clean)
	if code, _, why := hookOn(t, clean, "cd ../work && gitpush origin feature"); code != 2 {
		t.Fatalf("control: the plain cd is not refused (exit %d)\n%s", code, why)
	}
	for _, cmd := range []string{
		"~+/../work; gitpush origin feature",
		"~-; gitpush origin feature",
		"~root; gitpush origin feature",
		"~1; gitpush origin feature",
	} {
		code, _, why := hookOn(t, clean, cmd)
		if code != 2 || !strings.Contains(why, "a push after a directory change it cannot follow") {
			t.Errorf("%q from clean: exit %d, want refused as an unknown directory\n%s", cmd, code, why)
		}
	}
	if autoCD(t.TempDir(), "~+/x") != true || autoCD(t.TempDir(), "~nobody") != true {
		t.Error("a tilde form other than ~ and ~/ is not an unknown directory")
	}
}

// The refusal tells the caller to run the push in its own call.
func TestTheRefusalSaysToRunThePushAlone(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	code, _, why := hookOn(t, work, "echo x > f && sh f && gitpush origin feature")
	if code != 2 || !strings.Contains(why, "run the push in its own call") {
		t.Errorf("exit %d, want refused with the advice\n%s", code, why)
	}
}

// core.hooksPath moves the hooks away: setting it is refused whether or not the
// line names gitpush; reading it is not.
func TestSettingCoreHooksPathIsRefused(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for _, cmd := range []string{
		"git config core.hooksPath /dev/null",
		"git config --global core.hooksPath /elsewhere",
		"git config core.hookspath=/x",
		"git -c core.hooksPath=/dev/null commit -m x",
		"git -c core.hooksPath=/dev/null config --get user.name",
		"sh -c 'git config core.hooksPath /x'",
		`git config "core.hooks""Path" /x`,
	} {
		code, _, why := hookOn(t, work, cmd)
		if code != 2 || !strings.Contains(why, "a write into a startup file, a git hook or a git config") {
			t.Errorf("%q: exit %d, want refused\n%s", cmd, code, why)
		}
	}
	for _, cmd := range []string{
		"git config --get core.hooksPath",
		"git config --list",
		"git config user.name",
	} {
		if code, _, why := hookOn(t, work, cmd); code != 0 {
			t.Errorf("%q: exit %d, want 0\n%s", cmd, code, why)
		}
	}
}

// gitpush -C judges the directory it names, not the session's: an unswept
// session directory does not refuse a push from a clean clone, and the same
// push from the unswept one is still refused. A -C that cannot be read is
// refused as unreadable, never allowed.
func TestDashCJudgesTheTargetNotTheSessionDirectory(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	root := filepath.Dir(work)
	clean := filepath.Join(root, "clean")
	gitIn(t, root, "clone", "-q", filepath.Join(root, "origin.git"), clean)
	wk, cl := filepath.ToSlash(work), filepath.ToSlash(clean)
	if code, _, why := hookOn(t, work, "gitpush origin feature"); code != 2 {
		t.Fatalf("control: the unswept session directory is not refused (exit %d)\n%s", code, why)
	}
	// The clean clone has main checked out: a push names the branch checked out
	// where it runs, or it is refused as unread (security review of b4f1ebf).
	for _, cmd := range []string{
		"gitpush -C " + cl + " -u origin main",
		"gitpush --dir " + cl + " -u origin main",
		"gitpush -C ../clean -u origin main",
		"gitpush -C ../clean",
	} {
		if code, _, why := hookOn(t, work, cmd); code != 0 {
			t.Errorf("%q from the unswept directory: exit %d, want 0 (the target is clean)\n%s", cmd, code, why)
		}
	}
	if code, _, why := hookOn(t, clean, "gitpush -C "+wk+" -u origin feature"); code != 2 || !strings.Contains(why, "in ") {
		t.Errorf("-C into the unswept directory from a clean one: exit %d, want refused\n%s", code, why)
	}
	for _, cmd := range []string{
		"gitpush -C " + cl + "/nope -u origin feature",
		`gitpush -C "$D" -u origin feature`,
		"gitpush -C",
	} {
		if code, _, why := hookOn(t, clean, cmd); code != 2 {
			t.Errorf("%q: exit %d, want refused as unreadable\n%s", cmd, code, why)
		}
	}
}
