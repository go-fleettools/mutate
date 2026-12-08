package main

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// # THE INVARIANT (four review rounds of #62 each closed the shape that was named
// and the next found its neighbour, so the rules are stated as roots)
//
//  1. NOTHING EXEMPTS A SITE BY A FACT THIS PROCESS CANNOT SEE THE BUILD AGREE WITH.
//     A package-level `recover` never turns a call into a user function, a helper
//     of the swept package is exempt only when production code OUTSIDE its own
//     declaration uses it and no test does, and a package is "production" only
//     through files that carry no build condition at all.
//  2. WHAT RUNS WHILE A PANIC UNWINDS (a deferred call, a t.Cleanup function) IS
//     CLEAN ONLY IF NOTHING IT REACHES ENDS THE GOROUTINE OR THE PROCESS. Reach is
//     followed by name through the functions and the bindings of the module, not
//     by a list of spellings.
//  3. THE COMMAND IS READ BY AN ALLOWLIST: `[env K=V...] go test` with flags,
//     Go variables and package patterns this tool knows, or `offload test`.
//     Whatever it does not know is refused.
//  4. EVERY READ IS BOUNDED (regular file, size per file, files and bytes in all),
//     go.mod included, on disk and in the commit; A FILE THAT CANNOT BE READ OR
//     PARSED REFUSES, whichever package holds it.
//  5. THE TESTS READ ARE THOSE OF EVERY PACKAGE OF THE MODULE THAT CAN REACH THE
//     SWEPT ONE and that the command runs, not those of its directory alone.
//
// What stays outside is a lint's limit, said in WHAT IS NOT SEEN below: a verdict
// that no test could have erased needs the mutant to leave a marker, which this
// tool does not instrument.
//
// # RECOVER() IN THE TESTS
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
// Each of these is one "site", read from the syntax:
//
//   - a call of the builtin recover() (`go doc builtin recover`): an identifier
//     `recover` that the parser leaves unresolved.
//   - testify's recovering assertions, by name (Panics, PanicsWithValue,
//     PanicsWithError, NotPanics and their f variants) in a file that imports
//     github.com/stretchr/testify/...; and gomega's Panic and PanicWith. A name
//     match is not a type check: a method of your own called NotPanics in a file
//     that imports testify is refused too. The name is a site whether it is
//     called or held as a value (`check := assert.NotPanics`, an element of a
//     table): the value is called later through a name no selector shows.
//   - a method named Cleanup held as a value (`later := t.Cleanup`), for the same
//     reason: what it registers later is not followed. A selector the type
//     checker resolves to a struct FIELD is not one.
//   - a `defer`, or a call of a method named Cleanup (`go doc testing T.Cleanup`:
//     its functions run when the test completes, a panicking one included), whose
//     function REACHES a fail-now or an exit: Fatal, Fatalf, Fatalln, FailNow,
//     FailNowf, Skip, Skipf, SkipNow, Goexit, Exit as a method or as a function
//     of a standard package (`go doc runtime Goexit`: it ends the goroutine with
//     no recover() at all), anything of testify's require, a method named
//     Require, and, in the deferred code itself, a function of any package
//     outside the standard library and the module other than testify's assert
//     (its source is not read, so it is not vouched for). Reach follows, by
//     name: the functions and methods of the directory and of the module's
//     packages the file imports, the package-level variables, the values bound
//     to a name in the same declaration (`fail := func() { t.FailNow() }`,
//     `exit := os.Exit`), and, for a value returned by a call
//     (`cleanup := setup(t)`), the function literals and the returned
//     expressions of the callee, not its straight-line body. The site is the
//     line of the defer or of the Cleanup call.
//   - a fail-now method value (f := t.Fatal) in a test file, wherever it stands.
//     A selector that the type checker resolves to a struct FIELD is not one.
//
// WHERE. The module is listed once (testdata, vendor, dot and underscore
// directories and nested modules excluded) and the imports of EVERY file are
// read, whatever its build condition. Then:
//
//	(1) the swept directory, and every directory with tests whose own code, or
//	    whose tests' imports, reach the swept package through non-test imports,
//	    when the command runs it (see commandScope): their *_test.go files
//	    whole, and their non-test files for the functions a test of any of these
//	    directories mentions, or that non-test code does not mention outside the
//	    function's own declaration and that are not exported. A production
//	    recover() stays allowed (a server that recovers a handler's panic).
//	(2) the test-helper packages: what the tests of (1) import, followed through
//	    non-test imports, minus what the non-test files WITHOUT A BUILD CONDITION
//	    of (1) import, followed the same way, and minus the swept package. Their
//	    non-test files are read whole.
//	(3) the shared packages: what BOTH the tests and those non-test files of (1)
//	    import (`m/safe`, whose Do recovers for the production code and for a
//	    test alike). Their non-test files are read as the production files of
//	    (1) are: for the functions a test of (1) mentions, or that are neither
//	    exported nor mentioned by non-test code. So a recover() that production
//	    reaches on its own stays allowed, and one a test calls by name is a site.
//
// WHAT IS NOT SEEN, said plainly. A helper outside the module (its source is not
// read; replace and workspace directives are not followed); a function value
// received as a parameter, held in a struct field or behind an interface; a
// method of a type declared outside the module; the subprocess idiom (a test that
// re-executes its own binary); cgo and generated code that is not in the tree;
// a recover() in a production package of (1) reached through a function no test
// names. An exit with no test failure at all (`FAIL pkg` and nothing else) is
// still read as "caught" by panic.go. The remote host of `offload test` builds
// its own copy of the tree. The push gate judges only the files whose guards the
// push changed, so a push that changes only tests is not judged; and a record is
// keyed by the guarded file only (record.go).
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

// maxGoFiles and maxGoFileSize bound what the scan reads from one directory,
// maxScanFiles and maxScanBytes what it reads in all (files and directories).
var (
	maxGoFiles    = 20000
	maxGoFileSize = int64(8 << 20)
	maxScanFiles  = 100000
	maxScanBytes  = int64(256 << 20)
)

// testifyPanics are the assertions of testify that recover, with their f variants
// and the same names as methods of its Assertions.
var testifyPanics = map[string]bool{
	"Panics": true, "Panicsf": true, "PanicsWithValue": true, "PanicsWithValuef": true,
	"PanicsWithError": true, "PanicsWithErrorf": true, "NotPanics": true, "NotPanicsf": true,
}

var gomegaPanics = map[string]bool{"Panic": true, "PanicWith": true}

// goexiters stop the goroutine (or the process) that calls them, and so the
// unwinding of a panic.
var goexiters = map[string]bool{
	"Exit": true, "Fatalln": true, "Fatal": true, "Fatalf": true, "FailNow": true, "FailNowf": true,
	"Skip": true, "Skipf": true, "SkipNow": true, "Goexit": true,
}

const (
	testifyPath    = "github.com/stretchr/testify/"
	testifyAssert  = testifyPath + "assert"
	testifyRequire = testifyPath + "require"
)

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
// tree lists the directories of the module at root; nil walks the disk.
type scanSource struct {
	list func(dir string) ([]goEntry, error)
	read func(path string) ([]byte, error)
	tree func(root string) ([]string, error)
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
			// FIFO or a dangling link is refused by load, never opened.
			if st, err := os.Stat(filepath.Join(dir, e.name)); err == nil {
				e.regular, e.dir, e.size = st.Mode().IsRegular(), st.IsDir(), st.Size()
			}
			out = append(out, e)
		}
		return out, nil
	},
	read: boundedRead,
	tree: diskTree,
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

// skippedDir is a directory name the go command never builds a package of the
// module from (`go help packages`: testdata, and names that begin with . or _),
// or the vendor tree, which holds other modules.
func skippedDir(name string) bool {
	return name == "testdata" || name == "vendor" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// diskTree lists the directories of the module at root. It does not follow a
// link, and stops at a nested module. A directory it cannot read is an error:
// the scan does not answer for a tree it listed in part. A root that is absent
// lists as empty.
func diskTree(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			if p == root && errors.Is(err, fs.ErrNotExist) {
				return filepath.SkipAll
			}
			return err
		}
		if !de.IsDir() {
			return nil
		}
		if p != root {
			if skippedDir(de.Name()) {
				return filepath.SkipDir
			}
			if _, e := os.Lstat(filepath.Join(p, "go.mod")); e == nil {
				return filepath.SkipDir
			}
		}
		if out = append(out, p); len(out) > maxScanFiles {
			return tooMuch(p)
		}
		return nil
	})
	return out, err
}

func tooMuch(at string) error {
	return fmt.Errorf("the recover() scan read more than %d files or directories, or %d bytes, in all (at %s): "+
		"it will not answer for a tree it read in part", maxScanFiles, maxScanBytes, at)
}

// refuseRecover reads the module of the swept files on disk and refuses when a
// site of the kinds above stands without a waiver, or a waiver waives nothing.
func refuseRecover(guards []guard) error { return refuseRecoverFrom(diskSource, guards) }

func refuseRecoverFrom(src scanSource, guards []guard) error {
	return newScanner(src).refuse(guards, nil)
}

// refuse scans the directory of every guard. inScope, when not nil, says which
// other directories' tests the command runs (commandScope).
func (s *recScan) refuse(guards []guard, inScope func(dir string) bool) error {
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
	dup := map[site]bool{}
	for _, d := range dirs {
		c, st, err := s.recovers(d, inScope)
		if err != nil {
			return err
		}
		// Two swept directories share the tests of a third: one line each.
		for _, x := range c {
			if !dup[x] {
				dup[x] = true
				calls = append(calls, x)
			}
		}
		for _, x := range st {
			if !dup[x] {
				dup[x] = true
				stray = append(stray, x)
			}
		}
	}
	var msg []string
	if len(calls) > 0 {
		msg = append(msg, "tests that reach the swept package stop a panic (recover(), testify or gomega "+
			"Panics/NotPanics/Panic, or a deferred call or t.Cleanup function that reaches Fatal/FailNow/Skip/"+
			"Goexit/os.Exit, testify's require or a package this scan does not read; in the package's tests, in "+
			"another package's tests the command runs, or in a test-helper package of the module), which turns a "+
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

// rawFile is a .go file read and parsed once, and what its import block says.
type rawFile struct {
	path    string
	isTest  bool
	f       *ast.File
	imports []string
	// uncond: the build always includes it (no build line, no GOOS or GOARCH in
	// its name, no cgo). Only such a file makes a package "production".
	uncond bool
}

// srcFile is one fully parsed .go file.
type srcFile struct {
	path   string
	f      *ast.File
	isTest bool
	uncond bool // as rawFile.uncond: every build includes it
	pd     *pkgDir
	// imps maps the name an import is used by to its path; dots are the paths
	// imported with a dot.
	imps       map[string]string
	dots       []string
	unresolved map[*ast.Ident]bool
}

type fnRef struct {
	fd *ast.FuncDecl
	sf *srcFile
}

type valRef struct {
	e  ast.Expr
	sf *srcFile
}

// pkgDir is one directory: listed and read once, parsed when a rule needs it.
type pkgDir struct {
	dir    string
	err    error // why load refused the directory, if it did
	raw    []rawFile
	parsed bool
	files  []*srcFile
	funcs  map[string][]fnRef  // functions and methods, by name
	vars   map[string][]valRef // values of package-level variables, by name
	// solid: the top-level names of the files every build includes, by package
	// clause. It is the one table that says a name is NOT a dot import's: a
	// declaration in a file a build may leave out, or of the other package of
	// the directory (x and x_test), hides nothing.
	solid map[string]map[string]bool
	sels  map[*ast.SelectorExpr]*types.Selection
}

// recScan reads each directory once, whatever the number of swept directories,
// and counts what it read against the total bounds.
type recScan struct {
	src       scanSource
	fset      *token.FileSet
	dirs      map[string]*pkgDir
	files     int
	bytes     int64
	root, mod string
	binds     map[ast.Node]map[string][]ast.Expr
}

func newScanner(src scanSource) *recScan {
	return &recScan{src: src, fset: token.NewFileSet(), dirs: map[string]*pkgDir{}, binds: map[ast.Node]map[string][]ast.Expr{}}
}

func absDir(dir string) string {
	abs, _ := filepath.Abs(dir)
	return abs
}

// noPlatform is a build context for a system and a processor that do not exist:
// go/build matches a file against it only when the file's NAME sets no
// condition. The rules are go/build's own (a name starting with `_` or `.` is
// never built, and every GOOS and GOARCH it knows is a suffix), not a copy of
// its tables kept here: a copy missed `_sparc`, `_armbe` and `_mips64p32`.
func noPlatform(body []byte) *build.Context {
	return &build.Context{
		GOOS: "mutsweep-no-os", GOARCH: "mutsweep-no-arch", Compiler: "gc",
		OpenFile: func(string) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil },
	}
}

// unconditional reports a file every build includes: no build line before its
// package clause, and a name go/build reads no condition from. A file the go
// command ignores is not one, whatever it imports or declares.
func unconditional(name string, f *ast.File, body []byte) bool {
	for _, cg := range f.Comments {
		for _, c := range cg.List {
			if c.Pos() < f.Package && (strings.HasPrefix(c.Text, "//go:build") ||
				strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(c.Text, "//")), "+build")) {
				return false
			}
		}
	}
	match, err := noPlatform(body).MatchFile(".", name)
	return err == nil && match
}

// load lists and reads the .go files of a directory, once, refused or not. A name that is not a
// regular file, a file over the size bound, a directory over the count bound, a
// total over the scan's bounds, or a file that does not parse (test or not, and
// whichever package of the module it is in) is an error: the scan is not clean
// when it could not read.
func (s *recScan) load(dir string) (*pkgDir, error) {
	key := absDir(dir)
	if pd := s.dirs[key]; pd != nil {
		return pd, pd.err
	}
	// The directory is kept and returned with its error, holding what was read
	// before it: a caller that lost the error check would otherwise fail on a
	// nil directory, here or where an import of it is looked up, and a panic is
	// a red no test asserts.
	pd := &pkgDir{dir: dir}
	s.dirs[key] = pd
	pd.err = s.fill(pd, dir)
	return pd, pd.err
}

// fill reads the files of a directory into pd, up to the first one refused.
func (s *recScan) fill(pd *pkgDir, dir string) error {
	entries, err := s.src.list(dir)
	if err != nil {
		return err
	}
	if len(entries) > maxGoFiles {
		return fmt.Errorf("%s: %d .go files, more than the %d the recover() scan reads", dir, len(entries), maxGoFiles)
	}
	for _, e := range entries {
		if e.dir {
			continue
		}
		p := filepath.Join(dir, e.name)
		if !e.regular {
			return fmt.Errorf("%s is not a regular file: the recover() scan will not open it", p)
		}
		if e.size > maxGoFileSize {
			return fmt.Errorf("%s: %d bytes, more than the %d the recover() scan reads", p, e.size, maxGoFileSize)
		}
		body, err := s.src.read(p)
		if err != nil {
			return err
		}
		s.files++
		s.bytes += int64(len(body))
		if s.files > maxScanFiles || s.bytes > maxScanBytes {
			return tooMuch(p)
		}
		f, err := parser.ParseFile(s.fset, p, body, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("%w: the recover() scan cannot read this file, so it does not answer", err)
		}
		rf := rawFile{path: p, isTest: strings.HasSuffix(e.name, "_test.go"), f: f, uncond: unconditional(e.name, f, body)}
		for _, im := range f.Imports {
			q, _ := strconv.Unquote(im.Path.Value)
			rf.imports = append(rf.imports, q)
			if q == "C" {
				rf.uncond = false
			}
		}
		pd.raw = append(pd.raw, rf)
	}
	return nil
}

// parse indexes the files of a directory: its functions, package-level values
// and top-level names. The functions and values are those of EVERY file, since
// following one more can only report one more site; the names that hide a dot
// import are those of the always-built files of one package (see pkgDir.solid).
func (s *recScan) parse(pd *pkgDir) {
	if pd.parsed {
		return
	}
	funcs, vars, solid := map[string][]fnRef{}, map[string][]valRef{}, map[string]map[string]bool{}
	var files []*srcFile
	for _, rf := range pd.raw {
		f := rf.f
		names := map[string]bool{} // of a file a build may leave out: filled, and dropped
		if rf.uncond {
			if solid[f.Name.Name] == nil {
				solid[f.Name.Name] = map[string]bool{}
			}
			names = solid[f.Name.Name]
		}
		sf := &srcFile{path: rf.path, f: f, isTest: rf.isTest, uncond: rf.uncond, pd: pd, imps: map[string]string{}, unresolved: map[*ast.Ident]bool{}}
		for _, id := range f.Unresolved {
			sf.unresolved[id] = true
		}
		for _, im := range f.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			switch {
			case im.Name == nil:
				sf.imps[importName(p)] = p
			case im.Name.Name == ".":
				sf.dots = append(sf.dots, p)
			default:
				sf.imps[im.Name.Name] = p
			}
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				funcs[d.Name.Name] = append(funcs[d.Name.Name], fnRef{d, sf})
				names[d.Name.Name] = true
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					switch sp := sp.(type) {
					case *ast.TypeSpec:
						names[sp.Name.Name] = true
					case *ast.ValueSpec:
						for i, n := range sp.Names {
							names[n.Name] = true
							for _, v := range pick(sp.Values, i, len(sp.Names)) {
								vars[n.Name] = append(vars[n.Name], valRef{v, sf})
							}
						}
					}
				}
			}
		}
		files = append(files, sf)
	}
	pd.files, pd.funcs, pd.vars, pd.solid, pd.parsed = files, funcs, vars, solid, true
}

// importName is the name a package is used by when the import gives none: the
// last element of its path, or the one before a major-version element.
func importName(p string) string {
	name := path.Base(p)
	if v := strings.TrimPrefix(name, "v"); v != name && v != "" && strings.Trim(v, "0123456789") == "" {
		name = path.Base(path.Dir(p))
	}
	return name
}

// pick is the value bound to the i-th of n names: its own when the counts
// match, every value otherwise (`a, b := f()`).
func pick(values []ast.Expr, i, n int) []ast.Expr {
	if len(values) == n {
		return values[i : i+1]
	}
	return values
}

// recoversIn returns the unwaived sites that can stop a panic of the directory's
// package, and the waivers that sit on a line with none.
func recoversIn(dir string) (calls, stray []site, err error) { return recoversFrom(diskSource, dir) }

func recoversFrom(src scanSource, dir string) (calls, stray []site, err error) {
	return newScanner(src).recovers(dir, nil)
}

func (s *recScan) recovers(dir string, inScope func(dir string) bool) (calls, stray []site, err error) {
	own, err := s.load(dir)
	if err != nil {
		return nil, nil, err
	}
	root, mod, err := moduleOf(s.src, dir)
	if err != nil {
		return nil, nil, err
	}
	s.root, s.mod = root, mod
	tested, helpers, shared := []*pkgDir{own}, map[*pkgDir]bool{}, map[*pkgDir]bool{}
	if mod != "" {
		if tested, helpers, shared, err = s.universe(own, inScope); err != nil {
			return nil, nil, err
		}
	}
	order := append([]*pkgDir{}, tested...)
	isTested := map[*pkgDir]bool{}
	for _, pd := range tested {
		isTested[pd] = true
	}
	// A shared package is read as the non-test files of a tested directory are:
	// for the functions a test names (see scanDir).
	var extra []*pkgDir
	for _, set := range []map[*pkgDir]bool{helpers, shared} {
		for pd := range set {
			if !isTested[pd] {
				extra = append(extra, pd)
			}
		}
	}
	sort.Slice(extra, func(i, j int) bool { return extra[i].dir < extra[j].dir })
	order = append(order, extra...)
	// testMentioned: a name a test file of any tested directory uses.
	testMentioned := map[string]bool{}
	for _, pd := range order {
		s.parse(pd)
		for _, sf := range pd.files {
			if sf.isTest && isTested[pd] {
				ast.Inspect(sf.f, func(n ast.Node) bool {
					if id, ok := n.(*ast.Ident); ok {
						testMentioned[id.Name] = true
					}
					return true
				})
			}
		}
	}
	for _, pd := range order {
		c, st := s.scanDir(pd, isTested[pd], helpers[pd], testMentioned)
		calls = append(calls, c...)
		stray = append(stray, st...)
	}
	return calls, stray, nil
}

// localDir is the directory of a package of the module, or "" for any other
// import path.
func (s *recScan) localDir(p string) string {
	if s.mod == "" || (p != s.mod && !strings.HasPrefix(p, s.mod+"/")) {
		return ""
	}
	return filepath.Join(s.root, filepath.FromSlash(strings.TrimPrefix(p, s.mod)))
}

// universe loads every directory of the module and returns the directories whose
// tests are read (the swept one first, then by path) and the test-helper
// packages; see WHERE.
func (s *recScan) universe(own *pkgDir, inScope func(dir string) bool) (tested []*pkgDir, helpers, shared map[*pkgDir]bool, err error) {
	tree := s.src.tree
	if tree == nil {
		tree = diskTree
	}
	queue, err := tree(s.root)
	if err != nil {
		return nil, nil, nil, err
	}
	var all []*pkgDir
	known := map[*pkgDir]bool{}
	// edges of one directory: the module's directories its test files import,
	// its non-test files, and its non-test files without a build condition.
	type edges struct{ test, prod, uncond []*pkgDir }
	graph := map[*pkgDir]*edges{}
	for queue = append(queue, own.dir); len(queue) > 0; queue = queue[1:] {
		pd, err := s.load(queue[0])
		if err != nil {
			return nil, nil, nil, err
		}
		if known[pd] {
			continue
		}
		known[pd] = true
		all = append(all, pd)
		for _, rf := range pd.raw {
			for _, p := range rf.imports {
				// A directory outside the listing (under testdata, say) that a
				// file imports is loaded too: the import says it is built.
				if d := s.localDir(p); d != "" {
					queue = append(queue, d)
				}
			}
		}
	}
	for _, pd := range all {
		e := &edges{}
		for _, rf := range pd.raw {
			for _, p := range rf.imports {
				d := s.localDir(p)
				if d == "" {
					continue
				}
				to := s.dirs[absDir(d)]
				switch {
				case rf.isTest:
					e.test = append(e.test, to)
				case rf.uncond:
					e.uncond = append(e.uncond, to)
					e.prod = append(e.prod, to)
				default:
					e.prod = append(e.prod, to)
				}
			}
		}
		graph[pd] = e
	}
	closure := func(start []*pkgDir, next func(*edges) []*pkgDir) map[*pkgDir]bool {
		out := map[*pkgDir]bool{}
		for q := start; len(q) > 0; q = q[1:] {
			if !out[q[0]] {
				out[q[0]] = true
				q = append(q, next(graph[q[0]])...)
			}
		}
		return out
	}
	prodOf := func(e *edges) []*pkgDir { return e.prod }
	// reaches: the directories whose non-test code reaches the swept package.
	reaches := map[*pkgDir]bool{}
	for _, pd := range all {
		if closure([]*pkgDir{pd}, prodOf)[own] {
			reaches[pd] = true
		}
	}
	tested = []*pkgDir{own}
	var others []*pkgDir
	for _, pd := range all {
		if pd == own || (inScope != nil && !inScope(pd.dir)) {
			continue
		}
		runs := false
		for _, rf := range pd.raw {
			runs = runs || rf.isTest
		}
		hit := reaches[pd]
		for _, to := range graph[pd].test {
			hit = hit || reaches[to]
		}
		if runs && hit {
			others = append(others, pd)
		}
	}
	sort.Slice(others, func(i, j int) bool { return others[i].dir < others[j].dir })
	tested = append(tested, others...)
	var testStart, prodStart []*pkgDir
	for _, pd := range tested {
		testStart = append(testStart, graph[pd].test...)
		prodStart = append(prodStart, graph[pd].uncond...)
	}
	helpers = closure(testStart, prodOf)
	shared = map[*pkgDir]bool{}
	for pd := range closure(prodStart, func(e *edges) []*pkgDir { return e.uncond }) {
		if helpers[pd] {
			shared[pd] = true
		}
		delete(helpers, pd)
	}
	delete(helpers, own)
	return tested, helpers, shared, nil // own may be in shared: recovers reads it as tested
}

// scanDir reads the files of one directory. tested: its test files are read
// whole, and its non-test files only for the functions tests name or production
// does not use. helper: its non-test files are read whole.
func (s *recScan) scanDir(pd *pkgDir, tested, helper bool, testMentioned map[string]bool) (calls, stray []site) {
	// mentioned: a name some non-test code uses OUTSIDE the declaration that
	// carries it (a helper that names itself is not used).
	// Only the files every build includes say so: a use written in a file the
	// build leaves out would otherwise take a site away.
	mentioned := map[string]bool{}
	for _, sf := range pd.files {
		if sf.isTest || !sf.uncond {
			continue
		}
		for _, d := range sf.f.Decls {
			fd, isFunc := d.(*ast.FuncDecl)
			ast.Inspect(d, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && (!isFunc || id.Name != fd.Name.Name) {
					mentioned[id.Name] = true
				}
				return true
			})
		}
	}
	for _, sf := range pd.files {
		if sf.isTest && !tested {
			continue // a helper package's own tests are not what stops the panic
		}
		byUse := !sf.isTest && !helper
		sites := s.sites(sf)
		onLine := map[int]bool{}
		for line, owner := range sites {
			onLine[line] = true
			if byUse && !testMentioned[owner] && (token.IsExported(owner) || mentioned[owner]) {
				delete(sites, line)
			}
		}
		waived := map[int]bool{}
		for _, cg := range sf.f.Comments {
			for _, c := range cg.List {
				if waiver(c.Text) {
					waived[s.fset.PositionFor(c.Pos(), false).Line] = true
				}
			}
		}
		for _, line := range sortedLines(sites) {
			if !waived[line] {
				calls = append(calls, site{sf.path, line})
			}
		}
		if byUse {
			continue
		}
		for _, line := range sortedLines(waived) {
			if !onLine[line] {
				stray = append(stray, site{sf.path, line})
			}
		}
	}
	return calls, stray
}

// sites maps the physical line of every site of the file to the name of the
// top-level function that holds it ("" outside a function).
func (s *recScan) sites(sf *srcFile) map[int]string {
	var testify, dotTestify, dotGomega bool
	gomega := ""
	for name, p := range sf.imps {
		testify = testify || strings.HasPrefix(p, testifyPath)
		if p == "github.com/onsi/gomega" {
			gomega = name
		}
	}
	for _, p := range sf.dots {
		testify = testify || strings.HasPrefix(p, testifyPath)
		dotTestify = dotTestify || strings.HasPrefix(p, testifyPath)
		dotGomega = dotGomega || p == "github.com/onsi/gomega"
	}
	out := map[int]string{}
	for _, d := range sf.f.Decls {
		owner := ""
		if fd, ok := d.(*ast.FuncDecl); ok {
			owner = fd.Name.Name
		}
		mark := func(pos token.Pos) { out[s.fset.PositionFor(pos, false).Line] = owner }
		calls := map[*ast.SelectorExpr]bool{}
		// keys: the field names of a composite literal (`tc{Panics: true}`), which
		// the parser leaves unresolved like a dot-imported name. A function is
		// not a usable map key (it panics when hashed), so a key is never the
		// assertion itself.
		keys := map[*ast.Ident]bool{}
		ast.Inspect(d, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				if sel, ok := ast.Unparen(x.Fun).(*ast.SelectorExpr); ok {
					calls[sel] = true
				}
			case *ast.KeyValueExpr:
				if id, ok := x.Key.(*ast.Ident); ok {
					keys[id] = true
				}
			}
			return true
		})
		ast.Inspect(d, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.DeferStmt:
				if s.stops(sf, d, append([]ast.Expr{x.Call.Fun}, x.Call.Args...)) {
					mark(x.Pos())
				}
			case *ast.SelectorExpr:
				// A fail-now method bound to a value (`fail := t.Fatalf`) is called
				// later through a name no selector shows. os.Exit as a value is
				// left to the reach of a deferred call.
				if sf.isTest && !calls[x] && goexiters[x.Sel.Name] && x.Sel.Name != "Exit" && !s.isField(sf, x) {
					mark(x.Sel.Pos())
				}
				// The same for what recovers or registers: a recovering assertion
				// (`check := assert.NotPanics`, or one held in a table) and Cleanup
				// (`later := t.Cleanup`) bound to a value are called later through
				// a name no selector shows, so the value itself is the site.
				pkg, _ := x.X.(*ast.Ident)
				named := x.Sel.Name == "Cleanup" || (testify && testifyPanics[x.Sel.Name]) ||
					(pkg != nil && gomega != "" && pkg.Name == gomega && gomegaPanics[x.Sel.Name])
				if named && !calls[x] && !s.isField(sf, x) {
					mark(x.Sel.Pos())
				}
			case *ast.Ident:
				// A dot-imported recovering assertion, called or not.
				if sf.unresolved[x] && !keys[x] && ((dotTestify && testifyPanics[x.Name]) || (dotGomega && gomegaPanics[x.Name])) {
					mark(x.Pos())
				}
			case *ast.CallExpr:
				fun := ast.Unparen(x.Fun)
				switch f := fun.(type) {
				case *ast.Ident:
					if sf.unresolved[f] && f.Name == "recover" {
						mark(f.Pos())
					}
				case *ast.SelectorExpr:
					pkg, _ := f.X.(*ast.Ident)
					if (testify && testifyPanics[f.Sel.Name]) || (pkg != nil && gomega != "" && pkg.Name == gomega && gomegaPanics[f.Sel.Name]) {
						mark(f.Sel.Pos())
					}
					if f.Sel.Name == "Cleanup" && s.stops(sf, d, x.Args) {
						mark(f.Sel.Pos())
					}
				}
			}
			return true
		})
	}
	return out
}

// isField reports a selector the type checker resolves to a struct field. The
// directory is checked with every import empty, so only what its own
// declarations decide is known: `tc.Skip` of a local struct is a field, `t.Skip`
// of a *testing.T is unknown, and unknown is not a field.
//
// Only the files every build includes are checked. A file a build may leave out
// (a build line, a platform in its name, cgo, a name the go command ignores)
// declares nothing the build is known to agree with: a type declared there
// would otherwise turn `defer x.FailNow()` into the reading of a field. A
// selector written in such a file, or resting on one, stays unknown.
func (s *recScan) isField(sf *srcFile, sel *ast.SelectorExpr) bool {
	pd := sf.pd
	if pd.sels == nil {
		pd.sels = map[*ast.SelectorExpr]*types.Selection{}
		byPkg := map[string][]*ast.File{}
		for _, f := range pd.files {
			if f.uncond {
				byPkg[f.f.Name.Name] = append(byPkg[f.f.Name.Name], f.f)
			}
		}
		for name, files := range byPkg {
			conf := types.Config{Importer: emptyImporter{}, Error: func(error) {}}
			conf.Check(name, s.fset, files, &types.Info{Selections: pd.sels}) // errors are expected: nothing is imported
		}
	}
	x := pd.sels[sel]
	return x != nil && x.Kind() == types.FieldVal
}

type emptyImporter struct{}

func (emptyImporter) Import(p string) (*types.Package, error) {
	pkg := types.NewPackage(p, importName(p))
	pkg.MarkComplete()
	return pkg, nil
}

// stops reports whether one of the values, called while a panic unwinds,
// reaches a fail-now or an exit.
func (s *recScan) stops(sf *srcFile, top ast.Node, values []ast.Expr) bool {
	r := &reach{s: s, seen: map[ast.Node]bool{}}
	for _, v := range values {
		if r.val(v, sf, top, 0) {
			return true
		}
	}
	return false
}

// reach follows what a deferred value can run. seen holds the nodes already
// walked, so a recursion ends. depth is 0 in the declaration that holds the
// defer and grows with each function followed.
type reach struct {
	s    *recScan
	seen map[ast.Node]bool
}

// val: e is a value that may be called later. A call is not followed into the
// straight-line body of its callee, which ran before the panic: only the
// function literals of the callee and what it returns can run later.
func (r *reach) val(e ast.Expr, sf *srcFile, top ast.Node, depth int) bool {
	c, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return r.run(e, sf, top, depth)
	}
	for _, a := range c.Args {
		if r.val(a, sf, top, depth) {
			return true
		}
	}
	fns := r.callees(c.Fun, sf)
	// No function of the directory to read, or a name that may be that of a dot
	// import: the callee is judged as code that runs, which follows the dot
	// import. A function of the same name in a file the build leaves out is
	// read below as well, and answers for nothing.
	if len(fns) == 0 || r.dotCall(c.Fun, sf) {
		if r.run(c.Fun, sf, top, depth) {
			return true
		}
	}
	found := false
	for _, fn := range fns {
		if fn.fd.Body == nil || r.seen[fn.fd.Type] {
			continue
		}
		r.seen[fn.fd.Type] = true
		ast.Inspect(fn.fd.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncLit:
				found = found || r.run(x, fn.sf, fn.fd, depth+1)
				return false
			case *ast.ReturnStmt:
				for _, res := range x.Results {
					found = found || r.val(res, fn.sf, fn.fd, depth+1)
				}
			}
			return !found
		})
	}
	return found
}

// callees are the functions of the module a call may name: by identifier in the
// directory, by selector in an imported package of the module, or by method name.
func (r *reach) callees(fun ast.Expr, sf *srcFile) []fnRef {
	switch f := ast.Unparen(fun).(type) {
	case *ast.Ident:
		return sf.pd.funcs[f.Name]
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok {
			if p, isImport := sf.imps[id.Name]; isImport {
				if pd := r.dir(p); pd != nil {
					return pd.funcs[f.Sel.Name]
				}
				return nil
			}
		}
		return r.methods(f.Sel.Name, sf)
	}
	return nil
}

// dotted are the dot imports an identifier may name: all those of its file, for
// a name the file does not resolve, the always-built files of its package do not
// declare and the language does not predeclare; none otherwise. Every reader of
// "is this name a dot import's" asks here, so that one table decides.
func (r *reach) dotted(x *ast.Ident, sf *srcFile) []string {
	if sf.unresolved[x] && !sf.pd.solid[sf.f.Name.Name][x.Name] && types.Universe.Lookup(x.Name) == nil {
		return sf.dots
	}
	return nil
}

// dotCall reports a called name that may be that of a dot import. What is called
// through anything but a name is no identifier the file leaves unresolved, so
// dotted answers for it too.
func (r *reach) dotCall(fun ast.Expr, sf *srcFile) bool {
	id, _ := ast.Unparen(fun).(*ast.Ident)
	return len(r.dotted(id, sf)) > 0
}

// dir is the parsed directory of a package of the module, or nil for any other
// import path. It reads nothing: universe loaded the directory of every import
// of every file it read, or refused, so the directory is already held.
func (r *reach) dir(p string) *pkgDir {
	d := r.s.localDir(p)
	if d == "" {
		return nil
	}
	pd := r.s.dirs[absDir(d)]
	r.s.parse(pd)
	return pd
}

// methods are the functions called name in the directory, and the methods
// called name in the module's packages the file imports.
func (r *reach) methods(name string, sf *srcFile) []fnRef {
	out := append([]fnRef{}, sf.pd.funcs[name]...)
	paths := make([]string, 0, len(sf.imps))
	for _, p := range sf.imps {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range append(paths, sf.dots...) {
		if pd := r.dir(p); pd != nil && pd != sf.pd {
			for _, fn := range pd.funcs[name] {
				if fn.fd.Recv != nil {
					out = append(out, fn)
				}
			}
		}
	}
	return out
}

// run: n is code that runs. It reports whether n reaches a fail-now or an exit.
func (r *reach) run(n ast.Node, sf *srcFile, top ast.Node, depth int) bool {
	if r.seen[n] {
		return false
	}
	r.seen[n] = true
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			found = found || r.selector(x, sf, top, depth)
			return false // its parts were followed by selector
		case *ast.Ident:
			found = found || r.ident(x, sf, top, depth)
		}
		return !found
	})
	return found
}

func (r *reach) body(fn fnRef, depth int) bool {
	return fn.fd.Body != nil && r.run(fn.fd.Body, fn.sf, fn.fd, depth+1)
}

func (r *reach) selector(x *ast.SelectorExpr, sf *srcFile, top ast.Node, depth int) bool {
	name := x.Sel.Name
	if id, ok := x.X.(*ast.Ident); ok {
		if p, isImport := sf.imps[id.Name]; isImport {
			return r.imported(p, name, depth)
		}
	}
	if (goexiters[name] || name == "Require") && !r.s.isField(sf, x) {
		return true
	}
	for _, fn := range r.methods(name, sf) {
		if r.body(fn, depth) {
			return true
		}
	}
	return r.run(x.X, sf, top, depth)
}

// imported judges the name of an imported package. A package of the module is
// followed. A standard package is known by the names that end a goroutine or the
// process. testify's assert does not fail now except by FailNow; its require
// always does. Any other package is not read, and is vouched for only when the
// call is not in the deferred code itself.
func (r *reach) imported(p, name string, depth int) bool {
	if pd := r.dir(p); pd != nil {
		for _, fn := range pd.funcs[name] {
			if fn.fd.Recv == nil && r.body(fn, depth) {
				return true
			}
		}
		for _, v := range pd.vars[name] {
			if r.val(v.e, v.sf, nil, depth+1) {
				return true
			}
		}
		return false
	}
	first, _, _ := strings.Cut(p, "/")
	switch {
	case !strings.Contains(first, "."), p == testifyAssert:
		return goexiters[name]
	case p == testifyRequire:
		return true
	}
	return depth == 0 || goexiters[name]
}

func (r *reach) ident(x *ast.Ident, sf *srcFile, top ast.Node, depth int) bool {
	for _, fn := range sf.pd.funcs[x.Name] {
		if fn.fd.Recv == nil && r.body(fn, depth) {
			return true
		}
	}
	for _, v := range sf.pd.vars[x.Name] {
		if r.val(v.e, v.sf, nil, depth+1) {
			return true
		}
	}
	for _, e := range r.s.bindings(top)[x.Name] {
		if r.val(e, sf, top, depth) {
			return true
		}
	}
	// A name no declaration of the file or of the always-built files of its
	// package explains, in a file with dot imports, is a name of one of them.
	for _, p := range r.dotted(x, sf) {
		if r.imported(p, x.Name, depth) {
			return true
		}
	}
	return false
}

// bindings are the values bound to each name inside one top-level declaration,
// whatever the scope: `fail := func() {...}`, `var exit = os.Exit`, a range.
func (s *recScan) bindings(top ast.Node) map[string][]ast.Expr {
	if top == nil {
		return nil
	}
	if m, ok := s.binds[top]; ok {
		return m
	}
	m := map[string][]ast.Expr{}
	bind := func(lhs ast.Expr, values ...ast.Expr) {
		if id, ok := lhs.(*ast.Ident); ok {
			m[id.Name] = append(m[id.Name], values...)
		}
	}
	ast.Inspect(top, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			for i, l := range x.Lhs {
				bind(l, pick(x.Rhs, i, len(x.Lhs))...)
			}
		case *ast.ValueSpec:
			for i, id := range x.Names {
				bind(id, pick(x.Values, i, len(x.Names))...)
			}
		case *ast.RangeStmt:
			if x.Key != nil {
				bind(x.Key, x.X)
			}
			if x.Value != nil {
				bind(x.Value, x.X)
			}
		}
		return true
	})
	s.binds[top] = m
	return m
}

// moduleOf finds the go.mod at or above dir: its directory and module path. No
// go.mod at all is "" (the directory is read alone). A go.mod whose module path
// cannot be read is an error: no package of the module could be told. A source
// that cannot look above its own root (a commit) refuses there instead of
// answering "absent", so "no module" is said only by a source that read every
// directory up to the root of the file system.
func moduleOf(src scanSource, dir string) (root, mod string, err error) {
	for d, prev := absDir(dir), ""; d != prev; d, prev = filepath.Dir(d), d {
		p := filepath.Join(d, "go.mod")
		body, err := src.read(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", "", err
		}
		mod, ok := modulePath(string(body))
		if !ok {
			return "", "", fmt.Errorf("%s: no module path this scan can read (`module path` or `module ( path )`): "+
				"it cannot tell the packages of the module, so it does not answer", p)
		}
		return d, mod, nil
	}
	return "", "", nil
}

// modLines cuts a go.mod into its lines of tokens, the way the lexer of the go
// command does (cmd/vendor/golang.org/x/mod/modfile/read.go, readToken): a space
// is ' ', '\t' or '\r' and nothing else; `//` runs to the end of the line; each
// of ( ) [ ] { } , is a token of its own, with or without a space before it; a
// string opened by " or ` ends on its line. What that lexer refuses (a /* */
// comment, a string left open, a character that is no identifier) is refused
// here, and so is a backslash inside a string: the scan reads a go.mod the
// toolchain reads the same way, or it does not answer.
func modLines(body string) (lines [][]string, ok bool) {
	var cur []string
	for i := 0; i < len(body); {
		c := body[i]
		switch {
		case c == '\n':
			lines, cur = append(lines, cur), nil
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case strings.HasPrefix(body[i:], "//"):
			for i < len(body) && body[i] != '\n' {
				i++
			}
		case strings.ContainsRune("()[]{},", rune(c)):
			cur = append(cur, string(c))
			i++
		case c == '"' || c == '`':
			end := strings.IndexAny(body[i+1:], string(c)+"\n\\")
			if end < 0 || body[i+1+end] != c {
				return nil, false
			}
			cur = append(cur, body[i:i+end+2])
			i += end + 2
		default:
			j := i
			for j < len(body) && !strings.HasPrefix(body[j:], "//") {
				if strings.HasPrefix(body[j:], "/*") {
					return nil, false
				}
				r, size := utf8.DecodeRuneInString(body[j:])
				if strings.ContainsRune(" \t\r\n()[]{},", r) {
					break
				}
				// A space the lexer does not know (\v, \f, U+00A0) is not printable
				// (unicode.IsPrint holds for one space, U+0020): it is refused as the
				// lexer refuses it, here and not after the word, so every turn of the
				// outer loop consumes at least one byte.
				if !unicode.IsPrint(r) || r == utf8.RuneError {
					return nil, false
				}
				j += size
			}
			cur = append(cur, body[i:j])
			i = j
		}
	}
	return append(lines, cur), true
}

// modulePath reads the module directive of a go.mod, in its line form and in
// its block form (modfile/read.go, parseStmt: a block is opened by a `(` that
// ends its line and closed by a `)` alone on its line; `( )` at the end of a
// line is an empty block). There must be exactly one. A parenthesis anywhere
// else, a block left open and a module block that is not one path are refused:
// the toolchain reads some of them, and this scan will not guess which line
// they make the module directive.
func modulePath(body string) (mod string, found bool) {
	// A go.mod modLines refuses has no lines, so no module directive is found
	// in it: the refusal needs no second check here.
	lines, _ := modLines(body)
	parens := func(t []string) int {
		n := 0
		for _, w := range t {
			if w == "(" || w == ")" {
				n++
			}
		}
		return n
	}
	one := func(t []string) bool {
		if found || len(t) != 1 {
			return false
		}
		mod, found = unquoteModule(t[0])
		return found
	}
	for k := 0; k < len(lines); k++ {
		t := lines[k]
		n := len(t)
		switch {
		case n == 0:
		case parens(t) == 0:
			if t[0] == "module" && !one(t[1:]) {
				return "", false
			}
		case n >= 3 && parens(t) == 2 && t[n-2] == "(" && t[n-1] == ")" && t[0] != "module":
			// An empty block of another directive.
		case n >= 2 && parens(t) == 1 && t[n-1] == "(":
			isMod, closed := t[0] == "module", false
			if isMod && n != 2 {
				return "", false
			}
			for k++; k < len(lines) && !closed; k++ {
				u := lines[k]
				switch {
				case len(u) == 0:
				case len(u) == 1 && u[0] == ")":
					closed = true
				case parens(u) != 0, isMod && !one(u):
					return "", false
				}
			}
			k--
			if !closed || isMod && !found {
				return "", false
			}
		default:
			return "", false
		}
	}
	return mod, found
}

// unquoteModule is the module path a token spells: the token itself, or the
// string it quotes. An empty path is none.
func unquoteModule(w string) (string, bool) {
	if strings.HasPrefix(w, `"`) || strings.HasPrefix(w, "`") {
		u, err := strconv.Unquote(w)
		return u, err == nil && u != ""
	}
	return w, true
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
// not the working tree. The tree is listed once (mode, type and size of every
// path), and every read is checked against it: a path that is not a regular
// file (a symbolic link named go.mod) or is over the size bound is refused,
// never read.
func gitSource(root string) scanSource {
	type entry struct {
		mode, kind string
		size       int64
	}
	var idx map[string]entry
	index := func() (map[string]entry, error) {
		if idx != nil {
			return idx, nil
		}
		out, err := gitOut(root, "ls-tree", "-r", "-t", "-l", "-z", "HEAD")
		if err != nil {
			return nil, err
		}
		m := map[string]entry{}
		// folded: the directories and .go files by their name in one case. Two
		// that differ by case only are one on a file system that folds case
		// (the default on macOS and Windows): the go command builds there a
		// directory the commit holds as two, so this scan reads neither.
		folded := map[string]string{}
		for _, rec := range strings.Split(string(out), "\x00") {
			meta, name, _ := strings.Cut(rec, "\t")
			if f := strings.Fields(meta); len(f) == 4 {
				size, _ := strconv.ParseInt(f[3], 10, 64)
				m[name] = entry{f[0], f[1], size}
				if f[1] != "tree" && !strings.HasSuffix(name, ".go") {
					continue
				}
				low := strings.ToLower(name)
				if other, twice := folded[low]; twice {
					return nil, fmt.Errorf("the commit of %s holds %s and %s, which differ by case only: a file system that folds case "+
						"builds them as one, so the recover() scan does not answer", root, other, name)
				}
				folded[low] = name
			}
		}
		idx = m
		return idx, nil
	}
	// rel is a path inside the commit. A path outside the repository is not
	// "absent": the commit says nothing about it, so no reader may conclude
	// from it (that no go.mod is above the directory, that a directory is empty).
	rel := func(p string) (string, error) {
		r, err := filepath.Rel(root, p)
		if r = filepath.ToSlash(r); err != nil || r == ".." || strings.HasPrefix(r, "../") {
			return "", fmt.Errorf("%s is outside the repository at %s: the commit does not hold it, and the recover() scan "+
				"does not read the working tree in its place, so it does not answer", p, root)
		}
		return r, nil
	}
	// through refuses a directory the commit does not hold as a directory: r or
	// one of the directories above it is a symbolic link, a submodule or a file.
	// The toolchain reads the working tree THROUGH a link; the commit holds
	// nothing below one, and "no file there" would read as "nothing to report".
	through := func(m map[string]entry, r string) error {
		for a := r; a != "."; a = path.Dir(a) { // r is relative: its last parent is "."
			if e, ok := m[a]; ok && e.kind != "tree" {
				return fmt.Errorf("%s is not a directory in the commit (mode %s): the recover() scan cannot read through it, "+
					"so it does not answer for %s", filepath.Join(root, filepath.FromSlash(a)), e.mode, filepath.Join(root, filepath.FromSlash(r)))
			}
		}
		return nil
	}
	return scanSource{
		list: func(dir string) ([]goEntry, error) {
			r, err := rel(dir)
			if err != nil {
				return nil, err
			}
			m, err := index()
			if err != nil {
				return nil, err
			}
			if err := through(m, r); err != nil {
				return nil, err
			}
			// A directory the commit does not hold is not an empty one: an import
			// that names it in another case is built where the file system folds
			// case, and "no file there" would read as "nothing to report".
			if _, held := m[r]; !held && r != "." {
				return nil, fmt.Errorf("%s is not a directory of the commit (its name is compared byte for byte, case included): "+
					"the recover() scan cannot read it, so it does not answer", dir)
			}
			var es []goEntry
			for name, e := range m {
				if strings.HasSuffix(name, ".go") && path.Dir(name) == r {
					es = append(es, goEntry{path.Base(name), e.mode == "100644" || e.mode == "100755", e.kind == "tree", e.size})
				}
			}
			sort.Slice(es, func(i, j int) bool { return es[i].name < es[j].name })
			return es, nil
		},
		read: func(p string) ([]byte, error) {
			r, err := rel(p)
			if err != nil {
				return nil, err
			}
			m, err := index()
			if err != nil {
				return nil, err
			}
			if err := through(m, path.Dir(r)); err != nil {
				return nil, err
			}
			e, ok := m[r]
			if !ok {
				return nil, fs.ErrNotExist
			}
			if e.mode != "100644" && e.mode != "100755" {
				return nil, fmt.Errorf("%s is not a regular file in the commit (mode %s): the recover() scan will not open it", p, e.mode)
			}
			if e.size > maxGoFileSize {
				return nil, fmt.Errorf("%s: %d bytes, more than the %d the recover() scan reads", p, e.size, maxGoFileSize)
			}
			return gitOut(root, "show", "HEAD:"+r)
		},
		tree: func(modRoot string) ([]string, error) {
			r, err := rel(modRoot)
			if err != nil {
				return nil, err
			}
			m, err := index()
			if err != nil {
				return nil, err
			}
			set := map[string]bool{}
			for name, e := range m {
				d := name
				if e.kind != "tree" {
					d = path.Dir(name)
				}
				below, inside := d, r == "."
				if !inside {
					below, inside = strings.CutPrefix(d+"/", r+"/")
				}
				if !inside {
					continue
				}
				keep, at := true, r
				for _, seg := range strings.Split(strings.Trim(below, "/"), "/") {
					if seg == "" || seg == "." {
						continue
					}
					at = path.Join(at, seg)
					if _, nested := m[at+"/go.mod"]; nested || skippedDir(seg) {
						keep = false
						break
					}
				}
				if keep {
					set[d] = true
				}
			}
			if len(set) > maxScanFiles {
				return nil, tooMuch(modRoot)
			}
			out := make([]string, 0, len(set))
			for d := range set {
				out = append(out, filepath.Join(root, filepath.FromSlash(d)))
			}
			sort.Strings(out)
			return out, nil
		},
	}
}

// goTestBool and goTestValue are the flags of `go test` this tool vouches for
// (`go help build`, `go help testflag`): none of them changes which sources are
// built, which program runs them, or what a panic prints. Every other flag is
// refused: -overlay, -modfile and -C change the sources, -toolexec and -exec the
// programs, -c and -o whether the tests run at all; -gcflags, -ldflags and the
// like are not judged, so they are not vouched for; -json wraps the output lines
// the verdict is read from, and -list runs no test.
var (
	goTestBool = map[string]bool{
		"v": true, "race": true, "short": true, "failfast": true, "cover": true, "benchmem": true,
		"trimpath": true, "fullpath": true, "msan": true, "asan": true, "modcacherw": true, "a": true,
		"buildvcs": true, // `-buildvcs` alone is legal: the next word is not its value
	}
	goTestValue = map[string]bool{
		"count": true, "run": true, "skip": true, "timeout": true, "tags": true, "p": true, "parallel": true,
		"cpu": true, "shuffle": true, "covermode": true, "coverprofile": true, "coverpkg": true, "bench": true,
		"benchtime": true, "vet": true, "mod": true,
	}
	// goEnvKnown are the GO* variables a command may set. GOTRACEBACK is not one:
	// `none` removes the goroutine trace that tells a panic from an assertion.
	// Nor are the variables that say where sources come from (GOWORK, GOPATH,
	// GOMODCACHE, GOPROXY and the like): they are not judged, so not vouched for.
	goEnvKnown = map[string]bool{
		"GOFLAGS": true, "GOENV": true, "GOMAXPROCS": true, "GOGC": true, "GOMEMLIMIT": true, "GODEBUG": true,
		"GOEXPERIMENT": true, "GOTOOLCHAIN": true, "GOCACHE": true, "GOTMPDIR": true, "GOOS": true,
		"GOARCH": true, "GOAMD64": true, "GOARM64": true, "GORACE": true,
	}
)

// unvouched returns the first flag of the go test words that is not in the
// lists, and the words that are not flags: the package patterns. Words after
// -args belong to the test binary and are not read.
func unvouched(words []string) (bad string, patterns []string) {
	for i := 0; i < len(words); i++ {
		w := words[i]
		if w == "-args" || w == "--args" {
			break
		}
		if !strings.HasPrefix(w, "-") {
			patterns = append(patterns, w)
			continue
		}
		name, _, hasValue := strings.Cut(strings.TrimPrefix(strings.TrimLeft(w, "-"), "test."), "=")
		switch {
		case goTestBool[name]:
		case goTestValue[name]:
			if !hasValue {
				i++ // its value is the next word
			}
		default:
			return w, patterns
		}
	}
	return "", patterns
}

// goflagsRefusal returns the first word of a GOFLAGS value that is not a flag
// this tool vouches for. Every word of GOFLAGS is a flag: one that is not
// (`{`, when `go env` answered in another format) is not a reading of it.
func goflagsRefusal(words []string) string {
	for _, w := range words {
		if !strings.HasPrefix(w, "-") {
			return w
		}
		if bad, _ := unvouched([]string{w}); bad != "" {
			return bad
		}
	}
	return ""
}

func flagRefusal(bad, where string) string {
	return bad + " " + where + " is refused: it is not a go test flag this tool vouches for (see goTestBool and " +
		"goTestValue; flags of the test binary go after -args). A flag can change the sources, the programs or " +
		"the output after the recover() scan has read them"
}

func envRefusal(name string) string {
	if strings.HasPrefix(name, "GO") && !goEnvKnown[name] {
		return name + " set by the command is refused: it is not a Go variable this tool vouches for (GOTRACEBACK=none " +
			"removes the goroutine trace that tells a panic from an assertion)"
	}
	return ""
}

// localPattern reports a package pattern that names directories below the one
// the command runs in: `.`, `./x`, `./...`, `./x/...`. An import path, `all`,
// a path through `..` or a wildcard inside an element names packages this tool
// cannot place.
func localPattern(p string) bool {
	if p == "." {
		return true
	}
	rest, ok := strings.CutPrefix(p, "./")
	if !ok {
		return false
	}
	rest = strings.TrimSuffix(rest, "...")
	if rest != "" && !strings.HasSuffix(rest, "/") && strings.HasSuffix(p, "...") {
		return false // ./x... also matches ./xy
	}
	for _, seg := range strings.Split(rest, "/") {
		if seg == ".." || strings.Contains(seg, "...") {
			return false
		}
	}
	return true
}

// buildRefusal reads what build the command will run, and returns the reason it
// cannot vouch for it, or "".
func buildRefusal(cmd []string, runIn string) string {
	why, _ := readCommand(cmd, runIn)
	return why
}

// readCommand is buildRefusal, and the directories whose tests the command
// runs (nil: every directory, the command does not say). The command must be
// `[env K=V...] go test ...`: a shell, a wrapper or a Makefile can set flags
// this tool never sees. The flags are asked of the toolchain (`go env GOFLAGS`)
// under the environment the command will have, so GOFLAGS of the environment,
// of `env`, and of `go env -w` all count.
func readCommand(cmd []string, runIn string) (why string, inScope func(dir string) bool) {
	env := os.Environ()
	var set []string
	if len(cmd) > 0 && cmd[0] == "env" {
		i := 1
		for ; i < len(cmd) && strings.Contains(cmd[i], "=") && !strings.HasPrefix(cmd[i], "-"); i++ {
			env = append(env, cmd[i])
			name, _, _ := strings.Cut(cmd[i], "=")
			set = append(set, name)
		}
		cmd = cmd[i:]
	}
	isOffload := len(cmd) >= 2 && isProgram(cmd[0], "offload") && cmd[1] == "test"
	if !isOffload && (len(cmd) < 2 || !isProgram(cmd[0], "go") || cmd[1] != "test") {
		return "the command is not `[env K=V...] go test ...` or `offload test ...`: a wrapper, a shell or a Makefile " +
			"can set build flags (-overlay swaps files after the scan) that this tool cannot read, so it cannot vouch for what runs. " +
			"The program is named `go` or `offload`, or by the absolute path of the file that name finds", nil
	}
	if slices.Contains(set, "PATH") {
		return "PATH set by the command is refused: it chooses which file `go` is, after this tool has looked for it", nil
	}
	if isOffload {
		why = offloadRefusal(cmd[2:])
	} else {
		// GOFLAGS as the command will have it, read from the variable itself first:
		// `go env` obeys GOFLAGS too (-json changes what it prints), so its output
		// alone is not a reading of it. The last assignment wins, as in os/exec.
		direct := ""
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, "GOFLAGS="); ok {
				direct = v
			}
		}
		// Before any other question to `go`: every other one is answered by the
		// toolchain the command selects, which may be a file of the PATH.
		if why := toolchainRefusal(cmd[0], runIn, env); why != "" {
			return why, nil
		}
		c := exec.Command(cmd[0], "env", "GOFLAGS")
		c.Dir, c.Env = runIn, env
		out, err := c.Output()
		if err != nil {
			return "`go env GOFLAGS` failed (" + err.Error() + "): the build flags cannot be read", nil
		}
		if overlayFlag(cmd, direct+" "+string(out)) {
			return "-overlay in the command or in GOFLAGS is refused: it swaps files after the recover() scan has read them", nil
		}
		for _, flags := range []string{direct, string(out)} {
			if bad := goflagsRefusal(strings.Fields(flags)); bad != "" {
				return flagRefusal(bad, "in GOFLAGS"), nil
			}
		}
		bad, patterns := unvouched(cmd[2:])
		if bad != "" {
			return flagRefusal(bad, "in the command"), nil
		}
		for _, p := range patterns {
			if !localPattern(p) {
				return "the package pattern " + p + " is refused: only `.`, `./dir` and `./dir/...` name packages this tool " +
					"can place in the module the recover() scan reads", nil
			}
		}
		inScope = patternScope(patterns, runIn)
	}
	for _, name := range set {
		if why == "" {
			why = envRefusal(name)
		}
	}
	if why != "" {
		return why, nil
	}
	return "", inScope
}

// toolchainRefusal refuses a command whose go may hand over to a file of the
// PATH. Unless GOTOOLCHAIN is `local`, the go command runs the toolchain that
// GOTOOLCHAIN or the go and toolchain lines of go.mod and go.work select, and
// looks for a file of that name on the PATH before anything else
// (cmd/go/internal/toolchain/select.go: the name starts with `go1` or holds
// `-go1`). Such a file is a wrapper nothing here has read, chosen without a
// word of the command naming it. `go env GOTOOLCHAIN` is the one question the
// go on the PATH always answers itself (same file), so it is the one asked.
// This tool does not work out WHICH name would be selected: any candidate on
// the PATH is refused, and `GOTOOLCHAIN=local` or taking the file away clears it.
func toolchainRefusal(goBin, runIn string, env []string) string {
	c := exec.Command(goBin, "env", "GOTOOLCHAIN")
	c.Dir, c.Env = runIn, env
	out, err := c.Output()
	if err != nil {
		return "`go env GOTOOLCHAIN` failed (" + err.Error() + "): the toolchain the command runs cannot be read"
	}
	setting := strings.TrimSpace(string(out))
	if setting == "local" {
		return ""
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(runIn, dir) // an empty or relative element is read from where the command runs
		}
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "the PATH directory " + dir + " cannot be listed (" + err.Error() + "): with GOTOOLCHAIN=" + setting +
				" the go command may run a toolchain file from it that this tool cannot see. `env GOTOOLCHAIN=local go test ...` clears it"
		}
		for _, e := range entries {
			if n := strings.ToLower(e.Name()); strings.HasPrefix(n, "go1") || strings.Contains(n, "-go1") {
				return filepath.Join(dir, e.Name()) + " is on the PATH and GOTOOLCHAIN is " + setting + ": the go command runs a " +
					"PATH file named after the toolchain it selects (GOTOOLCHAIN, or the go and toolchain lines of go.mod and go.work), " +
					"and that file is not the go this tool vouches for. `env GOTOOLCHAIN=local go test ...` clears it, and so does " +
					"taking the file off the PATH"
			}
		}
	}
	return ""
}

// goos is the system this tool runs on; a variable so that tests read both sides.
var goos = runtime.GOOS

// isProgram reports whether word names the program: the bare name, which the
// PATH resolves, or the absolute path of the very file the PATH finds for it.
// Any other file, whatever it is called, is a wrapper: a script named `go` can
// add a flag to every call but the one this tool asks. `go.exe` is the bare
// name on Windows only: elsewhere the PATH finds another file for it than `go`.
func isProgram(word, name string) bool {
	if word == name || goos == "windows" && word == name+".exe" {
		return true
	}
	if !filepath.IsAbs(word) {
		return false // a relative path is read from the directory the command runs in, not this one
	}
	// A name the PATH does not find, or a file that is not there, has no
	// FileInfo, and os.SameFile answers false for one.
	found, _ := exec.LookPath(name)
	a, _ := os.Stat(found)
	b, _ := os.Stat(word)
	return os.SameFile(a, b)
}

// realDir is the absolute directory with its links resolved, so that two
// spellings of one directory compare equal.
func realDir(dir string) string {
	abs := absDir(dir)
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

// patternScope is the set of directories local patterns name, from runIn.
func patternScope(patterns []string, runIn string) func(dir string) bool {
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	base := realDir(runIn)
	return func(dir string) bool {
		dir = realDir(dir)
		for _, p := range patterns {
			rest, deep := strings.CutSuffix(p, "...")
			d := filepath.Join(base, filepath.FromSlash(rest))
			if dir == d || (deep && strings.HasPrefix(dir, d+string(filepath.Separator))) {
				return true
			}
		}
		return false
	}
}

// runInRefusal refuses a -run-in directory that is not in the module of every
// swept file: the scan reads one module, and the tests of another are not read.
func runInRefusal(guards []guard, runIn string) string {
	want, _, err := moduleOf(diskSource, runIn)
	if err != nil {
		return err.Error()
	}
	for _, g := range guards {
		got, _, err := moduleOf(diskSource, filepath.Dir(filepath.Join(g.dir, g.file)))
		if err != nil {
			return err.Error()
		}
		if realDir(got) != realDir(want) {
			return "-run-in " + runIn + " is not in the module of " + filepath.Join(g.dir, g.file) +
				": the recover() scan reads the tests of one module, and the command would run those of another"
		}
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
// (internal/wire/env.go:17), so the only way to reach a flag is a go test word.
// A forwarded GOFLAGS is refused here too, whatever offload would say, and so is
// a forwarded Go variable outside goEnvKnown. The remote host's files are not
// the ones scanned: that limit is the one of any remote runner.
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
		if name == "env" || name == "pass" {
			forwarded, _, _ := strings.Cut(val, "=")
			if why := envRefusal(forwarded); why != "" {
				return why
			}
		}
	}
	if overlayFlag(words[i:], "") {
		return "-overlay in the go test words is refused: it swaps files after the recover() scan has read them"
	}
	if bad, _ := unvouched(words[i:]); bad != "" {
		return flagRefusal(bad, "in the go test words")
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
