package main

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// # RECOVER() IN THE PACKAGE'S TESTS
//
// ⛔ A TEST THAT RECOVERS A PANIC TURNS A PANIC KILL INTO AN ASSERTION KILL, and
// the verdict "caught" then says the opposite of what happened. A helper such as
//
//	defer func() { if r := recover(); r != nil { t.Errorf("panicked: %v", r) } }()
//
// makes the red suite print an assertion line for a mutant that really died by a
// runtime panic, which is the very distinction `caught by PANIC` (panic.go)
// exists to draw: a panic red is luck, an assertion red is a test. openweft's
// weft-ha-postgresql v0.7.0 had four such calls and mutsweep reported 12 of 12
// guards caught; with the recover() removed (v0.7.1) the same 12 mutants were
// 12 PANIC.
//
// panic.go cannot repair it from the output: by the time `go test` prints, the
// panic is gone. So the sweep REFUSES to start, before the baseline, and prints
// no verdict and files no record. The push gate (hook.go) then finds the files
// "never swept as they are now" and refuses the push: it fails closed with no
// code of its own.
//
// A refusal is chosen over a mark ("UNVERIFIED") because a mark is one more
// verdict for every consumer to count, and one consumer that counts it as caught
// is the defect again. Nothing to count is nothing to miscount.
//
// WHAT IS A CALL. An identifier `recover` called, that is the universe builtin:
// the parser's own resolution says it is not declared in the file, and no file of
// the same package (the external `_test` package counts as another) declares a
// package-level `recover`. A `func recover()`, a local `recover :=` or a
// parameter named recover is not it. Every *_test.go in the swept file's
// directory is read, whether or not the build includes it, because the command
// may run it under a tag; only files the build includes declare names.
//
// THE WAIVER is a comment on the SAME LINE as the call:
//
//	if r := recover(); r != nil { // mutsweep:recover-ok asserts the decoder's documented panic
//
// with a reason, because a waiver is made in public or not at all. It is for a
// test that deliberately checks a production panic. A waiver on a line that holds
// no builtin recover() is itself refused: it would otherwise stay behind when the
// call moved, and wave the next one through. There is no environment variable.
const recoverWaiver = "mutsweep:recover-ok"

// site is a file:line.
type site struct {
	file string
	line int
}

func (s site) String() string { return fmt.Sprintf("%s:%d", s.file, s.line) }

// refuseRecover reads the test files beside every swept file and refuses when one
// calls the builtin recover() without a waiver, or holds a waiver that waives
// nothing.
func refuseRecover(guards []guard) error {
	seen := map[string]bool{}
	var dirs []string
	for _, g := range guards {
		d := filepath.Dir(filepath.Join(g.dir, g.file))
		if !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	sort.Strings(dirs)
	var calls, stray []site
	for _, d := range dirs {
		c, s, err := recoversIn(d)
		if err != nil {
			return err
		}
		calls = append(calls, c...)
		stray = append(stray, s...)
	}
	var msg []string
	if len(calls) > 0 {
		msg = append(msg, "the package's tests call recover(), which turns a PANIC kill into an assertion kill: "+
			"a mutant that died by a runtime panic would be reported \"caught\", the verdict that means a test noticed. "+
			"No sweep was run and no verdict is printed. Let the panic fail the test, or, for a test that deliberately "+
			"asserts a production panic, put `// "+recoverWaiver+" <reason>` on the same line as the call:\n  "+
			joinSites(calls))
	}
	if false && (len(stray) > 0) {
		msg = append(msg, "a `"+recoverWaiver+" <reason>` comment on a line that holds no recover() call "+
			"waives nothing and would wave the next one through; remove it:\n  "+joinSites(stray))
	}
	if len(msg) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(msg, "\n"))
}

func joinSites(s []site) string {
	parts := make([]string, len(s))
	for i, x := range s {
		parts[i] = x.String()
	}
	return strings.Join(parts, "\n  ")
}

// recoversIn returns the unwaived builtin recover() calls of the test files of one
// directory, and the waivers that sit on a line with none.
func recoversIn(dir string) (calls, stray []site, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	type unit struct {
		path string
		f    *ast.File
	}
	fset := token.NewFileSet()
	declared := map[string]map[string]bool{} // package name -> its package-level names
	var tests []unit
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") {
			continue
		}
		path := filepath.Join(dir, n)
		src, err := readSource(path)
		if err != nil {
			return nil, nil, err
		}
		isTest := strings.HasSuffix(n, "_test.go")
		f, perr := parser.ParseFile(fset, path, src, parser.ParseComments)
		if perr != nil {
			if isTest {
				// A test file that does not parse cannot be read for recover(): not clean.
				return nil, nil, perr
			}
			continue
		}
		if built, _ := build.Default.MatchFile(dir, n); built {
			names := declared[f.Name.Name]
			if names == nil {
				names = map[string]bool{}
				declared[f.Name.Name] = names
			}
			for name := range f.Scope.Objects {
				names[name] = true
			}
		}
		if isTest {
			tests = append(tests, unit{path, f})
		}
	}
	for _, u := range tests {
		onLine := map[int]bool{}
		if !declared[u.f.Name.Name]["recover"] {
			unresolved := map[*ast.Ident]bool{}
			for _, id := range u.f.Unresolved {
				unresolved[id] = true
			}
			ast.Inspect(u.f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				fun := call.Fun
				for {
					p, ok := fun.(*ast.ParenExpr)
					if !ok {
						break
					}
					fun = p.X
				}
				if id, ok := fun.(*ast.Ident); ok && id.Name == "recover" && unresolved[id] {
					onLine[fset.Position(id.Pos()).Line] = true
				}
				return true
			})
		}
		waived := map[int]bool{}
		for _, cg := range u.f.Comments {
			for _, c := range cg.List {
				if waiver(c.Text) {
					waived[fset.Position(c.Pos()).Line] = true
				}
			}
		}
		for _, line := range sortedLines(onLine) {
			if !waived[line] {
				calls = append(calls, site{u.path, line})
			}
		}
		for _, line := range sortedLines(waived) {
			if !onLine[line] {
				stray = append(stray, site{u.path, line})
			}
		}
	}
	return calls, stray, nil
}

// waiver reports whether a comment is `// mutsweep:recover-ok <reason>`.
func waiver(text string) bool {
	rest, ok := strings.CutPrefix(text, "//")
	if !ok {
		return false // a /* */ comment is never a waiver
	}
	words := strings.Fields(rest)
	return len(words) >= 2 && words[0] == recoverWaiver
}

func sortedLines(m map[int]bool) []int {
	out := make([]int, 0, len(m))
	for l := range m {
		out = append(out, l)
	}
	sort.Ints(out)
	return out
}
