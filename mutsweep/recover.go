package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// # THE INVARIANT (rounds 1-3 of the review of #62 each closed the shape that was
// named and the next found its neighbour, so the rules are stated as roots)
//
//  1. NOTHING EXEMPTS A SITE BY A FACT THIS PROCESS CANNOT SEE THE BUILD AGREE WITH.
//     A package-level `recover` never turns a call into a user function (the
//     waiver carries the rare legitimate case), and a helper is exempt only when
//     production code OUTSIDE its own declaration uses it and no test file does.
//  2. A DEFERRED CALL IS CLEAN ONLY IF ITS BODY, RESOLVED THROUGH THE FUNCTIONS OF
//     THE DIRECTORY, HOLDS NO FAIL-NOW OR EXIT CALL; a fail-now method value in a
//     test file is a site wherever it stands.
//  3. A COMMAND THIS TOOL CANNOT READ IS REFUSED: it must be `[env K=V...] go test`,
//     and the build flags are what `go env GOFLAGS` says under that environment.
//  4. EVERY READ OF THE SOURCE IS BOUNDED (regular file, size), go.mod included.
//
// What stays outside is a lint's limit, said in WHAT IS NOT SEEN below: a verdict
// that no test could have erased needs the mutant to leave a marker, which this
// tool does not instrument.
//
// # RECOVER() IN THE PACKAGE'S TESTS
//
// ⛔ A TEST THAT STOPS A PANIC TURNS A PANIC KILL INTO AN ASSERTION KILL, and the
// verdict "caught" then says the opposite of what happened. A helper such as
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
// no verdict and files no record. The push gate (hook.go) runs the same scan on
// the pushed tree, so an old record cannot vouch for tests that gained one.
//
// A refusal is chosen over a mark ("UNVERIFIED") because a mark is one more
// verdict for every consumer to count, and one consumer that counts it as caught
// is the defect again. Nothing to count is nothing to miscount.
//
// # WHAT IS SEEN
//
// Four things stop a panic, and each is one "site", read from the syntax:
//
//   - a call of the builtin recover(): an identifier `recover` that the parser
//     leaves unresolved. A package-level `recover` never exempts it: whether the
//     shadow holds depends on the build (tags, cgo, file names), which this scan
//     cannot read, so the waiver carries the rare legitimate case.
//   - testify's recovering assertions, by name (Panics, PanicsWithValue,
//     PanicsWithError, NotPanics and their f variants) as a call of any selector
//     or a bare call after a dot import, in a file that imports
//     github.com/stretchr/testify/...; and gomega's Panic and PanicWith, as
//     <import name>.Panic or after a dot import. A name match is not a type
//     check: a method of your own called NotPanics in a file that imports testify
//     is refused too.
//   - a deferred call whose body, followed through the directory's functions by
//     name, calls Fatal, Fatalf, Fatalln, FailNow, Skip, Skipf, SkipNow, Goexit or
//     os.Exit: runtime.Goexit stops a panicking goroutine's unwinding with no
//     recover() at all. The site is the defer line. A fail-now method value
//     (f := t.Fatal) in a test file is a site wherever it stands. A deferred
//     cleanup that fails now is refused too; waive it.
//
// WHERE. (1) Every *_test.go of the swept file's directory, whether or not the
// build includes it, because the command may run it under a tag. (2) Non-test
// files of that directory, for functions that no test file mentions and that
// non-test code mentions outside the function's own declaration (or that are
// exported): a production recover() stays allowed (a server that recovers a
// handler's panic); a helper any test mentions is a site. (3) Packages
// OF THE SAME MODULE that the directory's tests import and its non-test files do
// not (the transitive closure of the imports, minus the production closure and
// the package itself), read in every non-test file: a test-helper package.
//
// WHAT IS NOT SEEN, said plainly. A helper outside the module, a helper
// package that production also imports, a recovery reached through a function value or an interface, a
// testing library other than testify and gomega, a recover() in generated or
// cgo code, and a change made after the scan (the sweep runs `go test` later; the
// -overlay flag, which swaps files at that moment, is refused, in the command and
// in `go env GOFLAGS`; a command that is not `[env K=V...] go test` or `offload test
// ...` is refused because a wrapper may set flags this tool cannot read. For
// offload the remote GOFLAGS is pinned empty by the agent, see offloadRefusal). The scan reads the directory, at most maxGoFiles files of at most
// maxGoFileSize bytes each, and refuses a .go name that is not a regular file. The
// push gate judges only the files whose guards the push changed, so a push that
// changes only tests is not judged; and a record is keyed by the guarded file only
// (record.go), so deleting a test that held a guard does not invalidate it.
//
// THE WAIVER is a comment on the SAME LINE as the site:
//
//	if r := recover(); r != nil { // mutsweep:recover-ok asserts the decoder's documented panic
//
// with a reason, because a waiver is made in public or not at all. It is for a
// test that deliberately checks a production panic. A waiver on a line of a test
// file or helper package that holds no site is itself refused: it would
// otherwise stay behind when the call moved, and wave the next one through.
// Lines are physical (//line directives are ignored). There is no environment
// variable.
const recoverWaiver = "mutsweep:recover-ok"

// maxGoFiles and maxGoFileSize bound what the scan reads from one directory.
var (
	maxGoFiles    = 20000
	maxGoFileSize = int64(8 << 20)
)

// testifyPanics are the assertions of testify that recover, with their f variants
// and the same names as methods of its Assertions.
var testifyPanics = map[string]bool{
	"Panics": true, "Panicsf": true, "PanicsWithValue": true, "PanicsWithValuef": true,
	"PanicsWithError": true, "PanicsWithErrorf": true, "NotPanics": true, "NotPanicsf": true,
}

var gomegaPanics = map[string]bool{"Panic": true, "PanicWith": true}

// goexiters stop the goroutine that calls them, and so the unwinding of a panic.
var goexiters = map[string]bool{
	"Exit": true, "Fatalln": true, "Fatal": true, "Fatalf": true, "FailNow": true, "Skip": true, "Skipf": true, "SkipNow": true, "Goexit": true,
}

// site is a file:line.
type site struct {
	file string
	line int
}

func (s site) String() string { return fmt.Sprintf("%s:%d", s.file, s.line) }

// goEntry is a .go name of a directory.
type goEntry struct {
	name    string
	regular bool
	dir     bool
	size    int64
}

// scanSource is where the scan reads from: the disk, or the commit a push sends.
type scanSource struct {
	list func(dir string) ([]goEntry, error)
	read func(path string) ([]byte, error)
}

var diskSource = scanSource{
	list: func(dir string) ([]goEntry, error) {
		des, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		var out []goEntry
		for _, de := range des {
			if !strings.HasSuffix(de.Name(), ".go") {
				continue
			}
			e := goEntry{name: de.Name()}
			// Stat, not the listing's type: a symlink to a file is read, and a
			// FIFO or a dangling link is refused by loadDir, never opened.
			if st, err := os.Stat(filepath.Join(dir, e.name)); err == nil {
				e.regular, e.dir, e.size = st.Mode().IsRegular(), st.IsDir(), st.Size()
			}
			out = append(out, e)
		}
		return out, nil
	},
	read: boundedRead,
}

// boundedRead opens only a regular file of at most maxGoFileSize bytes: a FIFO
// named go.mod would otherwise block the scan for ever.
func boundedRead(p string) ([]byte, error) {
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file: the recover() scan will not open it", p)
	}
	if st.Size() > maxGoFileSize {
		return nil, fmt.Errorf("%s: %d bytes, more than the %d the recover() scan reads", p, st.Size(), maxGoFileSize)
	}
	return readSource(p)
}

// refuseRecover reads the swept files' directories on disk and refuses when a site
// of the kinds above stands without a waiver, or a waiver waives nothing.
func refuseRecover(guards []guard) error { return refuseRecoverFrom(diskSource, guards) }

func refuseRecoverFrom(src scanSource, guards []guard) error {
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
		c, s, err := recoversFrom(src, d)
		if err != nil {
			return err
		}
		calls = append(calls, c...)
		stray = append(stray, s...)
	}
	var msg []string
	if len(calls) > 0 {
		msg = append(msg, "the package's tests stop a panic (recover(), testify or gomega Panics/NotPanics/Panic, "+
			"or Fatal/Skip/Goexit in a deferred call, here or in a test-helper package of the module), which turns a "+
			"PANIC kill into an assertion kill: a mutant that died by a runtime panic would be reported \"caught\", "+
			"the verdict that means a test noticed. No sweep was run and no verdict is printed. Let the panic fail "+
			"the test, or, for a test that deliberately asserts a production panic, put `// "+recoverWaiver+
			" <reason>` on the same line as the call:\n  "+joinSites(calls))
	}
	if len(stray) > 0 {
		msg = append(msg, "a `"+recoverWaiver+" <reason>` comment on a line that holds no such call "+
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

// srcFile is one parsed .go file.
type srcFile struct {
	path   string
	f      *ast.File
	isTest bool
}

// loadDir parses the .go files of a directory. A name that is not a regular
// file, a file over the size bound or a directory over the count bound is an
// error: the scan is not clean when it could not read. A test file that does not
// parse is one too; a non-test file that does not parse is skipped.
func loadDir(fset *token.FileSet, src scanSource, dir string) ([]srcFile, error) {
	entries, err := src.list(dir)
	if err != nil {
		return nil, err
	}
	if len(entries) > maxGoFiles {
		return nil, fmt.Errorf("%s: %d .go files, more than the %d the recover() scan reads", dir, len(entries), maxGoFiles)
	}
	var out []srcFile
	for _, e := range entries {
		if e.dir {
			continue
		}
		p := filepath.Join(dir, e.name)
		if !e.regular {
			return nil, fmt.Errorf("%s is not a regular file: the recover() scan will not open it", p)
		}
		if e.size > maxGoFileSize {
			return nil, fmt.Errorf("%s: %d bytes, more than the %d the recover() scan reads", p, e.size, maxGoFileSize)
		}
		body, err := src.read(p)
		if err != nil {
			return nil, err
		}
		isTest := strings.HasSuffix(e.name, "_test.go")
		f, perr := parser.ParseFile(fset, p, body, parser.ParseComments)
		if perr != nil {
			if isTest {
				// A test file that does not parse cannot be read: not clean.
				return nil, perr
			}
			continue
		}
		out = append(out, srcFile{p, f, isTest})
	}
	return out, nil
}

// recoversIn returns the unwaived sites of the directory's tests, of the
// production helpers they alone use, and of the helper packages of the module,
// and the waivers that sit on a line with none.
func recoversIn(dir string) (calls, stray []site, err error) { return recoversFrom(diskSource, dir) }

func recoversFrom(src scanSource, dir string) (calls, stray []site, err error) {
	fset := token.NewFileSet()
	files, err := loadDir(fset, src, dir)
	if err != nil {
		return nil, nil, err
	}
	calls, stray = scanFiles(fset, files, true)
	helpers, err := helperPackages(fset, src, dir, files)
	if err != nil {
		return nil, nil, err
	}
	names := make([]string, 0, len(helpers))
	for p := range helpers {
		names = append(names, p)
	}
	sort.Strings(names)
	for _, p := range names {
		c, s := scanFiles(fset, helpers[p], false)
		calls = append(calls, c...)
		stray = append(stray, s...)
	}
	return calls, stray, nil
}

// scanFiles reads the files of one directory. swept: it is the swept directory,
// whose tests are read whole and whose non-test files only for the unexported
// functions production does not mention; otherwise a helper package, whose
// non-test files are read whole and whose tests are not.
func scanFiles(fset *token.FileSet, files []srcFile, swept bool) (calls, stray []site) {
	// mentioned: a name some non-test code uses OUTSIDE the declaration that
	// carries it (a helper that names itself is not used); testMentioned: a name a
	// test file uses. funcs: every function body of the directory by name, so a
	// deferred call can be followed.
	mentioned := map[string]bool{}
	testMentioned := map[string]bool{}
	funcs := map[string][]*ast.FuncDecl{}
	for _, s := range files {
		for _, d := range s.f.Decls {
			fd, isFunc := d.(*ast.FuncDecl)
			if isFunc {
				funcs[fd.Name.Name] = append(funcs[fd.Name.Name], fd)
			}
			ast.Inspect(d, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				switch {
				case !ok:
				case s.isTest:
					testMentioned[id.Name] = true
				case !isFunc || id.Name != fd.Name.Name:
					mentioned[id.Name] = true
				}
				return true
			})
		}
	}
	for _, s := range files {
		if !swept && s.isTest {
			continue // a helper package's own tests are not run by the sweep's tests
		}
		prodOfSwept := swept && !s.isTest
		sites := recoveringLines(fset, s.f, s.isTest, funcs)
		onLine := map[int]bool{}
		for line, owner := range sites {
			onLine[line] = true
			if prodOfSwept && !testMentioned[owner] && (token.IsExported(owner) || mentioned[owner]) {
				delete(sites, line)
			}
		}
		waived := map[int]bool{}
		for _, cg := range s.f.Comments {
			for _, c := range cg.List {
				if waiver(c.Text) {
					waived[fset.PositionFor(c.Pos(), false).Line] = true
				}
			}
		}
		for _, line := range sortedLines(sites) {
			if !waived[line] {
				calls = append(calls, site{s.path, line})
			}
		}
		if prodOfSwept {
			continue
		}
		for _, line := range sortedLines(waived) {
			if !onLine[line] {
				stray = append(stray, site{s.path, line})
			}
		}
	}
	return calls, stray
}

// recoveringLines maps the physical line of every site of the file to the name of
// the top-level function that holds it ("" outside a function).
func recoveringLines(fset *token.FileSet, f *ast.File, isTest bool, funcs map[string][]*ast.FuncDecl) map[int]string {
	unresolved := map[*ast.Ident]bool{}
	for _, id := range f.Unresolved {
		unresolved[id] = true
	}
	var testify, dotTestify, dotGomega bool
	gomega := ""
	for _, im := range f.Imports {
		p, _ := strconv.Unquote(im.Path.Value)
		name := ""
		if im.Name != nil {
			name = im.Name.Name
		}
		if strings.HasPrefix(p, "github.com/stretchr/testify/") {
			testify = true
			dotTestify = dotTestify || name == "."
		}
		if p == "github.com/onsi/gomega" {
			gomega = "gomega"
			if name != "" {
				gomega = name
			}
			dotGomega = dotGomega || name == "."
		}
	}
	out := map[int]string{}
	for _, d := range f.Decls {
		owner := ""
		if fd, ok := d.(*ast.FuncDecl); ok {
			owner = fd.Name.Name
		}
		mark := func(pos token.Pos) { out[fset.PositionFor(pos, false).Line] = owner }
		calls := map[*ast.SelectorExpr]bool{}
		ast.Inspect(d, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if sel, ok := c.Fun.(*ast.SelectorExpr); ok {
					calls[sel] = true
				}
			}
			return true
		})
		ast.Inspect(d, func(n ast.Node) bool {
			if ds, ok := n.(*ast.DeferStmt); ok && endsGoroutine(ds.Call, funcs, map[*ast.FuncDecl]bool{}) {
				mark(ds.Pos())
			}
			// A fail-now method bound to a value (`fail := t.Fatalf`) is called
			// later through a name no selector shows.
			if sel, ok := n.(*ast.SelectorExpr); ok && isTest && !calls[sel] && goexiters[sel.Sel.Name] && sel.Sel.Name != "Exit" {
				mark(sel.Sel.Pos())
			}
			if call, ok := n.(*ast.CallExpr); ok {
				fun := call.Fun
				for p, isParen := fun.(*ast.ParenExpr); isParen; p, isParen = fun.(*ast.ParenExpr) {
					fun = p.X
				}
				switch x := fun.(type) {
				case *ast.Ident:
					if unresolved[x] && (x.Name == "recover" ||
						(dotTestify && testifyPanics[x.Name]) || (dotGomega && gomegaPanics[x.Name])) {
						mark(x.Pos())
					}
				case *ast.SelectorExpr:
					pkg, _ := x.X.(*ast.Ident)
					if (testify && testifyPanics[x.Sel.Name]) || (pkg != nil && pkg.Name == gomega && gomegaPanics[x.Sel.Name]) {
						mark(x.Sel.Pos())
					}
				}
			}
			return true
		})
	}
	return out
}

// endsGoroutine reports whether a deferred call, or the body of any function of
// the directory it names (followed through calls, once each), calls a fail-now
// or exit function.
func endsGoroutine(root ast.Node, funcs map[string][]*ast.FuncDecl, seen map[*ast.FuncDecl]bool) bool {
	found := false
	ast.Inspect(root, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok || found {
			return true // once found, the walk is a no-op: pruning is not needed
		}
		name := ""
		switch f := c.Fun.(type) {
		case *ast.Ident:
			name = f.Name
		case *ast.SelectorExpr:
			name = f.Sel.Name
			if goexiters[name] {
				found = true
				return false
			}
		}
		for _, fd := range funcs[name] {
			if !seen[fd] {
				seen[fd] = true
				if endsGoroutine(fd.Body, funcs, seen) {
					found = true
				}
			}
		}
		return true
	})
	return found
}

// moduleOf finds the go.mod at or above dir: its directory and module path. No
// go.mod, or none with a module line, is "" (no helper package can be told).
func moduleOf(src scanSource, dir string) (root, mod string, err error) {
	abs, _ := filepath.Abs(dir)
	for d, prev := abs, ""; d != prev; d, prev = filepath.Dir(d), d {
		body, err := src.read(filepath.Join(d, "go.mod"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", "", err
		}
		for _, line := range strings.Split(string(body), "\n") {
			if w := strings.Fields(line); len(w) >= 2 && w[0] == "module" {
				return d, strings.Trim(w[1], "\"`"), nil
			}
		}
		return d, "", nil
	}
	return "", "", nil
}

// localImports are the imports of the module's own packages by the test (or the
// non-test) files.
func localImports(files []srcFile, mod string, tests bool) []string {
	var out []string
	for _, s := range files {
		if s.isTest != tests {
			continue
		}
		for _, im := range s.f.Imports {
			if p, _ := strconv.Unquote(im.Path.Value); p == mod || strings.HasPrefix(p, mod+"/") {
				out = append(out, p)
			}
		}
	}
	return out
}

// closure loads every package of the module reachable from start through the
// imports of non-test files.
func closure(fset *token.FileSet, src scanSource, root, mod string, start []string) (map[string][]srcFile, error) {
	out := map[string][]srcFile{}
	for queue := start; len(queue) > 0; queue = queue[1:] {
		p := queue[0]
		if _, done := out[p]; done {
			continue
		}
		files, err := loadDir(fset, src, filepath.Join(root, strings.TrimPrefix(p, mod)))
		if err != nil {
			return nil, err
		}
		out[p] = files
		queue = append(queue, localImports(files, mod, false)...)
	}
	return out, nil
}

// helperPackages are the packages of the module the directory's tests import
// and its production files do not: a test-helper package.
func helperPackages(fset *token.FileSet, src scanSource, dir string, files []srcFile) (map[string][]srcFile, error) {
	root, mod, err := moduleOf(src, dir)
	if err != nil || mod == "" {
		return nil, err
	}
	abs, _ := filepath.Abs(dir)
	rel, _ := filepath.Rel(root, abs)
	own := path.Join(mod, filepath.ToSlash(rel))
	helpers, err := closure(fset, src, root, mod, localImports(files, mod, true))
	if err != nil {
		return nil, err
	}
	prod, err := closure(fset, src, root, mod, localImports(files, mod, false))
	if err != nil {
		return nil, err
	}
	delete(helpers, own)
	for p := range prod {
		delete(helpers, p)
	}
	return helpers, nil
}

// waiver reports whether a comment is `// mutsweep:recover-ok <reason>`.
func waiver(text string) bool {
	// A /* */ comment keeps its "/*" as the first word, so it is never a waiver.
	rest, _ := strings.CutPrefix(text, "//")
	words := strings.Fields(rest)
	return len(words) >= 2 && words[0] == recoverWaiver
}

func sortedLines[V any](m map[int]V) []int {
	out := make([]int, 0, len(m))
	for l := range m {
		out = append(out, l)
	}
	sort.Ints(out)
	return out
}

// gitSource reads the commit HEAD of the repository at root: what a push sends,
// not the working tree.
func gitSource(root string) scanSource {
	rel := func(p string) string {
		r, _ := filepath.Rel(root, p)
		return filepath.ToSlash(r)
	}
	return scanSource{
		list: func(dir string) ([]goEntry, error) {
			args := []string{"ls-tree", "-l", "-z", "HEAD"}
			if r := rel(dir); r != "." {
				args = append(args, "--", r+"/")
			}
			out, err := gitOut(root, args...)
			if err != nil {
				return nil, err
			}
			var es []goEntry
			for _, rec := range strings.Split(string(out), "\x00") {
				meta, name, _ := strings.Cut(rec, "\t")
				f := append(strings.Fields(meta), "", "", "", "")
				if strings.HasSuffix(name, ".go") && f[3] != "" {
					size, _ := strconv.ParseInt(f[3], 10, 64)
					es = append(es, goEntry{path.Base(name), f[0] == "100644" || f[0] == "100755", f[1] == "tree", size})
				}
			}
			return es, nil
		},
		read: func(p string) ([]byte, error) {
			r := rel(p)
			out, err := gitOut(root, "ls-tree", "HEAD", "--", r)
			if err != nil {
				return nil, err
			}
			if len(out) == 0 {
				return nil, fs.ErrNotExist
			}
			return gitOut(root, "show", "HEAD:"+r)
		},
	}
}

// buildRefusal reads what build the command will run, and returns the reason it
// cannot vouch for it, or "". The command must be `[env K=V...] go test ...`: a
// shell, a wrapper or a Makefile can set flags this tool never sees. The flags are
// asked of the toolchain (`go env GOFLAGS`) under the environment the command
// will have, so GOFLAGS of the environment, of `env`, and of `go env -w` all count.
func buildRefusal(cmd []string, runIn string) string {
	env := os.Environ()
	i := 0
	if len(cmd) > 0 && cmd[0] == "env" {
		for i = 1; i < len(cmd) && strings.Contains(cmd[i], "=") && !strings.HasPrefix(cmd[i], "-"); i++ {
			env = append(env, cmd[i])
		}
		cmd = cmd[i:]
	}
	if len(cmd) >= 2 && filepath.Base(cmd[0]) == "offload" && cmd[1] == "test" {
		return offloadRefusal(cmd[2:])
	}
	if len(cmd) < 2 || strings.TrimSuffix(filepath.Base(cmd[0]), ".exe") != "go" || cmd[1] != "test" {
		return "the command is not `[env K=V...] go test ...` or `offload test ...`: a wrapper, a shell or a Makefile " +
			"can set build flags (-overlay swaps files after the scan) that this tool cannot read, so it cannot vouch for what runs"
	}
	c := exec.Command(cmd[0], "env", "GOFLAGS")
	c.Dir, c.Env = runIn, env
	out, err := c.Output()
	if err != nil {
		return "`go env GOFLAGS` failed (" + err.Error() + "): the build flags cannot be read"
	}
	if overlayFlag(cmd, string(out)) {
		return "-overlay in the command or in GOFLAGS is refused: it swaps files after the recover() scan has read them"
	}
	return ""
}

// offloadValueFlags are the flags of `offload test` that take a value (offload
// test --help); -v/--verbose takes none. Every word after them is a go argument.
var offloadValueFlags = map[string]bool{
	"host": true, "cores": true, "wait": true, "max-load": true, "max-output-mb": true,
	"avoid": true, "go": true, "env": true, "pass": true, "agent-binary": true,
}

// offloadRefusal judges `offload test [offload flags] <go test args>`. The remote
// go test runs with GOENV=off and GOFLAGS= (go-fleettools/offload
// internal/agent/agent.go:522-524), and offload refuses to forward GOFLAGS
// (internal/wire/env.go:17), so the only way to reach -overlay is a go test word.
// A forwarded GOFLAGS is refused here too, whatever offload would say. The remote
// host's files are not the ones scanned: that limit is the one of any remote runner.
func offloadRefusal(words []string) string {
	i := 0
	for i < len(words) {
		w := strings.TrimLeft(words[i], "-")
		name, val, hasVal := strings.Cut(w, "=")
		if !strings.HasPrefix(words[i], "-") {
			break
		}
		if name == "v" || name == "verbose" {
			i++
			continue
		}
		if !offloadValueFlags[name] {
			break
		}
		i++
		if !hasVal {
			// The value is the next word, if there is one: ranging over the rest
			// reads it without an index that could run past the end.
			for _, v := range words[i:] {
				val = v
				i++
				break
			}
		}
		if (name == "env" && strings.HasPrefix(val, "GOFLAGS=")) || (name == "pass" && val == "GOFLAGS") {
			return "forwarding GOFLAGS through offload is refused: it can carry -overlay, which swaps files after the recover() scan"
		}
	}
	if overlayFlag(words[i:], "") {
		return "-overlay in the go test words is refused: it swaps files after the recover() scan has read them"
	}
	return ""
}

// overlayFlag reports a -overlay (or --overlay) among the words of the command
// and of GOFLAGS: go swaps files with it when the test is built, after the scan.
func overlayFlag(words []string, goflags string) bool {
	for _, w := range append(append([]string{}, words...), strings.Fields(goflags)...) {
		name, _, _ := strings.Cut(strings.TrimLeft(w, "-"), "=")
		if strings.HasPrefix(w, "-") && name == "overlay" {
			return true
		}
	}
	return false
}
