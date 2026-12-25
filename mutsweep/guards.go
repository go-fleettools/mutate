package main

import (
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/printer"
	"go/token"
	"go/types"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-fleettools/mutate/internal/exitset"
)

type config struct {
	dir     string // where the files to mutate are
	runIn   string // where the command runs; often the module root above dir
	files   []string
	only    []target
	timeout time.Duration
	mutate  string
	tally   bool   // count per file and stop, running nothing
	mode    string // what to do to each refusal: modeDelete (the default) or modeBoundary
	sites   string // which sites to visit: sitesRefusals (the default) or sitesAll
	// minFreeMB: refuse to start, and stop, when the disk has less free than this.
	// 0 (the zero value, so a hand-built config) turns the check off.
	minFreeMB int
	// tags are the build tags triage compiles the package's tests with: the ones the
	// sweep's own command uses, since a test behind a tag is a test the command runs
	// and a triage without the tag would not see it.
	tags string
	// unreadExit and caughtExit are -unread-exit and -caught-exit as typed; empty
	// (a hand-built config) means the defaults of internal/exitset.
	unreadExit, caughtExit string
	// scope is the -diff scope, nil for a sweep of whole files.
	scope *diffScope
}

// exitSets reads the two lists, the defaults when empty.
func (c config) exitSets() (caught, unread exitset.Set, err error) {
	unread, uerr := exitset.Parse(c.unreadExit, exitset.DefaultUnread)
	caught, cerr := exitset.Parse(c.caughtExit, exitset.DefaultCaught)
	if err := errors.Join(uerr, cerr); err != nil {
		return nil, nil, err
	}
	if n := exitset.Overlap(caught, unread); n != 0 {
		return nil, nil, fmt.Errorf("exit status %d is in both -caught-exit and -unread-exit", n)
	}
	for _, n := range sortedInts(caught) {
		if exitset.Suspect(n) {
			return nil, nil, fmt.Errorf("-caught-exit holds %d, a status runners use for infrastructure (64-78, 126 and above), "+
				"so a failed host would be filed as a caught mutant; read it as UNREAD instead", n)
		}
	}
	return caught, unread, nil
}

const (
	modeDelete   = "delete"
	modeBoundary = "boundary"

	sitesRefusals = "refusals"
	sitesAll      = "all"
)

func (c config) boundary() bool { return c.mode == modeBoundary }

// allSites is whether -sites all was asked for (#21).
func (c config) allSites() bool { return c.sites == sitesAll }

// noun is what a sweep counts: a refusal is deleted, a comparison is moved.
func (c config) noun() string {
	if c.boundary() {
		return "comparisons"
	}
	return "refusals"
}

// flipped is the boundary mutation of a comparison operator: the same test one
// step to the other side of the edge. Equality is not a boundary.
var flipped = map[token.Token]string{
	token.LSS: "<=", token.LEQ: "<", token.GTR: ">=", token.GEQ: ">",
}

// target names one refusal the way a report prints it: the file as -files
// spells it, and the line the guard starts on.
type target struct {
	file string
	line int
}

func (t target) String() string { return fmt.Sprintf("%s:%d", t.file, t.line) }

// guard is one `if` that refuses something: the exact bytes to delete, and
// enough to name it in a report.
type guard struct {
	dir  string // the -dir it was found in
	file string // its name within that directory
	line int
	// end is the last line of the site's span (the whole `if` statement for a
	// refusal); 0 in a hand-built guard, which then spans its line alone.
	end  int
	cond string
	// from and to are what mutate replaces. from is the guard, widened with
	// preceding source until it occurs exactly once in the file, because two
	// guards in one file often have IDENTICAL text -- `if used <= 0 { return
	// ..., false }` twice in a decoder is ordinary -- and mutate rightly
	// refuses an ambiguous replacement. Without the widening those guards are
	// reported as "not a mutant", which is wrong: they are mutable, they are
	// just not addressable by their own text. Validating against a sweep whose
	// answer was already known is what surfaced it; it had silently dropped two
	// real survivors.
	from, to string
	// altFrom and altTo are the fallback mutation, used when deleting the `if`
	// does not compile (a variable used only in its condition is left unused):
	// the condition replaced by `false && (C)`. Empty when from/to already is it.
	altFrom, altTo string
	// alt names the fallback mutation in a report; "" is `false && (C)`.
	alt string
	// kind is "" for the refusals every sweep visits, and for the sites of
	// -sites all (#21) one of loop, branch, return=true, return=false.
	kind string
	// mustJudge: when its only mutation does not compile the guard is NOT JUDGED,
	// not "not a mutant": a refusal of the switch's `default` that returns the zero
	// value of every result (#91).
	mustJudge bool
	// remedy is what a NOT JUDGED report says to do about the guard, "" for none.
	remedy string
	// maybeFrom and maybeTo are the fallback of a default that MAY already return the
	// zero (see zeroDefaultUnknown): the zero in place of its body. A test that kills it
	// proves the default observably non-zero, so it is run FIRST and a kill is caught; one
	// that survives is ambiguous (the default was the zero, or nothing asserts it) and the
	// guard is then NOT JUDGED, with the remedy. Empty for every other guard.
	maybeFrom, maybeTo string
	// caseKey is what finds the clause of a switch again from its guard (see
	// caseGuard.key); "" for the guard of an `if`.
	caseKey string
	// swLine is the line of the switch a clause guard belongs to, and dflt says it is
	// the `default`: its condition is the negation of every other clause's, so the
	// push changed it when it changed any of them (#91 N3).
	swLine int
	// swEnd is the last line of that switch: a change anywhere from swLine to swEnd,
	// a neighbour that is no guard, the tag, the init statement, is a change to what
	// the default refuses (#91 F3).
	swEnd int
	dflt  bool
}

func parse(argv []string, stderr io.Writer) (config, []string, int) {
	fs := flag.NewFlagSet("mutsweep", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var cfg config
	fs.StringVar(&cfg.dir, "dir", ".", "the directory holding the files to sweep. Its *_test.go files, those of the\n"+
		"module's packages that reach it and that the command runs, and the test-helper\n"+
		"packages they import must not stop a panic: recover(), testify or gomega\n"+
		"Panics/NotPanics/Panic, a defer or t.Cleanup that reaches Fatal/Skip/Goexit/os.Exit. It turns a panic\n"+
		"kill into an assertion kill, so \"caught\" could not be trusted: the sweep is refused,\n"+
		"naming file:line, unless the line carries the comment // mutsweep:recover-ok <reason>")
	fs.StringVar(&cfg.runIn, "run-in", "", "where to run the command; default is -dir.\n"+
		"Give the MODULE ROOT when sweeping a subpackage: `go test ./...` run inside the\n"+
		"subpackage cannot see a test that lives above it, and a guard those tests hold\n"+
		"would be reported as surviving")
	files := fs.String("files", "", "comma-separated files to sweep; default is every non-test .go in -dir")
	only := fs.String("only", "", "comma-separated `file.go:line` refusals to sweep, spelled as a report prints\n"+
		"them. For re-running exactly the survivors of an earlier sweep once tests have\n"+
		"been written for them: one run of the command per target, rather than one per\n"+
		"refusal in the package. A target matching no refusal is an error, because a\n"+
		"sweep that quietly swept nothing reads as a clean one")
	fs.DurationVar(&cfg.timeout, "timeout", 5*time.Minute, "how long one mutant may run before it is called HUNG")
	fs.IntVar(&cfg.minFreeMB, "min-free-mb", 1024, "stop, before each mutant, when the file system of the run directory or\n"+
		"of the temporary directory has fewer than this many MiB free (0 turns it off).\n"+
		"A full disk makes the build fail, and a build that fails reads as a mutant that\n"+
		"does not compile")
	fs.StringVar(&cfg.tags, "tags", "", "build tags for the triage of a survivor, as `go test -tags` takes them.\n"+
		"Default: the -tags of the command when it is a go test. Give them when the\n"+
		"command is a wrapper (go run ./internal/testboth) that passes a tag itself:\n"+
		"a test behind a tag is invisible to a triage built without it.\n"+
		"Caveat: a wrapper that collapses the exit status defeats the unread/caught\n"+
		"classification (mutate reads `go run`'s `exit status N` line, but any other\n"+
		"wrapper that turns a runner's 75 into 1 reads as a failed test)")
	fs.StringVar(&cfg.unreadExit, "unread-exit", exitset.DefaultUnread, "exit statuses of the command that say NOTHING about a mutant\n"+
		"(a remote runner such as `offload test` exits 71-77 when its host is unreachable or\n"+
		"overloaded). Such a mutant is UNREAD, never caught: the sweep exits 5 and files no\n"+
		"record. LIST is `71-77,99`; the default covers sysexits 64-78")
	fs.StringVar(&cfg.caughtExit, "caught-exit", exitset.DefaultCaught, "exit statuses that mean a test FAILED (go test: 1).\n"+
		"Any other non-zero status is UNREAD. Give the status of a runner that is not go test.\n"+
		"64-78 and 126 and above are refused: runners and shells use them for infrastructure")
	fs.StringVar(&cfg.mutate, "mutate-bin", "mutate", "the mutate command to drive")
	fs.StringVar(&cfg.mode, "mutate", modeDelete, "what to do to each refusal: `delete` it (the default), or\n"+
		"`boundary`: move each comparison in a refusal's condition, and in a for\n"+
		"loop's, to the other side of its edge (< to <=, <= to <, > to >=, >= to >).\n"+
		"Deleting a refusal is the wrong mutation for a range guard, whose defects are\n"+
		"off-by-one ones")
	fs.StringVar(&cfg.sites, "sites", sitesRefusals, "which sites to visit: `refusals` (the default: an if whose body ends in a\n"+
		"return, with or without an init clause or an else; or a case or default clause\n"+
		"of an expression switch that ends in a return), or `all`, which adds\n"+
		"[loop] an if whose body ends in continue or break, [branch] every other if\n"+
		"(its condition becomes false && (C)), and [return=true] / [return=false] a\n"+
		"boolean return expression. Off by default because more sites change the count\n"+
		"a record is judged against; -tally lists what a default sweep leaves out")
	fs.BoolVar(&cfg.tally, "tally", false, "count the refusals per FILE and stop, running nothing.\n"+
		"For planning a campaign in chunks, and for checking afterwards that the chunks\n"+
		"covered the package: no command is needed with it")
	diff := fs.String("diff", "", "sweep only the refusals that `base-ref`..HEAD changes: a refusal is kept when\n"+
		"ANY line of its span (the whole if statement) is in a hunk of\n"+
		"git diff -U0 <base-ref>..HEAD, or its file is new there. Combines with -files,\n"+
		"-sites, -mutate and -tally; contradicts -only. The sweep is filed as a PARTIAL\n"+
		"record of just those lines, so the push gate still asks about the others.\n"+
		"Zero refusals in the diff sweeps nothing, says so, and exits 0. The swept\n"+
		"files must be committed: the diff is of commits, the lines are the file's")
	fs.Usage = func() { usage(fs) }
	if err := fs.Parse(argv); err != nil {
		return cfg, nil, 2
	}
	if cfg.sites != sitesRefusals && cfg.sites != sitesAll {
		fmt.Fprintf(stderr, "mutsweep: -sites %q: it is %s or %s\n", cfg.sites, sitesRefusals, sitesAll)
		return cfg, nil, 2
	}
	if cfg.mode != modeDelete && cfg.mode != modeBoundary {
		fmt.Fprintf(stderr, "mutsweep: -mutate %q: it is %s or %s (the mutate COMMAND is now -mutate-bin)\n",
			cfg.mode, modeDelete, modeBoundary)
		return cfg, nil, 2
	}
	if _, _, err := cfg.exitSets(); err != nil {
		fmt.Fprintln(stderr, "mutsweep:", err)
		return cfg, nil, 2
	}
	if *files != "" {
		cfg.files = strings.Split(*files, ",")
	}
	if *only != "" {
		var err error
		if cfg.only, err = parseTargets(*only); err != nil {
			fmt.Fprintln(stderr, "mutsweep:", err)
			return cfg, nil, 2
		}
	}
	if set(fs, "diff") {
		if cfg.only != nil {
			fmt.Fprintln(stderr, "mutsweep: -diff and -only contradict each other: -only names the refusals, -diff chooses them")
			return cfg, nil, 2
		}
		scope, err := resolveDiff(cfg.dir, *diff)
		if err != nil {
			fmt.Fprintln(stderr, "mutsweep:", err)
			return cfg, nil, 2
		}
		cfg.scope = scope
	}
	if cfg.runIn == "" {
		cfg.runIn = cfg.dir
	}
	cmd := fs.Args()
	if len(cmd) == 0 && !cfg.tally {
		// -tally runs nothing, so it needs nothing to run. Every other mode
		// does, and a sweep with no command would report every guard as
		// surviving a suite that was never there.
		fmt.Fprintln(stderr, "usage: mutsweep [-dir D] [-files a.go,b.go] [-only a.go:12,...] [-diff base-ref] [-timeout 5m] -- command...")
		fmt.Fprintln(stderr, "       mutsweep [-dir D] [-files a.go,b.go] [-diff base-ref] -tally")
		return cfg, nil, 2
	}
	if cfg.tags == "" {
		cfg.tags = tagsOf(cmd)
	}
	return cfg, cmd, 0
}

// tagsOf is the value of the last -tags (or --tags) flag in a command line, in
// either spelling (-tags x, -tags=x); empty when there is none.
func tagsOf(cmd []string) string {
	tags := ""
	for i, a := range cmd {
		a = strings.TrimLeft(a, "-")
		switch {
		case a == "tags" && strings.HasPrefix(cmd[i], "-") && i+1 < len(cmd):
			tags = cmd[i+1]
		case strings.HasPrefix(a, "tags=") && strings.HasPrefix(cmd[i], "-"):
			tags = strings.TrimPrefix(a, "tags=")
		}
	}
	return tags
}

// parseTargets reads the -only list. A target it cannot read is an error here
// rather than a target that matches nothing later, so the message names the
// spelling rather than the consequence.
func parseTargets(s string) ([]target, error) {
	var out []target
	for _, field := range strings.Split(s, ",") {
		field = strings.TrimSpace(field)
		at := strings.LastIndexByte(field, ':')
		if at <= 0 || at == len(field)-1 {
			return nil, fmt.Errorf("-only %q: each target is file.go:line", field)
		}
		line, err := strconv.Atoi(field[at+1:])
		if err != nil || line <= 0 {
			return nil, fmt.Errorf("-only %q: %q is not a line number", field, field[at+1:])
		}
		out = append(out, target{file: field[:at], line: line})
	}
	return out, nil
}

// collect finds every refusal guard in the chosen files.
//
// A refusal is an `if` with no initialiser, no else, and a body that ends in a
// return. The initialiser matters: deleting `if err := f(); err != nil { ... }`
// deletes the CALL too, which is a different and larger change than the one
// being reported. A `case` or `default` clause of an expression switch whose body
// is short, has no control flow of its own and ends in a return is a refusal too
// (#90), keyed like the `if` it could be rewritten as; a type switch or a select
// has none. A clause that a `fallthrough` reaches is one too.
// partitionByBuild splits files into the ones the go tool would compile for the
// platform this process is pointed at, and the ones it would not.
//
// It reads GOOS and GOARCH the way the go tool does, through [build.Default],
// so `GOOS=js GOARCH=wasm mutsweep` and `GOOS=js GOARCH=wasm go test` agree
// about which files exist.
func partitionByBuild(dir string, paths []string) (in, excluded []string, err error) {
	ctx := build.Default
	for _, p := range paths {
		full := filepath.Join(dir, p)
		ok, mErr := ctx.MatchFile(filepath.Dir(full), filepath.Base(full))
		if mErr != nil {
			return nil, nil, fmt.Errorf("%s: %w", full, mErr)
		}
		if ok {
			in = append(in, p)
		} else {
			excluded = append(excluded, p)
		}
	}
	return in, excluded, nil
}

// excludedError says what an excluded file means, because the number it would
// otherwise produce is worse than no number.
//
// A file the build leaves out is not compiled by the command, so deleting a
// refusal in it changes nothing the command can see and the suite passes. That
// is reported as SURVIVED -- "nothing covers this" -- when the truth is that
// nothing LOOKED. Measured on go-crdt/collab, whose root holds 286 refusals of
// which 41 are under `js && wasm`: a native sweep of those files invents 41
// survivors, each after a full minute of running a suite that never compiled
// them.
//
// The message names a command that RUNS the tests rather than one that only
// builds them, because the first draft of it suggested `go vet` and that was
// advice leading to a verdict worth nothing: vet compiles the file, so the
// mutant is a mutant, but vet cannot fail for any mutation that still compiles
// -- every refusal comes back SURVIVED in a second. A sweep needs a command
// that can go red.
func excludedError(dir string, excluded []string) error {
	return fmt.Errorf("the %s/%s build excludes %s — a refusal there is not compiled by the command, "+
		"so deleting it changes nothing and every one would be reported as SURVIVED when nothing looked. "+
		"Sweep them with the platform set on BOTH this command and the one it runs, and with a command that "+
		"RUNS the tests rather than one that only builds them (a build-only command cannot go red for a "+
		"mutation that still compiles, so every refusal would survive it), e.g. "+
		"`GOOS=js GOARCH=wasm mutsweep -dir %s -files %s -- go test -exec \"$(go env GOROOT)/lib/wasm/go_js_wasm_exec\" .`",
		build.Default.GOOS, build.Default.GOARCH, strings.Join(excluded, ", "), dir, strings.Join(excluded, ","))
}

// readSource is os.ReadFile behind a name: a file that passes the build check
// and then cannot be read is a race, and no test can arrange one.
var readSource = os.ReadFile

func collect(cfg config) ([]guard, []string, error) {
	g, excluded, _, err := collectGen(cfg)
	return g, excluded, err
}

// isGenerated reports whether src carries Go's generated-code marker
// (https://go.dev/s/generatedcode): a line `// Code generated ... DO NOT EDIT.`
// before the first non-comment text. It is go/ast.IsGenerated, not a regexp, so the
// rule is the standard library's -- a marker after the package clause does not count.
// A file that does not parse is not called generated: the walk reports the error.
func isGenerated(src []byte) bool {
	f, err := parser.ParseFile(token.NewFileSet(), "", src, parser.PackageClauseOnly|parser.ParseComments)
	return err == nil && ast.IsGenerated(f)
}

// collectGen is collect that also returns the generated files it left out. A
// directory sweep skips them -- the generator is tested by its own project -- and
// the caller says so; naming one with -files or -only is an error, because a file
// swept silently or skipped silently reads as a clean sweep.
func collectGen(cfg config) ([]guard, []string, []string, error) {
	paths := cfg.files
	if len(paths) == 0 && len(cfg.only) > 0 {
		// The targets name their files, so there is no reason to parse the rest
		// of the package to throw it away.
		seen := map[string]bool{}
		for _, t := range cfg.only {
			if !seen[t.file] {
				seen[t.file] = true
				paths = append(paths, t.file)
			}
		}
		sort.Strings(paths)
	}
	named := len(paths) > 0
	if len(paths) == 0 {
		entries, err := os.ReadDir(cfg.dir)
		if err != nil {
			return nil, nil, nil, err
		}
		for _, e := range entries {
			n := e.Name()
			if !e.IsDir() && strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
				paths = append(paths, n)
			}
		}
		sort.Strings(paths)
	}

	// Naming a file is a claim about it, so an excluded one named explicitly is
	// an error. A directory sweep is not a claim about every file in it, so
	// those are skipped -- and returned, because skipping them silently is how
	// a campaign comes to believe it covered a package it never compiled.
	paths, excluded, err := partitionByBuild(cfg.dir, paths)
	if err != nil {
		return nil, nil, nil, err
	}
	if named && len(excluded) > 0 {
		return nil, nil, nil, excludedError(cfg.dir, excluded)
	}

	var out []guard
	var generated []string
	for _, p := range paths {
		// Relative to -dir, because the command and mutate both run THERE:
		// a path that is right for this process is wrong for them.
		src, err := readSource(filepath.Join(cfg.dir, p))
		if err != nil {
			return nil, nil, nil, err
		}
		if isGenerated(src) {
			if named {
				return nil, nil, nil, fmt.Errorf("%s is generated code (it carries a `// Code generated ... DO NOT EDIT.` line): "+
					"its generator is tested by its own project and mutsweep does not sweep it", p)
			}
			generated = append(generated, p)
			continue
		}
		found, err := guardsInSites(cfg.dir, p, src, cfg.boundary(), cfg.allSites())
		if err != nil {
			return nil, nil, nil, err
		}
		out = append(out, found...)
	}
	if len(cfg.only) > 0 {
		g, kErr := keepOnly(out, cfg.only)
		if kErr != nil && !cfg.allSites() {
			// ⛔ "Not there" was FALSE for a line the file holds and this mode does
			// not visit (#21): the reader was sent to look for a typo. Say which.
			all := cfg
			all.sites, all.only = sitesAll, nil
			more, _, _ := collect(all) // the walk just succeeded on the same files
			kErr = fmt.Errorf("%w; %s", kErr, elsewhere(more, cfg.only))
		}
		return g, excluded, generated, kErr
	}
	return out, excluded, generated, nil
}

// guardsIn finds the refusals in one file's SOURCE, given as bytes rather than
// read from disk.
//
// ⛔ It takes the bytes because the push gate (hook.go) must judge what a push
// SENDS, which is the committed blob at HEAD, and that is not always the file on
// disk. Reading the working tree there would let an uncommitted edit decide
// whether a commit is covered. There is ONE walk, and the sweep and the gate both
// call it: a second copy written for the gate would be a second definition of
// "a refusal", free to disagree with the one that was actually swept.
func guardsIn(dir, p string, src []byte, boundary bool) ([]guard, error) {
	return guardsInSites(dir, p, src, boundary, false)
}

// elsewhere names the -only targets that are sites of a shape the default walk
// does not visit, so "not there" is never said of a line that is.
func elsewhere(all []guard, want []target) string {
	var held []string
	for _, w := range want {
		for _, g := range all {
			if g.kind != "" && g.file == w.file && g.line == w.line {
				held = append(held, fmt.Sprintf("%s is a %s site", w, g.kind))
				break
			}
		}
	}
	if len(held) == 0 {
		return "none of them is a site of any shape either"
	}
	return strings.Join(held, ", ") + ": mutsweep visits those only with -sites all"
}

// kindOf renders a guard's kind for the report: empty for the original refusals.
func kindOf(kind, cond string) string { return "[" + kind + "] " + cond }

// guardsInSites is guardsIn with the sites of #21 behind all: a refusal that
// ends in continue or break ([loop]), every other if ([branch]) and a boolean
// return expression ([return=true], [return=false]).
func guardsInSites(dir, p string, src []byte, boundary, all bool) ([]guard, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(dir, p), src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	return guardsOfFile(dir, p, fset, f, src, boundary, all, true), nil
}

// guardsInUntyped is guardsIn for a caller that only counts or locates the guards.
func guardsInUntyped(dir, p string, src []byte) ([]guard, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(dir, p), src, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	return guardsOfFile(dir, p, fset, f, src, false, false, false), nil
}

// guardsOfFile is the walk itself, over a file already parsed: the push gate's
// removal check (removed.go) needs the same tree for the functions around the
// guards, and a second parse there would be a second chance to disagree.
//
// typed says whether the type checker may be asked (#91 N3): the walks that read only
// the conditions and the lines of the guards (the removal check, a count) pass false
// and never read the package; the guards they name are the same, only the judgement
// of a default's zero goes without the types.
func guardsOfFile(dir, p string, fset *token.FileSet, f *ast.File, src []byte, boundary, all, typed bool) []guard {
	var out []guard
	// The package is read and checked once for the whole directory, and a file asks
	// for it only when a clause does.
	view := &pkgView{load: func() *types.Info { return typedInfo(dir, p, fset, f, src) }}
	if !typed {
		view = &pkgView{load: func() *types.Info { return nil }}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		// A statement list is not always a BlockStmt: a case in a switch
		// and a comm clause in a select hold bare []ast.Stmt, and a walk
		// that forgets them is blind where it claims to look.
		var list []ast.Stmt
		switch v := n.(type) {
		case *ast.BlockStmt:
			list = v.List
		case *ast.CaseClause:
			list = v.Body
		case *ast.CommClause:
			list = v.Body
		case *ast.SwitchStmt:
			// The clauses that refuse are guards (#90); their bodies are
			// still walked, as those of any case.
			for _, cg := range caseGuards(fset, v) {
				out = append(out, guardsOfCase(dir, p, fset, f, src, cg, boundary, view)...)
			}
			return true
		case *ast.ForStmt:
			// A loop's own condition is an edge too: the walk that stops one
			// element early or late is the off-by-one a table bound hides.
			if boundary && v.Cond != nil {
				out = append(out, boundaries(dir, p, fset, string(src), v.Cond)...)
			}
			return true
		default:
			return true
		}
		for _, stmt := range list {
			if ret, isRet := stmt.(*ast.ReturnStmt); isRet && all {
				out = append(out, returnSites(dir, p, fset, string(src), ret, boundary)...)
				continue
			}
			ifs, ok := stmt.(*ast.IfStmt)
			if !ok {
				continue
			}
			// ⛔⛔ AN `else if` IS NOT AN ELEMENT OF ANY STATEMENT LIST. It lives
			// in the Else field of the `if` before it, so the walk above reaches
			// its BODY (a BlockStmt) and never its CONDITION. The chain is
			// followed here for that reason, and the whole chain is one `for`
			// rather than a recursion so an `else if else if` cannot be the shape
			// that gets forgotten next.
			chained := false
			for cur := ifs; cur != nil; {
				out = append(out, guardsOfIf(dir, p, fset, src, cur, boundary, chained, all)...)
				next, isChain := cur.Else.(*ast.IfStmt)
				if !isChain {
					break
				}
				cur, chained = next, true
			}
		}
		return true
	})
	return out
}

// guardsOfIf is the refusal one `if` is, if it is one: a short body whose last
// statement is a return, which is what makes it a REFUSAL rather than a branch.
//
// ⛔⛔ AN `else` BRANCH USED TO DISQUALIFY IT, and that exclusion was invisible:
// not swept, not counted, not reported, so a package of `if`/`else` guards read
// as a clean sweep. Measured at v0.13.0 against a control file of five shapes,
// which is TestCollectSeesAnIfThatHasAnElseBranch:
//
//	if x > 0 { … }                        enumerated
//	if v, ok := m[k]; ok { … }            enumerated (#29)
//	if x > 10 { … } else if x > 5 { … }   NEITHER condition
//	if x > 3 { … } else { … }             nothing
//	the same two branches with no else    enumerated
//
// The last two are the control: same condition, same branches, differing only
// by the `else`, and only one of them was swept.
//
// ⛔ DELETION IS THE WRONG MUTATION HERE, which is probably why it was excluded:
// deleting `if C { A } else { B }` removes BOTH arms, which is not "the guard
// removed" but "the decision removed", and the suite would go red for a reason
// that says nothing about C. The faithful mutation is the one #29 already added
// for Init clauses — the condition becomes `false && (C)`, every arm stays
// compilable, and the else arm runs unconditionally. So this needed no new
// mutation, only the removal of a skip.
func guardsOfIf(dir, p string, fset *token.FileSet, src []byte, ifs *ast.IfStmt, boundary, chained, all bool) []guard {
	// ⛔ The last statement, or nil for an empty body — and the nil is the point.
	// This used to read `len(List) == 0 || len(List) > 3` followed by an index of
	// `len-1`, which made the emptiness check a refusal NO TEST COULD HOLD: delete
	// it and the next line indexes -1, so the suite goes red with a PANIC rather
	// than with an assertion, and a panic red is luck (the next change that reorders
	// these two lines makes the same mutant survive silently). A nil is not an
	// *ast.ReturnStmt, so an empty body is refused by the test below, by the same
	// sentence that refuses a body that does not end in a return.
	var last ast.Stmt
	if n := len(ifs.Body.List); n > 0 {
		last = ifs.Body.List[n-1]
	}
	kind := ""
	refusal := len(ifs.Body.List) <= 3
	if _, isReturn := last.(*ast.ReturnStmt); refusal && !isReturn {
		// A loop that skips an element is refusing it (#21): continue and break
		// are the refusals of an iteration, as return is of a call.
		if br, isBr := last.(*ast.BranchStmt); all && isBr && (br.Tok == token.CONTINUE || br.Tok == token.BREAK) {
			kind = "loop"
		} else {
			refusal = false
		}
	}
	if !refusal {
		if !all {
			return nil
		}
		kind = "branch"
	}
	if boundary {
		gs := boundaries(dir, p, fset, string(src), ifs.Cond)
		if kind != "" {
			for i := range gs {
				gs[i].kind, gs[i].cond = kind, kindOf(kind, gs[i].cond)
			}
		}
		return gs
	}
	// PositionFor(.., false): a refusal is addressed by its PHYSICAL line, the
	// numbering git diff uses, not the one a //line directive rewrites.
	start := fset.PositionFor(ifs.Pos(), false)
	end := fset.PositionFor(ifs.End(), false)
	text := string(src[start.Offset:end.Offset])
	// Take the newline with it, so deleting the guard does not leave a blank
	// line where it stood and gofmt has nothing to say about the mutant.
	if end.Offset < len(src) && src[end.Offset] == '\n' {
		text += "\n"
	}
	from, to := unique(string(src), start.Offset, start.Offset+len(text))
	var cond strings.Builder
	printer.Fprint(&cond, fset, ifs.Cond)
	g := guard{
		dir:  dir,
		file: p,
		line: start.Line,
		end:  end.Line,
		cond: strings.Join(strings.Fields(cond.String()), " "),
		from: from,
		to:   to,
	}
	// The second mutation: the condition becomes `false && (C)`. The Init
	// statement and every use of its variables stay, so it compiles where
	// deleting the whole `if` leaves them unused; the body is unreachable.
	cs, ce := fset.Position(ifs.Cond.Pos()).Offset, fset.Position(ifs.Cond.End()).Offset
	altFrom, _ := unique(string(src), cs, ce)
	altTo := altFrom[:len(altFrom)-(ce-cs)] + "false && (" + string(src[cs:ce]) + ")"
	// Deleting an if that has an Init clause also deletes a statement that may
	// have effects, and deleting one with an Else deletes the other arm, so in
	// both cases it is not "the guard removed" and only false && (C) is
	// faithful. For a plain `if` deletion stays the primary mutation and this is
	// the fallback for when it does not compile.
	//
	// ⛔ `chained` is the third case and it is NOT implied by the other two: the
	// LAST link of an `else if` chain has neither an Init nor an Else of its own,
	// and deleting its bytes leaves a dangling `} else` that does not compile.
	// Its own test asserted this before the code did — the guard is the else's
	// body, and what disqualifies deletion is being somebody's else, not having
	// one.
	if kind != "" {
		g.kind, g.cond = kind, kindOf(kind, g.cond)
	}
	// A [branch] is not a refusal, so deleting it removes a decision and a
	// statement list, which says nothing about the condition: only false && (C).
	if ifs.Init != nil || ifs.Else != nil || chained || kind == "branch" {
		g.from, g.to = altFrom, altTo
	} else {
		g.altFrom, g.altTo = altFrom, altTo
	}
	return []guard{g}
}

// keepOnly narrows a collection to the named refusals, and refuses a name that
// matched nothing.
//
// The refusal is the point. A -only list is written from an earlier report, and
// the two things that make one stale -- the file edited since, or the line
// mistyped -- both end as a sweep of nothing. mutsweep already refuses an empty
// collection, but it would say the walk is wrong when the walk is right and the
// NAME is wrong, which sends the reader to the wrong place.
func keepOnly(all []guard, want []target) ([]guard, error) {
	found := make(map[target]bool, len(want))
	var out []guard
	for _, g := range all {
		t := target{file: g.file, line: g.line}
		// Every mutation on the line, once: a boundary sweep may hold several
		// comparisons on one line, and a target names the line.
		var hit bool
		for _, w := range want {
			if w == t {
				found[t] = true
				hit = true
			}
		}
		if hit {
			out = append(out, g)
		}
	}
	var missing []string
	for _, w := range want {
		if !found[w] {
			missing = append(missing, w.String())
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("-only named %d refusal(s) that are not there: %s — the file has moved on, or the line is mistyped",
			len(missing), strings.Join(missing, ", "))
	}
	return out, nil
}

// boundaries makes one mutation per comparison in a condition: the operator
// moved to the other side of its edge.
//
// Each is addressed as a deletion is: the text from the operator back to the
// start of as many lines as it takes to occur once in the file, with the same
// text but for the operator as its replacement. The operator itself is the
// span's end, so a `<` is never confused with the `<` of a `<=` elsewhere --
// the widening makes the whole of it unique.
func boundaries(dir, file string, fset *token.FileSet, src string, cond ast.Expr) []guard {
	var out []guard
	ast.Inspect(cond, func(n ast.Node) bool {
		b, ok := n.(*ast.BinaryExpr)
		if !ok {
			return true
		}
		flip, ok := flipped[b.Op]
		if !ok {
			return true
		}
		pos := fset.PositionFor(b.OpPos, false)
		end := pos.Offset + len(b.Op.String())
		from, to := unique(src, pos.Offset, end)
		var c strings.Builder
		printer.Fprint(&c, fset, b)
		out = append(out, guard{
			dir:  dir,
			file: file,
			line: fset.PositionFor(b.Pos(), false).Line,
			end:  fset.PositionFor(b.End(), false).Line,
			cond: fmt.Sprintf("%s  [%s to %s]", strings.Join(strings.Fields(c.String()), " "), b.Op, flip),
			from: from,
			to:   to + flip,
		})
		return true
	})
	return out
}

// returnSites mutates the boolean expressions a return statement hands back:
// each becomes true and false (#21), or, in boundary mode, has its comparisons
// moved. Without type information a boolean expression is one that is
// syntactically a comparison, a && or ||, or a negation.
func returnSites(dir, file string, fset *token.FileSet, src string, ret *ast.ReturnStmt, boundary bool) []guard {
	var out []guard
	for _, e := range ret.Results {
		if !isBool(e) {
			continue
		}
		if boundary {
			gs := boundaries(dir, file, fset, src, e)
			for i := range gs {
				gs[i].kind, gs[i].cond = "return", kindOf("return", gs[i].cond)
			}
			out = append(out, gs...)
			continue
		}
		s, en := fset.PositionFor(e.Pos(), false), fset.PositionFor(e.End(), false)
		from, to := unique(src, s.Offset, en.Offset)
		var c strings.Builder
		printer.Fprint(&c, fset, e)
		for _, v := range []string{"true", "false"} {
			kind := "return=" + v
			out = append(out, guard{
				dir: dir, file: file, line: s.Line, end: en.Line, kind: kind,
				cond: kindOf(kind, strings.Join(strings.Fields(c.String()), " ")),
				from: from, to: to + v,
			})
		}
	}
	return out
}

func isBool(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.ParenExpr:
		return isBool(v.X)
	case *ast.UnaryExpr:
		return v.Op == token.NOT
	case *ast.BinaryExpr:
		switch v.Op {
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ, token.LAND, token.LOR:
			return true
		}
	}
	return false
}

// unique widens a span backwards, a line at a time, until the text it covers
// appears exactly once in the file. It returns what to replace and what to
// replace it with: the same context, minus the guard.
func unique(src string, start, end int) (from, to string) {
	at := start
	for {
		from, to = src[at:end], src[at:start]
		if strings.Count(src, from) == 1 || at == 0 {
			return from, to
		}
		// Back to the start of the previous line.
		prev := strings.LastIndexByte(src[:at-1], '\n')
		if prev < 0 {
			at = 0
			continue
		}
		at = prev + 1
	}
}

// pathFrom names the file as the command's working directory sees it, since
// that is where mutate opens it.
func pathFrom(dir, runIn, file string) string {
	rel, err := filepath.Rel(runIn, filepath.Join(dir, file))
	if err != nil {
		return filepath.Join(dir, file)
	}
	return rel
}

func (g guard) pathFrom(runIn string) string { return pathFrom(g.dir, runIn, g.file) }

// caseGuard is a clause of an expression switch that refuses (#90): `case C:` or
// `default:` whose short body ends in a return, the same shape guardsOfIf asks of an
// `if`. It is keyed like the `if` it can be rewritten from: its cond is C for the
// clause of a switch with no tag, and `tag == C` for one with a tag, so `if C { R }`
// made `case C: R` is the same refusal (removed.go compares cond and body). A clause
// of several values is the `||` of them, each value one of ors. A `default` refuses
// everything the other clauses do not match: its cond is the negation of them.
//
// A type switch has no such condition (its clauses hold types), so it has no guards.
type caseGuard struct {
	clause *ast.CaseClause
	cond   string
	ors    []string
	sw     token.Pos  // the `switch` keyword
	exprs  []ast.Expr // the values of the clause; nil for default
	tagged bool
	// reached is a clause a `fallthrough` of the clause before it enters: its refusal
	// is taken on its own values AND on those of the clause that falls into it, so
	// its values cannot be switched off to disable it, only its body.
	reached bool
	stmt    *ast.SwitchStmt
	line    int    // where the clause starts
	init    string // the switch's init statement, "" when it has none
}

// key names the clause for funcsOf: where it starts, what it asks and the init
// statement of its switch, so two switches that differ only by it are two guards.
func (cg caseGuard) key() string {
	return fmt.Sprint(cg.line, "\x00", cg.cond, "\x00", cg.init)
}

// clauseOrs is the values of cc as conditions: C for a switch with no tag, `tag == C`
// for one with a tag; nil for a default.
func clauseOrs(fset *token.FileSet, sw *ast.SwitchStmt, cc *ast.CaseClause) []string {
	var out []string
	for _, e := range cc.List {
		if sw.Tag == nil {
			out = append(out, norm(fset, e))
		} else {
			out = append(out, norm(fset, sw.Tag)+" == "+norm(fset, e))
		}
	}
	return out
}

// clauseCond is the condition cc of sw is keyed by: the `||` of its values, or for a
// default the negation of every value of the other clauses ("true" when it has none).
// Any clause has one, whether it refuses or not (bodyedit.go finds a kept one by it).
func clauseCond(fset *token.FileSet, sw *ast.SwitchStmt, cc *ast.CaseClause) string {
	if cc.List != nil {
		return strings.Join(clauseOrs(fset, sw, cc), " || ")
	}
	var others []string
	for _, s := range sw.Body.List {
		others = append(others, clauseOrs(fset, sw, s.(*ast.CaseClause))...)
	}
	if len(others) == 0 {
		return "true"
	}
	return "!(" + strings.Join(others, " || ") + ")"
}

// caseGuards is the refusing clauses of sw.
func caseGuards(fset *token.FileSet, sw *ast.SwitchStmt) []caseGuard {
	conds := func(cc *ast.CaseClause) []string { return clauseOrs(fset, sw, cc) }
	var out []caseGuard
	fell := false
	for _, s := range sw.Body.List {
		cc := s.(*ast.CaseClause)
		// A clause a `fallthrough` reaches is a guard like any other, keyed by its
		// own values (a base that held it as a clause of its own is matched); the
		// sweep disables its body, for its values are not the only way in.
		reached := fell
		fell = fallsThrough(cc)
		if n := len(cc.Body); n == 0 || n > 3 {
			continue
		}
		if _, isReturn := cc.Body[len(cc.Body)-1].(*ast.ReturnStmt); !isReturn {
			continue
		}
		// A clause whose body has an `if` that can leave it (a return, break,
		// continue or goto) is a branch, not a refusal: that nested `if` is the
		// guard, and the clause only carries it to a return (collect_test: `case 1:
		// if kind > 9 { return err }; return nil` is one guard, not two). An `if`
		// that leaves nothing, a log line, does not make the clause one. guardsOfIf
		// has no such rule, so `L: switch { case a: if b { break L }; return errBad }`
		// is no guard while the same code written as an `if` is: the asymmetry is
		// pinned by a test, for it errs toward fewer mutants.
		branching := false
		for _, st := range cc.Body[:len(cc.Body)-1] {
			if ifs, isIf := st.(*ast.IfStmt); isIf && leaves(ifs) {
				branching = true
			}
		}
		if branching {
			continue
		}
		cg := caseGuard{clause: cc, sw: sw.Switch, ors: conds(cc), exprs: cc.List, tagged: sw.Tag != nil, reached: reached,
			stmt: sw, line: fset.PositionFor(cc.Pos(), false).Line}
		if sw.Init != nil {
			cg.init = norm(fset, sw.Init)
		}
		cg.cond = clauseCond(fset, sw, cc)
		if cc.List == nil {
			cg.ors = []string{cg.cond}
		}
		out = append(out, cg)
	}
	return out
}

// resultsAt is the results of the innermost function (declaration or literal) of f
// whose body holds pos; nil when it returns nothing.
func resultsAt(f *ast.File, pos token.Pos) *ast.FieldList {
	var res *ast.FieldList
	ast.Inspect(f, func(n ast.Node) bool {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			if fn.Body != nil && fn.Body.Pos() <= pos && pos < fn.Body.End() {
				res = fn.Type.Results
			}
		case *ast.FuncLit:
			if fn.Body.Pos() <= pos && pos < fn.Body.End() {
				res = fn.Type.Results
			}
		}
		return true
	})
	return res
}

// leaves says whether n holds a statement that can leave the clause it sits in: a
// return, break, continue or goto outside any function literal (whose own return
// leaves nothing).
func leaves(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(x ast.Node) bool {
		switch s := x.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			found = true
		case *ast.BranchStmt:
			found = found || s.Tok != token.FALLTHROUGH
		}
		return !found
	})
	return found
}

// fallsThrough says whether the clause ends in a `fallthrough`.
func fallsThrough(cc *ast.CaseClause) bool {
	if len(cc.Body) == 0 {
		return false
	}
	br, ok := cc.Body[len(cc.Body)-1].(*ast.BranchStmt)
	return ok && br.Tok == token.FALLTHROUGH
}

// neverFires is a tagless clause none of whose values can be true (`case false:`),
// which refuses nothing, as an `if false` refuses nothing.
func (cg caseGuard) neverFires() bool {
	if cg.tagged || len(cg.exprs) == 0 {
		return false
	}
	for _, e := range cg.exprs {
		if !alwaysFalse(e) {
			return false
		}
	}
	return true
}

// block is the clause's body as the block an `if` would hold, over a copy of src in
// which the colon is a `{` and a `}` follows the last statement: what bodyTokens and
// bodyShape read, so `case C: return R` and `if C { return R }` have the same body.
func (cg caseGuard) block(fset *token.FileSet, src []byte) (*ast.BlockStmt, []byte) {
	last := cg.clause.Body[len(cg.clause.Body)-1]
	colon, end := fset.Position(cg.clause.Colon).Offset, fset.Position(last.End()).Offset
	text := append(append(append([]byte{}, src[:colon]...), '{'), src[colon+1:end]...)
	text = append(text, '\n', '}')
	return &ast.BlockStmt{Lbrace: cg.clause.Colon, List: cg.clause.Body, Rbrace: last.End() + 1}, text
}

// basicTypes are the predeclared types whose zero value a literal `0`, `""` or
// `false` is.
var basicTypes = map[string]bool{
	"bool": true, "string": true, "int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true, "uintptr": true,
	"byte": true, "rune": true, "float32": true, "float64": true,
}

// zeroReturn says whether the clause is nothing but a return of the zero value of
// every result of its function (res): `return nil`, `return false, nil`, `return`
// where nothing is named. Disabling such a clause changes nothing it does.
//
// The clause is one caseGuards admits, so it ends in a return: a bare return of
// named results has no value for each result, which the count below refuses.
func zeroReturn(cc *ast.CaseClause, res *ast.FieldList) bool {
	if len(cc.Body) != 1 {
		return false
	}
	ret := cc.Body[0].(*ast.ReturnStmt)
	var types []ast.Expr
	if res != nil {
		for _, fld := range res.List {
			for range max(1, len(fld.Names)) {
				types = append(types, fld.Type)
			}
		}
	}
	if len(ret.Results) != len(types) {
		return false
	}
	for i, e := range ret.Results {
		if !zeroResult(e) {
			return false
		}
		if id, isNil := e.(*ast.Ident); isNil && id.Name == "nil" {
			continue
		}
		// A literal is the zero value of a basic type only, not of an interface.
		if id, isIdent := types[i].(*ast.Ident); !isIdent || !basicTypes[id.Name] {
			return false
		}
	}
	return true
}

// fnResult is one result of a function: the type as written and as the checker has it
// (the invalid type where it could not resolve it: a type declared in another file, an
// import).
type fnResult struct {
	expr ast.Expr
	typ  types.Type
}

// resultsOf is the results of a function, one per name, read through the type
// checker over the file alone.
func resultsOf(fset *token.FileSet, f *ast.File, res *ast.FieldList) []fnResult {
	if res == nil { // a function with no result has none
		return nil
	}
	return resultsIn(res, checkedInfo(f.Name.Name, fset, []*ast.File{f}))
}

// resultsIn is resultsOf over what the checker recorded (nil: nothing resolved).
func resultsIn(res *ast.FieldList, info *types.Info) []fnResult {
	var out []fnResult
	if res != nil {
		for _, fld := range res.List {
			// The invalid type stands for one the checker could not resolve, so that
			// no result has a nil type and every reader meets a Basic with no
			// information, which has no zero literal and no non-zero value.
			t := types.Type(types.Typ[types.Invalid])
			var tv types.TypeAndValue
			if info != nil {
				tv = info.Types[fld.Type]
			}
			if tv.IsType() && tv.Type.Underlying() != types.Typ[types.Invalid] {
				t = tv.Type
			}
			for range max(1, len(fld.Names)) {
				out = append(out, fnResult{fld.Type, t})
			}
		}
	}
	return out
}

// noQualifier spells a type without its package: the types the checker resolves are
// the package's own, imports being unresolved.
func noQualifier(*types.Package) string { return "" }

// isBasic says whether t is a type with a basic underlying type.
func isBasic(t types.Type) bool {
	_, ok := t.Underlying().(*types.Basic)
	return ok
}

// zeroLiteral is a literal that is the zero value of t, "" where none can be spelled
// (a struct, an array, a type parameter, a type the checker did not resolve).
func zeroLiteral(t types.Type) string {
	if t == nil { // a result nobody gave a type: the zero fnResult
		return ""
	}
	if _, generic := t.(*types.TypeParam); generic {
		return ""
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			return "false"
		case u.Info()&types.IsString != 0:
			return `""`
		case u.Info()&types.IsNumeric != 0:
			return "0"
		}
	case *types.Pointer, *types.Slice, *types.Map, *types.Chan, *types.Signature, *types.Interface:
		return "nil"
	}
	return ""
}

// nonZeroResults is the values of a return of the zero value of every result (ret),
// with each one that has a spellable non-zero value replaced by it, nil where none has.
func nonZeroResults(fset *token.FileSet, f *ast.File, src []byte, res *ast.FieldList, ret *ast.ReturnStmt) []string {
	var info *types.Info
	if res != nil {
		info = checkedInfo(f.Name.Name, fset, []*ast.File{f})
	}
	return altResults(fset, src, resultsIn(res, info), ret, info, func(int, string) string { return "" })
}

// altResults is nonZeroResults over results already read, with the type checker's
// view of the package (nil: none) and a way to name another value of a result that
// has no literal. Per result: a zero constant becomes a literal of its kind that is
// not zero, whatever its type is and wherever it is declared; any other result
// becomes the value of its type that nonZeroLiteral spells, or what other(i, own)
// gives; and what none of them can change stays as written.
func altResults(fset *token.FileSet, src []byte, rs []fnResult, ret *ast.ReturnStmt, info *types.Info, other func(int, string) string) []string {
	text := func(n ast.Node) string {
		return string(src[fset.Position(n.Pos()).Offset:fset.Position(n.End()).Offset])
	}
	var vals []string
	changed := false
	for i, r := range rs {
		v := text(ret.Results[i])
		nz := constAlt(ret.Results[i], info)
		if nz == "" {
			nz = nonZeroLiteral(r, text)
		}
		if nz == "" && staticZero(ret.Results[i], r, info) {
			nz = other(i, v)
		}
		if nz != "" {
			v, changed = nz, true
		}
		vals = append(vals, v)
	}
	if !changed {
		return nil
	}
	return vals
}

// nonZeroLiteral is a value of the type of r that is not its zero value and that needs
// no import, "" where none can be spelled: true, a string, 1, a non-nil error, an
// empty slice or map, a new pointer. A test that reaches the zero default and asserts
// the result tells it from the zero.
func nonZeroLiteral(r fnResult, text func(ast.Node) string) string {
	if r.typ == nil { // a result nobody gave a type: the zero fnResult
		return ""
	}
	// A type parameter's underlying type is its constraint: `any` would take the
	// empty-interface value below, which a T cannot hold.
	if _, generic := r.typ.(*types.TypeParam); generic {
		return ""
	}
	switch u := r.typ.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			// Spelled so that a local named `true` cannot take its place (#91 F2c).
			return "1 == 1"
		case u.Info()&types.IsString != 0:
			return `"mutsweep"`
		case u.Info()&types.IsNumeric != 0:
			return "1"
		}
	case *types.Interface:
		if u.Empty() {
			return "struct{}{}"
		}
		if types.Identical(r.typ, types.Universe.Lookup("error").Type()) {
			return "struct{ error }{}"
		}
	case *types.Slice:
		// One element: an empty slice is one a `len(x) == 0` assertion cannot tell
		// from the nil it replaces (#91 F2b).
		return "make(" + text(r.expr) + ", 1)"
	case *types.Map:
		// One entry, of the zero key and the zero value: a map of no entry is nil's
		// twin to a `len` assertion. A type the checker did not resolve is spelled
		// "invalid type", which no mutant can hold.
		k, v := types.TypeString(u.Key(), noQualifier), types.TypeString(u.Elem(), noQualifier)
		if !strings.Contains(k+v, "invalid type") {
			return text(r.expr) + "{*new(" + k + "): *new(" + v + ")}"
		}
	case *types.Struct:
		for i := range u.NumFields() {
			if fl := u.Field(i); !fl.Embedded() && isBasic(fl.Type()) {
				if lit := nonZeroLiteral(fnResult{typ: fl.Type()}, text); lit != "" {
					return text(r.expr) + "{" + fl.Name() + ": " + lit + "}"
				}
			}
		}
	case *types.Array:
		if u.Len() > 0 && isBasic(u.Elem()) {
			if lit := nonZeroLiteral(fnResult{typ: u.Elem()}, text); lit != "" {
				return text(r.expr) + "{" + lit + "}"
			}
		}
	case *types.Pointer:
		if star, ok := r.expr.(*ast.StarExpr); ok {
			return "new(" + text(star.X) + ")"
		}
	}
	return ""
}

// takenOut is the span (cs, ce) of src and its replacement that take a zero-returning
// clause out of its switch, keeping what it used in dead code ahead of the switch:
//   - the switch's init statement is hoisted into a block around both, so a value that
//     uses a variable it declares stays in scope, and `_ =` keeps the variable used;
//   - a label stays on the switch, so a `break L` still has its target;
//   - a clause that is the last one, reached by a `fallthrough`, loses that
//     statement from the clause before it, which could not end the switch.
//
// start and end are the clause's offsets (end past its newline).
func takenOut(fset *token.FileSet, f *ast.File, src []byte, cg caseGuard, body string, vals []string, start, end int) (cs, ce int, repl string) {
	off := func(p token.Pos) int { return fset.PositionFor(p, false).Offset }
	sw := cg.stmt
	cs, ce = off(sw.Pos()), end
	swOff, lbrace := cs, off(sw.Body.Lbrace)
	ast.Inspect(f, func(n ast.Node) bool {
		if l, ok := n.(*ast.LabeledStmt); ok && l.Stmt == sw {
			cs = off(l.Pos())
		}
		return true
	})
	clauses := sw.Body.List
	inner := string(src[lbrace+1 : start])
	if last := len(clauses) - 1; last > 0 && clauses[last] == cg.clause && fallsThrough(clauses[last-1].(*ast.CaseClause)) {
		prev := clauses[last-1].(*ast.CaseClause)
		ft := prev.Body[len(prev.Body)-1]
		inner = string(src[lbrace+1:off(ft.Pos())]) + string(src[off(ft.End()):start])
	}
	dead := "if false { " + body + "; _ = []any{" + strings.Join(vals, ", ") + "} }; "
	initText, keep := "", ""
	if sw.Init != nil {
		initText = string(src[off(sw.Init.Pos()):off(sw.Init.End())]) + "; "
		if as, ok := sw.Init.(*ast.AssignStmt); ok && as.Tok == token.DEFINE {
			for _, l := range as.Lhs {
				if id, isIdent := l.(*ast.Ident); isIdent && id.Name != "_" {
					keep += "_ = " + id.Name + "; "
				}
			}
		}
	}
	if initText == "" {
		// No init statement: nothing to hoist, so no block around the switch. The
		// emptiness is read from the text, so that deleting this test wraps the
		// switch (a wrong value a test asserts) and never dereferences a nil Init.
		return cs, ce, dead + string(src[cs:swOff]) + string(src[swOff:lbrace+1]) + inner
	}
	head := "switch "
	if sw.Tag != nil {
		head += string(src[off(sw.Tag.Pos()):off(sw.Tag.End())]) + " "
	}
	ce = off(sw.End())
	return cs, ce, "{ " + initText + keep + dead +
		string(src[cs:swOff]) + head + "{" + inner + string(src[end:ce]) + " }"
}

// guardsOfCase is the mutations of one refusing clause: the clause dropped, or, when
// that does not compile, the clause disabled: the values of a tagless one become
// `false && (C)`, the body of a tagged one or a default is made unreachable and
// followed by a return of the zero value of every result. In boundary mode
// the comparisons of its values are moved; a default has none.
func guardsOfCase(dir, p string, fset *token.FileSet, f *ast.File, src []byte, cg caseGuard, boundary bool, view *pkgView) []guard {
	if boundary {
		var out []guard
		for _, e := range cg.exprs {
			out = append(out, boundaries(dir, p, fset, string(src), e)...)
		}
		return out
	}
	start := fset.PositionFor(cg.clause.Pos(), false)
	end := fset.PositionFor(cg.clause.End(), false)
	text := string(src[start.Offset:end.Offset])
	if end.Offset < len(src) && src[end.Offset] == '\n' {
		text += "\n"
	}
	from, to := unique(string(src), start.Offset, start.Offset+len(text))
	g := guard{dir: dir, file: p, line: start.Line, end: end.Line, cond: cg.cond, from: from, to: to, caseKey: cg.key(),
		swLine: fset.PositionFor(cg.stmt.Pos(), false).Line, swEnd: fset.PositionFor(cg.stmt.End(), false).Line,
		dflt: cg.clause.List == nil}
	// The fallback keeps every use the clause makes and DISABLES it, as
	// `false && (C)` does an `if`: never a negation, which would run the body on the
	// inputs the guard accepts and let a test that only accepts read as holding it.
	var cs, ce int
	var repl string
	maybeZero := false
	if !cg.tagged && !cg.reached && len(cg.exprs) > 0 {
		cs, ce = fset.Position(cg.exprs[0].Pos()).Offset, fset.Position(cg.exprs[len(cg.exprs)-1].End()).Offset
		parts := make([]string, len(cg.exprs))
		for i, e := range cg.exprs {
			parts[i] = "false && (" + string(src[fset.Position(e.Pos()).Offset:fset.Position(e.End()).Offset]) + ")"
		}
		repl = strings.Join(parts, ", ")
	} else {
		// A tagged clause has no value that is false, and a default has none at
		// all, and deleting a default that ends a terminating switch leaves a
		// function with no return. The body is made unreachable and the clause
		// returns the zero value of every result instead (a panic would read
		// "caught by PANIC" for any test that merely reaches it): the refusal is
		// gone, every use the body makes is kept, and a test that asserts the
		// refusal fails while one that never asks for it survives -- never "not a
		// mutant", which fails nothing.
		res := resultsAt(f, cg.clause.Pos())
		// Zero-ness is read from the type checker over the whole package where it can
		// be, not from how the values are spelled: `return Unknown` of a `Kind`, a `0`
		// of a Duration or a named type, a `P{}` are zeros the spelling hides, and
		// the fallback below would return what the clause does: a mutant no test can
		// catch (#91 F1). Where the checker has nothing, the spelling decides, as before.
		var info *types.Info
		if res != nil {
			info = view.get()
		}
		rs := resultsIn(res, info)
		zero := zeroReturn(cg.clause, res) || typedZero(cg.clause, rs, info)
		g.mustJudge = zero && cg.clause.List == nil // such a default is NOT JUDGED when it cannot be deleted
		if zero && cg.clause.List == nil {
			// A default that already returns the zero value of every result: the
			// fallback would behave as the code does, a mutant no test can
			// catch. It is no mutant where it cannot be deleted either. A clause
			// with values is not this: its values route control elsewhere, which
			// zeros in place of its body do not change, so it leaves the switch.
			// Where its deletion does not compile the guard is NOT JUDGED, not "not a
			// mutant": a refusal moved here and weakened must not pass where the same
			// weakening in an `if` is refused (#91).
			//
			// Where it cannot be deleted the clause returns a NON-zero value of each
			// result it can spell one of: a test that reaches the default and asserts
			// its result turns red, one that never reaches it does not.
			ret := cg.clause.Body[0].(*ast.ReturnStmt)
			off := func(p token.Pos) int { return fset.PositionFor(p, false).Offset }
			other := func(i int, own string) string { return siblingValue(src, off, cg, i, len(rs), own, info) }
			if vals := altResults(fset, src, rs, ret, info, other); vals != nil {
				rs, re := fset.Position(ret.Pos()).Offset, fset.Position(ret.End()).Offset
				g.alt = "a non-zero value of each result in place of the zeros"
				g.altFrom, _ = unique(string(src), rs, re)
				g.altTo = g.altFrom[:len(g.altFrom)-(re-rs)] + "return " + strings.Join(vals, ", ")
			}
			return []guard{g}
		}
		// The fallback below could be equal to the source: it is a judge only when a test
		// kills it (see maybeFrom), never an alternative to a deletion.
		maybeZero = cg.clause.List == nil && zeroDefaultUnknown(cg.clause, rs, f, info)
		cs, ce = fset.Position(cg.clause.Body[0].Pos()).Offset, fset.Position(cg.clause.Body[len(cg.clause.Body)-1].End()).Offset
		decls, ret := "", "return"
		g.alt = "the zero value of every result in place of its body"
		repl = "if false { " + string(src[cs:ce]) + " }; return"
		var names []string
		if zero {
			// The zeros the clause returns are what the code does, so only routing
			// control elsewhere is a mutant. A `break` does, but leaves "missing
			// return" when the switch ends the function. The clause is taken out of
			// the switch, as its deletion does, and what it used (its values and its
			// body) is kept in dead code ahead of the switch, so a variable only the
			// clause read is still used (#91).
			vals := make([]string, len(cg.exprs))
			for i, e := range cg.exprs {
				vals[i] = string(src[fset.Position(e.Pos()).Offset:fset.Position(e.End()).Offset])
			}
			cs, ce, repl = takenOut(fset, f, src, cg, string(src[cs:ce]), vals, start.Offset, start.Offset+len(text))
			g.alt = "the clause taken out of the switch, its values and body kept in dead code"
		} else if res != nil {
			// The zero of a result is read from its type where the checker has it,
			// so a local that shadows the type's name at the clause cannot make
			// `var z T` name another type (#91); elsewhere the type is spelled.
			for _, r := range rs {
				if lit := zeroLiteral(r.typ); lit != "" {
					names = append(names, lit)
					continue
				}
				name := fmt.Sprintf("mutsweepZero%d", len(names))
				names = append(names, name)
				decls += "var " + name + " " + string(src[fset.Position(r.expr.Pos()).Offset:fset.Position(r.expr.End()).Offset]) + "; "
			}
			ret = "return " + strings.Join(names, ", ")
			repl = "if false { " + string(src[cs:ce]) + " }; " + decls + ret
		}
	}
	altFrom, _ := unique(string(src), cs, ce)
	g.altFrom, g.altTo = altFrom, altFrom[:len(altFrom)-(ce-cs)]+repl
	if maybeZero {
		g.maybeFrom, g.maybeTo, g.altFrom, g.altTo = g.altFrom, g.altTo, "", ""
		g.mustJudge, g.remedy = true, unknownRemedy
	}
	return []guard{g}
}
