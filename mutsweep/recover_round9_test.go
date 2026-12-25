package main

// Round 9: the fixes of the two round-3 reviews of #62 (review62r3opus_test.go,
// sec62r3_test.go), each side of each new refusal.

import (
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// The go command's lexer, not strings.Fields: a parenthesis is a token with or
// without a space, a string keeps its spaces and its slashes.
func TestR9ModLines(t *testing.T) {
	got, ok := modLines("a(b)[c]{d},e \"x y\" `//z`//c\n\t\r\nq")
	want := [][]string{{"a", "(", "b", ")", "[", "c", "]", "{", "d", "}", ",", "e", `"x y"`, "`//z`"}, nil, {"q"}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("modLines = %q, %v; want %q", got, ok, want)
	}
}

func TestR9ModulePath(t *testing.T) {
	for _, tt := range []struct {
		name, body, want string
	}{
		{"block opened without a space, holding a module line", "exclude(\n\tmodule v1.0.0\n)\n\nmodule example.com/m\n", "example.com/m"},
		{"module block opened without a space", "module(\n\tm\n)\n", "m"},
		{"empty block without spaces", "require()\nmodule m\n", "m"},
		{"empty block", "require ( )\nmodule m\n", "m"},
		{"block of two words", "require foo (\n\tx\n)\nmodule m\n", "m"},
		{"comment against the path", "module m//c\n", "m"},
		{"tab and carriage return", "module\tm\r\n", "m"},
		{"brackets and commas", "retract [v1.0.0, v1.1.0]\nmodule m\n", "m"},
		{"a space in a string", "module \"a b\"\n", "a b"},
		{"a comment mark in a string", "module \"a//b\"\n", "a//b"},
		{"no final newline", "module m", "m"},
		{"an empty module block after the directive", "module m\nmodule (\n)\n", "m"},
		{"directive after a closed block", "require (\n\ta v1\n)\nmodule m\n", "m"},

		{"two directives", "module m\nmodule n\n", ""},
		{"block then line", "module (\n\tm\n)\nmodule n\n", ""},
		{"line then block", "module m\nmodule (\n\tn\n)\n", ""},
		{"block comment", "/* c */\nmodule m\n", ""},
		{"block comment inside a word", "module m/*x\n", ""},
		{"another block left open", "module m\nrequire (\n\ta v1\n", ""},
		{"closing parenthesis alone", "module m\n)\n", ""},
		{"opening parenthesis alone", "(\nmodule m\n)\n", ""},
		{"an empty block of nothing", "( )\nmodule m\n", ""},
		{"parentheses inside a line", "module m\nrequire ( x )\n", ""},
		{"parenthesis inside a block", "module m\nrequire (\n\ta ( b\n)\n", ""},
		{"closing parenthesis inside a block line", "module m\nrequire (\n\ta )\n)\n", ""},
		{"block closed with more", "module m\nrequire (\n) x\n", ""},
		{"empty module block on one line", "module ( )\n", ""},
		{"module block of two words", "module x (\n\tm\n)\n", ""},
		{"string left open", "module \"m\n", ""},
		{"raw string over two lines", "module `m\nx`\n", ""},
		{"string left open at the end", "module \"m", ""},
		{"backslash in a string", "module \"a\\\"b\"\n", ""},
		{"a space the lexer does not know", "module m\n\vgo 1.2\n", ""},
		{"no-break space", "module m n\n", ""},
		{"control character", "module m\x00\n", ""},
		{"invalid UTF-8", "module m\xff\n", ""},
		{"replacement character", "module m�\n", ""},
		{"words after an empty block", "module m\nrequire ( ) x\n", ""},
		{"two opening parentheses", "module m\nrequire ( (\n)\n", ""},
		{"two closing parentheses", "module m\nrequire ) )\n", ""},
		{"closed then opened", "module m\nrequire ) (\n)\n", ""},
		{"three parentheses", "module m\nrequire ( x ( )\n", ""},
		{"opened in the middle of a line", "module m\nrequire ( x\n)\n", ""},
	} {
		got, ok := modulePath(tt.body)
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("%s: modulePath(%q) = %q, %v; want %q", tt.name, tt.body, got, ok, tt.want)
		}
	}
}

// The names the go command never builds, and the platforms a hand-kept table
// had missed: go/build is asked.
func TestR9UnconditionalAsksGoBuild(t *testing.T) {
	for name, want := range map[string]bool{
		"x.go": true, "x_test.go": true, "x_helper_test.go": true, "sparc.go": true,
		"_x.go": false, ".x.go": false, "_x_test.go": false,
		"x_sparc.go": false, "x_armbe.go": false, "x_mips64p32.go": false, "x_linux.go": false,
		"x_linux_test.go": false, "x_plan9_arm.go": false,
	} {
		src := "package x\n"
		f, err := parser.ParseFile(token.NewFileSet(), name, src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		if got := unconditional(name, f, []byte(src)); got != want {
			t.Errorf("unconditional(%s) = %v, want %v", name, got, want)
		}
	}
}

// modulePath relies on it: a go.mod that modLines refuses yields NO lines, even
// when a readable module directive came before the part that is refused.
func TestR9ARefusedGoModHasNoLinesAndNoModule(t *testing.T) {
	for _, body := range []string{
		"module a.b/c\n/* x */\n",
		"module a.b/c\nrequire \"open\n",
		"module a.b/c\nrequire \"a\\\"b\"\n",
		"module a.b/c\n\x00\n",
		"module a.b/c\n\v\n",
		"module a.b/c\nrequire \"open",
		"module a.b/c\nrequire `open",
		"module a.b/c\nrequire `two\nlines`\n",
		"module a.b/c\nrequire a\vb\n",
		"module a.b/c\nrequire a\fb\n",
		"module a.b/c\nrequire a b\n",
		"module a.b/c\nrequire a　b\n",
		"module a.b/c\nrequire a\xffb\n",
	} {
		if lines, ok := modLines(body); ok || lines != nil {
			t.Errorf("modLines(%q) = %q, %v; want no lines, refused", body, lines, ok)
		}
		if mod, ok := modulePath(body); ok || mod != "" {
			t.Errorf("modulePath(%q) = %q, %v; want none", body, mod, ok)
		}
	}
}

// What modLines accepts, token by token: a string that ends on its line (the
// empty one too, whose end is the very next byte), at the end of the file as
// well, and a word that runs to a space, a bracket or a comment.
func TestR9AModLinesTokens(t *testing.T) {
	for body, want := range map[string][][]string{
		"a \"\" b\n":         {{"a", `""`, "b"}, nil},
		"a `` b":             {{"a", "``", "b"}},
		"a \"b c\"":          {{"a", `"b c"`}},
		"a\tb\r\nc(d)e,f//g": {{"a", "b"}, {"c", "(", "d", ")", "e", ",", "f"}},
		"éé x":               {{"éé", "x"}},
	} {
		lines, ok := modLines(body)
		if !ok || !reflect.DeepEqual(lines, want) {
			t.Errorf("modLines(%q) = %q, %v; want %q", body, lines, ok, want)
		}
	}
}

// A go that answers `go env GOTOOLCHAIN` and nothing else: the flags cannot be
// read, and the command is refused for that and not read as one with no flags.
func TestR9AGoThatDoesNotAnswerGOFLAGS(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in go is a shell script")
	}
	run := moduleDir(t)
	dir := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1 $2\" = \"env GOTOOLCHAIN\" ]; then echo local; exit 0; fi\nexit 3\n"
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	why, inScope := readCommand([]string{"go", "test", "./..."}, run)
	if !strings.HasPrefix(why, "`go env GOFLAGS` failed (exit status 3)") || inScope != nil {
		t.Errorf("got %q (scope set: %v)", why, inScope != nil)
	}
}

// A build line that the platform go/build is asked about SATISFIES is still a
// condition: `!windows` holds for a system that does not exist, so go/build
// alone would call the file part of every build. Both spellings, and only
// before the package clause.
func TestR9ABuildLineThatHoldsIsStillACondition(t *testing.T) {
	for src, want := range map[string]bool{
		"//go:build !windows\n\npackage x\n":            false,
		"// +build !windows\n\npackage x\n":             false,
		"//+build !windows\n\npackage x\n":              false,
		"// a note\n\npackage x\n":                      true,
		"package x\n\n//go:build !windows\nvar V int\n": true,
		"package x\n\n// +build !windows\nvar V int\n":  true,
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		if got := unconditional("x.go", f, []byte(src)); got != want {
			t.Errorf("unconditional(%q) = %v, want %v", src, got, want)
		}
	}
}

// A type declared in a file a build may leave out makes no field, whichever way
// the file is left out; the same declaration in a file every build includes does.
func TestR9FieldOnlyFromFilesEveryBuildIncludes(t *testing.T) {
	const decl = "package x\n\ntype tb struct{ FailNow func() }\n"
	base := map[string]string{
		"go.mod": sec62Mod,
		"x.go":   r3Panics,
		"x_test.go": "package x\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n" +
			"\tvar x tb\n\tdefer x.FailNow()\n\tF()\n}\n",
	}
	got, err := sec62Sites(t, diskSource, sec62Tree(t, r3Copy(base, map[string]string{"a_test.go": decl})), ".")
	if err != nil || len(got) != 0 {
		t.Errorf("a field declared in a file every build includes: sites %v, err %v; want none", got, err)
	}
	for _, name := range []string{"a_plan9_test.go", "a_sparc_test.go"} {
		got, err := sec62Sites(t, diskSource, sec62Tree(t, r3Copy(base, map[string]string{name: decl})), ".")
		if err != nil {
			continue // a refusal answers too
		}
		wantSites(t, "declared in "+name, got, []string{"x_test.go:7"})
	}
}

// The commit holds nothing below a link, a submodule or a file: the push scan
// says so instead of reading "no file there".
func TestR9GitSourceRefusesToReadThroughWhatIsNotADirectory(t *testing.T) {
	root := sec62Tree(t, map[string]string{
		"go.mod":         sec62Mod,
		"x.go":           r3Panics,
		"real/h/help.go": r3Run,
	})
	if err := os.Symlink(filepath.Join("real", "h"), filepath.Join(root, "help")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if err := os.Symlink("real", filepath.Join(root, "deep")); err != nil {
		t.Fatal(err)
	}
	sec62Commit(t, root)
	src := gitSource(root)
	at := func(elem ...string) string { return filepath.Join(append([]string{root}, elem...)...) }

	for _, tt := range []struct {
		what, dir, culprit, mode string
	}{
		{"a link", at("help"), at("help"), "120000"},
		{"below a link", at("deep", "h"), at("deep"), "120000"},
		{"a file", at("x.go"), at("x.go"), "100644"},
	} {
		es, err := src.list(tt.dir)
		if err == nil || !strings.Contains(err.Error(), tt.culprit+" is not a directory in the commit (mode "+tt.mode+")") ||
			!strings.Contains(err.Error(), "does not answer for "+tt.dir) {
			t.Errorf("list of %s: %v, err %v; want a refusal naming %s and %s", tt.what, es, err, tt.culprit, tt.dir)
		}
	}
	if _, err := src.read(at("help", "go.mod")); err == nil || !strings.Contains(err.Error(), "is not a directory in the commit") {
		t.Errorf("read below a link: err %v, want a refusal", err)
	}
	if _, _, err := moduleOf(src, at("deep", "h")); err == nil {
		t.Errorf("moduleOf below a link: no error")
	}

	// The controls: a real directory lists, a real file reads, an absent one is absent.
	if es, err := src.list(at("real", "h")); err != nil || len(es) != 1 || es[0].name != "help.go" {
		t.Errorf("list of a real directory: %v, %v", es, err)
	}
	if es, err := src.list(root); err != nil || len(es) != 1 {
		t.Errorf("list of the root: %v, %v", es, err)
	}
	if body, err := src.read(at("go.mod")); err != nil || string(body) != sec62Mod {
		t.Errorf("read of go.mod: %q, %v", body, err)
	}
	if _, err := src.read(at("absent", "go.mod")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("read below an absent directory: %v, want fs.ErrNotExist", err)
	}
	// Above the root the commit has no answer (it read as absent until the
	// fourth security round).
	if _, err := src.read(filepath.Join(filepath.Dir(root), "go.mod")); err == nil || errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), "is outside the repository at") {
		t.Errorf("read above the root: %v, want a refusal", err)
	}
}

// r9Path makes the PATH the directory of the real go, then dirs.
func r9Path(t *testing.T, dirs ...string) {
	t.Helper()
	real, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", strings.Join(append([]string{filepath.Dir(real)}, dirs...), string(os.PathListSeparator)))
}

// r9Dir is a new directory holding empty files of these names.
func r9Dir(t *testing.T, names ...string) string {
	t.Helper()
	d := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(d, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func TestR9ToolchainRefusal(t *testing.T) {
	run := moduleDir(t)
	with := func(kv ...string) []string { return append(os.Environ(), kv...) }

	t.Run("nothing to select", func(t *testing.T) {
		r9Path(t, filepath.Join(run, "absent"), r9Dir(t), r9Dir(t, "go", "gofmt", "go2", "xgo1.5", "go-1"), "also-absent")
		if why := toolchainRefusal("go", run, with("GOTOOLCHAIN=path")); why != "" {
			t.Errorf("refused: %s", why)
		}
	})
	for _, name := range []string{"go1.5", "GO1.5", "x-go1.5", "go1"} {
		t.Run(name, func(t *testing.T) {
			d := r9Dir(t, "a", name, "z")
			r9Path(t, r9Dir(t, "gofmt"), d)
			want := filepath.Join(d, name) + " is on the PATH and GOTOOLCHAIN is path:"
			if why := toolchainRefusal("go", run, with("GOTOOLCHAIN=path")); !strings.HasPrefix(why, want) {
				t.Errorf("got %q, want it to start with %q", why, want)
			}
			if why := toolchainRefusal("go", run, with("GOTOOLCHAIN=local")); why != "" {
				t.Errorf("GOTOOLCHAIN=local selects nothing, yet: %s", why)
			}
		})
	}
	t.Run("a relative PATH element is read from where the command runs", func(t *testing.T) {
		if err := os.Mkdir(filepath.Join(run, "rel"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(run, "rel", "go1.5"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		r9Path(t, "rel")
		want := filepath.Join(run, "rel", "go1.5") + " is on the PATH"
		if why := toolchainRefusal("go", run, with("GOTOOLCHAIN=path")); !strings.HasPrefix(why, want) {
			t.Errorf("got %q, want it to start with %q", why, want)
		}
	})
	t.Run("a PATH element that cannot be listed", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("the error of listing a file is another one there")
		}
		file := filepath.Join(r9Dir(t, "f"), "f")
		r9Path(t, file)
		why := toolchainRefusal("go", run, with("GOTOOLCHAIN=path"))
		if !strings.HasPrefix(why, "the PATH directory "+file+" cannot be listed (") || !strings.Contains(why, "with GOTOOLCHAIN=path ") {
			t.Errorf("got %q", why)
		}
	})
	t.Run("a go that does not answer", func(t *testing.T) {
		why := toolchainRefusal(filepath.Join(run, "no-such-go"), run, with())
		if !strings.HasPrefix(why, "`go env GOTOOLCHAIN` failed (") {
			t.Errorf("got %q", why)
		}
	})
}

// The whole command: the refusal comes before any question a selected file
// could answer, and GOTOOLCHAIN=local on the same PATH is read as before.
func TestR9CommandWithAToolchainFileOnThePath(t *testing.T) {
	run := moduleDir(t)
	r9Path(t, r9Dir(t, "go1.99.9"))
	// The ambient setting is the test's own: CI runs with GOTOOLCHAIN=local,
	// under which nothing is selected and nothing is to refuse.
	t.Setenv("GOTOOLCHAIN", "auto")
	if why := buildRefusal([]string{"go", "test", "./..."}, run); !strings.Contains(why, "go1.99.9 is on the PATH") {
		t.Errorf("ambient setting auto: %q", why)
	}
	if why := buildRefusal([]string{"env", "GOTOOLCHAIN=local", "go", "test", "./..."}, run); why != "" {
		t.Errorf("GOTOOLCHAIN=local: refused: %s", why)
	}
	t.Setenv("GOTOOLCHAIN", "local")
	if why := buildRefusal([]string{"go", "test", "./..."}, run); why != "" {
		t.Errorf("ambient setting local: refused: %s", why)
	}
	if why := buildRefusal([]string{"env", "GOTOOLCHAIN=auto", "go", "test", "./..."}, run); !strings.Contains(why, "go1.99.9 is on the PATH") {
		t.Errorf("GOTOOLCHAIN=auto over an ambient local: %q", why)
	}
}

func TestR9GoExeIsTheBareNameOnWindowsOnly(t *testing.T) {
	was := goos
	t.Cleanup(func() { goos = was })
	for system, want := range map[string]bool{"windows": true, "linux": false, "darwin": false} {
		goos = system
		if got := isProgram("go.exe", "go"); got != want {
			t.Errorf("on %s: isProgram(go.exe, go) = %v, want %v", system, got, want)
		}
		if !isProgram("go", "go") {
			t.Errorf("on %s: the bare name go is refused", system)
		}
	}
}
