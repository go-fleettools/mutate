package main

// # SELECTING EACH MUTANT'S TESTS FROM PER-TEST COVERAGE
//
// A sweep ran the WHOLE command for every mutant. On go-filesystems/apfs that
// was 3m33 a mutant against 13 s for the tests that mattered (mutate#59), and
// a sweep of 55 refusals took hours. Naming the tests by hand is a trap: a
// `Salvage` filter let salvage.go:908 survive, because the test that kills it
// is TestKeepLargestDropsWithoutAllocating.
//
// So the tests are chosen by what they EXECUTE. Once per sweep, with nothing
// mutated, every top-level test is run alone under `-coverprofile` (the
// profile format is golang.org/x/tools/cover's: `name:sl.sc,el.ec n count`),
// and a refusal is mapped to the set of tests whose profile holds a block with
// a non-zero count over its line. A mutant then runs
//
//	go test <the command's flags> -failfast -run '^(TestA|TestB)$' <packages>
//
// `-run` matches top-level names, and a name selects its subtests too, so a
// test is never cut in half. The coverage is taken with -coverpkg set to the
// command's own packages, so a test of ANOTHER package (an external _test
// package, a sibling package of `./...`) that executes the line is found.
//
// Three answers, never conflated:
//
//	selected    some tests cover the line: they alone run.
//	uncovered   a profile block spans the line and NO test executes it: the full
//	            command is run to confirm, and only a mutant it lets SURVIVE is
//	            NOT COVERED, which is read like SURVIVED. One it catches keeps
//	            that verdict. The command is never run against an empty
//	            selection (an empty -run runs EVERYTHING, and `-run ^()$` runs
//	            nothing and passes).
//	unknown     no profile block spans the line (a package outside the command, a
//	            build tag, a //line directive that moved the blocks elsewhere):
//	            nothing was measured, so that mutant runs the full command.
//
// ⛔ Anything that stops the collection from being complete -- a command that
// is not a plain `go test`, a flag this does not understand, a test that fails
// or times out alone, a profile that cannot be read -- falls back to the full
// command for EVERY mutant, and says so on stderr. A partial coverage is never
// used: it would turn a test it did not see into a refusal nothing holds.
//
// What the coverage cannot see, said rather than implied: a test that kills a
// mutant without executing the line (it reads the source text, it runs the
// built binary as a subprocess, it depends on state a test run before it left
// in the process), code that runs in TestMain after m.Run (the profile is
// written inside m.Run), and a test that skips itself under coverage (that is
// seen: -json reports the skip, and the collection falls back). A test that
// RETURNS early under coverage is not seen, nor is the above: they are why a
// line that reads NOT COVERED is confirmed by the full command before it is said.
// A test that runs the built binary as a subprocess leaves no coverage of it,
// so it selects nothing for the lines the binary executes; the confirmation
// still catches the mutant, at the cost of one full run.
//
// ⛔ The selection can also OVER-claim. A test run alone, on a cold process,
// can execute a refusal that the full suite, in its real order, never takes
// (a cache or sync.Once an earlier test already filled): the full command lets
// the deletion SURVIVE, the selected run says "caught". So a sweep run with
// -cover-select is EXPLORATORY and never gate evidence: it files NO record, and
// the push gate therefore finds none. Re-run without it to file one.
// -cover-select turns it on; it is off by default.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

// uncovered is the verdict of a refusal no test executes.
const uncovered verdict = "NOT COVERED"

// notCoveredWhy is what the record and the report say about one.
const notCoveredWhy = "no test covers this line (coverage selection)"

// boolFlags and valueFlags are the go test flags the command may carry and
// still be run per test. Anything else (-run, -bench, -fuzz, -cover*, -exec,
// -args, -c, -overlay ...) is a reason to fall back, because each of them
// changes what "the tests of this mutant" means.
var (
	boolFlags = map[string]bool{
		"v": true, "race": true, "short": true, "json": true, "failfast": true,
		"msan": true, "asan": true, "trimpath": true, "work": true, "x": true,
		"n": true, "a": true, "fullpath": true,
	}
	valueFlags = map[string]bool{
		"count": true, "tags": true, "timeout": true, "parallel": true,
		"cpu": true, "p": true, "shuffle": true, "vet": true, "mod": true,
		"ldflags": true, "gcflags": true, "asmflags": true,
	}
)

// positionalWhy starts the refusal of a word that may be an argument of the test
// binary; the sweep then runs the full command without calling it a failure.
const positionalWhy = "the word "

// testCmd is a `go test` command line taken apart.
type testCmd struct {
	bin   string
	flags []string // each flag with its value, as given
	pkgs  []string
}

// parseGoTest reads a command as a go test. The second result is why it
// cannot be used, empty when it can.
func parseGoTest(cmd []string) (testCmd, string) {
	if len(cmd) < 2 || strings.TrimSuffix(filepath.Base(cmd[0]), ".exe") != "go" || cmd[1] != "test" {
		return testCmd{}, "the command is not `go test`"
	}
	// Past the refusal nothing indexes unchecked, so a refusal removed is an
	// assertion that fails and not a crash.
	g := testCmd{}
	for _, w := range cmd[:min(len(cmd), 1)] {
		g.bin = w
	}
	args := cmd[min(len(cmd), 2):]
	// cmd/go/internal/test/testflag.go: once a flag has followed the package list,
	// the next word that is not a flag "must be a positional argument, and so
	// must everything after it": it belongs to the test binary, not to the list.
	// This parser cannot tell the two apart without cmd/go's whole flag table, so
	// it fails closed and the full command runs.
	flagSeen := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			if flagSeen {
				return testCmd{}, positionalWhy + a + " follows a flag after the packages: an argument of the test binary"
			}
			g.pkgs = append(g.pkgs, a)
			continue
		}
		flagSeen = flagSeen || len(g.pkgs) > 0
		name, _, hasValue := strings.Cut(strings.TrimLeft(a, "-"), "=")
		switch {
		case boolFlags[name]:
			g.flags = append(g.flags, a)
		case valueFlags[name]:
			g.flags = append(g.flags, a)
			if !hasValue {
				if i+1 >= len(args) {
					return testCmd{}, "the flag " + a + " has no value"
				}
				i++
				g.flags = append(g.flags, args[min(i, len(args)-1)])
			}
		case name == "run":
			return testCmd{}, "the command already selects tests with " + a
		default:
			return testCmd{}, "the flag " + a + " is not one coverage selection understands"
		}
	}
	if len(g.pkgs) == 0 {
		g.pkgs = []string{"."}
	}
	return g, ""
}

// argv is the command with extra flags after its own (the last flag wins), and
// without -json, whose output is not what the collection reads.
func (g testCmd) argv(withJSON bool, extra ...string) []string {
	out := []string{g.bin, "test"}
	for _, f := range g.flags {
		name, _, _ := strings.Cut(strings.TrimLeft(f, "-"), "=")
		if !withJSON && name == "json" {
			continue
		}
		out = append(out, f)
	}
	out = append(out, extra...)
	return append(out, g.pkgs...)
}

// goflagsRun reads the -run or -test.run (the go command takes both) of GOFLAGS,
// the last one winning as in the go command. nil with no reason: GOFLAGS selects nothing. A reason when it
// cannot be read faithfully: a quoted word (this splits on white space), a
// pattern that does not compile, or one with a subtest element, which would run
// fewer subtests than the selected run does.
func goflagsRun(env string) (*regexp.Regexp, string) {
	if strings.ContainsAny(env, "\"'") {
		return nil, "the value is quoted, which is not read"
	}
	// Cut where the go command cuts, not on every white space: a word holding
	// another space rune is one pattern there, and must be one here.
	pat, found := "", false
	words := strings.FieldsFunc(env, goflagsSep)
	for i, w := range words {
		name, val, hasValue := strings.Cut(strings.TrimLeft(w, "-"), "=")
		if !strings.HasPrefix(w, "-") || strings.TrimPrefix(name, "test.") != "run" {
			continue
		}
		if !hasValue {
			next, ok := nextWord(words, i)
			if !ok {
				return nil, w + " has no value"
			}
			val = next
		}
		pat, found = val, true
	}
	if !found {
		return nil, ""
	}
	if hasSubtestElement(pat) {
		return nil, "-run " + pat + " selects subtests"
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return nil, "-run " + pat + " is not a regular expression: " + err.Error()
	}
	return re, ""
}

// nextWord is the word after words[i], if there is one. A range, not an index:
// a missing word is the end of the list and not a crash, so the guard on ok is
// held by an assertion and not by a panic.
func nextWord(words []string, i int) (string, bool) {
	rest := words[i+1:]
	return strings.Join(rest[:min(1, len(rest))], ""), len(rest) > 0
}

// effectiveGOFLAGS is the GOFLAGS the go command would use, read without running
// one: `go env GOFLAGS` is itself steered by GOFLAGS (a word such as -u or -w is
// a flag of go env, which then prints nothing or rewrites the go env file). Like
// cmd/go/internal/cfg, a non-empty process variable wins; otherwise the last
// GOFLAGS line of the go env file (GOENV, "off" for none, else
// <user config dir>/go/env) is read, never written. GOROOT/go.env is not read:
// the default one holds no GOFLAGS.
func effectiveGOFLAGS() string {
	if v := os.Getenv("GOFLAGS"); v != "" {
		return v
	}
	file := os.Getenv("GOENV")
	switch file {
	case "off":
		return ""
	case "":
		dir, err := os.UserConfigDir()
		if err != nil {
			return ""
		}
		file = filepath.Join(dir, "go", "env")
	}
	// A file that cannot be read has no GOFLAGS line: ReadFile returns no data
	// with its error, which reads as none.
	data, _ := os.ReadFile(file)
	return goflagsFromEnvFile(string(data))
}

// goflagsFromEnvFile is the last GOFLAGS= line of a go env file, which the go
// command reads line by line and skips when it has no "=" or does not start with
// an upper-case letter.
func goflagsFromEnvFile(data string) string {
	val := ""
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || line[0] < 'A' || line[0] > 'Z' {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && k == "GOFLAGS" {
			val = v
		}
	}
	return val
}

// goflagsVet says why a GOFLAGS value cannot be left to steer the collection's
// own go commands, empty when every word is a flag of the tables above (or -run,
// which goflagsRun reads). The go command ignores in `go test` a flag that
// only another subcommand has, so an unknown word may change what the full
// command runs and the selection does not: the full command runs instead.
func goflagsVet(env string) string {
	if strings.ContainsAny(env, "\"'") {
		return "the value is quoted, which is not read"
	}
	words := strings.FieldsFunc(env, goflagsSep)
	hasRun, hasSkip := false, false
	for i := 0; i < len(words); i++ {
		w := words[i]
		if !strings.HasPrefix(w, "-") || w == "-" {
			return "the word " + w + " is not a flag"
		}
		name, _, hasValue := strings.Cut(strings.TrimLeft(w, "-"), "=")
		name = strings.TrimPrefix(name, "test.")
		switch {
		case boolFlags[name]:
		// -skip stays in the environment of every command below, so the
		// selection skips what the full command skips; it needs no reading.
		case valueFlags[name] || name == "run" || name == "skip":
			if name == "run" {
				hasRun = true
			}
			if name == "skip" {
				hasSkip = true
			}
			if !hasValue {
				i++
				if i >= len(words) {
					return "the flag " + w + " has no value"
				}
			}
		default:
			return "the flag " + w + " is not one coverage selection understands"
		}
	}
	// Both narrow the set of tests: a test -run lists can be one -skip removes,
	// which then leaves no profile and would read as "no test covers the line".
	if hasRun && hasSkip {
		return "-run and -skip together select tests that are not read"
	}
	return ""
}

// withGOFLAGS runs f with the process GOFLAGS set to the vetted value, so that
// the go commands f starts read it from the environment, which wins over the go
// env file, and not from a file a later edit could change.
func withGOFLAGS(value string, f func()) {
	old, had := os.LookupEnv("GOFLAGS")
	_ = os.Setenv("GOFLAGS", value)
	defer func() {
		if had {
			_ = os.Setenv("GOFLAGS", old)
		} else {
			_ = os.Unsetenv("GOFLAGS")
		}
	}()
	f()
}

// goflagsSep reports whether the go command splits GOFLAGS at r: these four
// bytes only (cmd/internal/quoted.isSpaceByte, Go 1.27.4).
func goflagsSep(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' }

// hasSubtestElement says whether a -run pattern has a `/` outside brackets,
// parentheses and escapes, as the testing package splits it.
func hasSubtestElement(pat string) bool {
	depth, inClass := 0, false
	for i := 0; i < len(pat); i++ {
		switch c := pat[i]; {
		case c == '\\':
			i++
		case inClass:
			inClass = c != ']'
		case c == '[':
			inClass = true
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == '/' && depth == 0:
			return true
		}
	}
	return false
}

// listFlags are the flags of the command that decide which modules the go tool
// resolves (-mod, -tags), so that `go list -m` sees what the tests see.
func (g testCmd) listFlags() []string {
	out := []string{}
	for i := 0; i < len(g.flags); i++ {
		name, _, hasValue := strings.Cut(strings.TrimLeft(g.flags[i], "-"), "=")
		if name != "mod" && name != "tags" {
			if !hasValue && valueFlags[name] {
				i++ // its value is the next word
			}
			continue
		}
		out = append(out, g.flags[i])
		if !hasValue && i+1 < len(g.flags) {
			i++
			out = append(out, g.flags[i])
		}
	}
	return out
}

// selected is the command a mutant runs when only tests are to run.
func (g testCmd) selected(tests []string) []string {
	quoted := make([]string, len(tests))
	for i, t := range tests {
		quoted[i] = regexp.QuoteMeta(t)
	}
	return g.argv(true, "-failfast", "-run", "^("+strings.Join(quoted, "|")+")$")
}

// block is one line of a cover profile.
type block struct{ start, end, count int }

// parseProfile reads a cover profile into its blocks per file name.
func parseProfile(b []byte) (map[string][]block, error) {
	if !bytes.HasPrefix(b, []byte("mode: ")) {
		return nil, errors.New("the profile has no `mode:` line")
	}
	_, rest, _ := bytes.Cut(b, []byte("\n"))
	out := map[string][]block{}
	var bad error
	eachLine(rest, func(raw []byte) bool {
		file, b, err := profileLine(string(raw))
		if err != nil {
			bad = err
			return false
		}
		out[file] = append(out[file], b)
		return true
	})
	if bad != nil {
		return nil, bad
	}
	return out, nil
}

// profileLine reads one block line of a cover profile.
func profileLine(l string) (string, block, error) {
	at := strings.LastIndexByte(l, ':')
	if at <= 0 {
		return "", block{}, fmt.Errorf("profile line %q has no file name", l)
	}
	var sl, sc, el, ec, stmts, count int
	if n, err := fmt.Sscanf(l[at+1:], "%d.%d,%d.%d %d %d", &sl, &sc, &el, &ec, &stmts, &count); err != nil || n != 6 {
		return "", block{}, fmt.Errorf("profile line %q is not a block", l)
	}
	return l[:at], block{sl, el, count}, nil
}

// blockCovers reports whether some block with a non-zero count holds the line.
func blockCovers(bs []block, line int) bool {
	for _, b := range bs {
		if b.count > 0 && b.start <= line && line <= b.end {
			return true
		}
	}
	return false
}

// spans reports whether some block, of any count, holds the line.
func spans(bs []block, line int) bool {
	for _, b := range bs {
		if b.start <= line && line <= b.end {
			return true
		}
	}
	return false
}

// skippedTest names the first test that `go test -json` reports as skipped, or
// "". A package-level skip ("no tests to run") has no Test field and is not one.
// A test that skips itself under coverage (the usual guard of an allocation
// test) leaves no coverage, so the line it alone holds would read NOT COVERED
// while the full command catches the mutant: the collection is incomplete.
func skippedTest(out []byte) string {
	found := ""
	eachLine(out, func(l []byte) bool {
		if t := skipEvent(l); t != "" {
			found = t
			return false
		}
		return true
	})
	return found
}

// skipEvent names the test a `go test -json` line reports as skipped, or "".
func skipEvent(l []byte) string {
	var ev struct{ Action, Test string }
	if json.Unmarshal(l, &ev) == nil && ev.Action == "skip" && ev.Test != "" {
		return ev.Test
	}
	return ""
}

// eachLine calls f with each non-empty line of b, without copying b or
// building a slice of lines: the memory is that of one line, so a bound on the
// input is a bound on the memory. f returns false to stop.
func eachLine(b []byte, f func(line []byte) bool) {
	for len(b) > 0 {
		l := b
		if at := bytes.IndexByte(b, '\n'); at >= 0 {
			l, b = b[:at], b[at+1:]
		} else {
			b = nil
		}
		if len(l) > 0 && !f(l) {
			return
		}
	}
}

// testName is what `go test -list` may print as a name: a Go identifier that
// begins like a test, an example or a fuzz target. `-list` also prints the test
// binary's own stdout, so any other line (a pattern, a path) is not a name.
// The testing package accepts any Unicode letter, so does this: dropping a name
// would leave a collection that calls itself complete while a test is missing.
var testName = regexp.MustCompile(`^(Test|Example|Fuzz)[\p{L}\p{Nd}_]*$`)

// listedTests reads the top-level names `go test -list` prints.
func listedTests(out []byte) []string {
	seen := map[string]bool{}
	var names []string
	eachLine(out, func(l []byte) bool {
		if seen[string(l)] {
			return true
		}
		if testName.Match(l) {
			seen[string(l)] = true
			names = append(names, string(l))
		}
		return true
	})
	sort.Strings(names)
	return names
}

// guardKey names a line: two sites on one line are covered alike.
type guardKey struct {
	dir, file string
	line      int
}

func keyOf(g guard) guardKey { return guardKey{g.dir, g.file, g.line} }

// pick is what a guard's selection answers.
type pick int

const (
	pickAll   pick = iota // nothing was measured for this file: the full command
	pickTests             // these tests
	pickNone              // the file is profiled and no test executes the line
)

// selection is the tests that cover each guard.
type selection struct {
	tc       testCmd
	tests    map[guardKey][]string
	profiled map[guardKey]bool
	// verdicts memoizes, per distinct selection, whether it is GREEN with nothing
	// mutated (see green).
	verdicts map[string]bool
}

// maxRunPattern bounds the whole command line of a selected run (every argument
// and its separating space); a longer one runs the full command. Windows allows
// 32767 characters, executable path included, and a run that cannot start would
// fail every mutant it joins (mutate files any non-zero exit as caught).
//
// maxCollectOutput bounds what one test's collection run may print, and
// maxCollection bounds the whole collection; either exceeded makes it incomplete.
// They are variables so that a test can lower them.
var (
	maxRunPattern    = 30000
	maxCollectOutput = 32 << 20
	maxCollection    = 2 * time.Hour
)

// errOutputCap says a command printed more than it was allowed to.
var errOutputCap = errors.New("printed more than the collection allows")

// green says whether the selected command passes with NOTHING mutated, once per
// distinct selection. The baseline is of the full command and the collection is
// of each test alone, so the selection is a third command nobody ran: if it is
// red unmutated, every mutant it serves would be filed "caught" (mutate calls
// any non-zero exit caught) with no assertion on the guard at all.
func (s *selection) green(cfg config, tests []string) bool {
	k := strings.Join(tests, "|")
	if ok, seen := s.verdicts[k]; seen {
		return ok
	}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.timeout)
	defer cancel()
	_, err := runTool(ctx, cfg.runDir(), s.tc.selected(tests))
	if s.verdicts == nil {
		s.verdicts = map[string]bool{}
	}
	s.verdicts[k] = err == nil
	return err == nil
}

// pick says which tests a guard's mutant runs.
func (s *selection) pick(g guard) (pick, []string) {
	k := keyOf(g)
	switch {
	case !s.profiled[k]:
		return pickAll, nil
	case len(s.tests[k]) == 0:
		return pickNone, nil
	}
	return pickTests, s.tests[k]
}

// module is one entry of `go list -m -json`.
type module struct{ Path, Dir string }

// The seams below are variables so a test can make the go tool, the file
// system and the scratch directory fail in ways no real one does.
var (
	// runTool runs a command in dir, bounded by ctx, with the marker every
	// command of a sweep carries so that it cannot start a sweep of its own.
	runTool = func(ctx context.Context, dir string, argv []string) ([]byte, error) {
		c := exec.Command(argv[0], argv[1:]...)
		c.Dir = dir
		c.Env = append(os.Environ(), active+"=1")
		ownGroup(c)
		return runBoundedMax(ctx, c, maxCollectOutput)
	}
	evalSymlinks = filepath.EvalSymlinks
	mkScratch    = func() (string, error) { return os.MkdirTemp("", "mutsweep-cover-") }
	removeAll    = os.RemoveAll
	readFile     = readProfile
)

// removeOnSignal removes dir if the sweep is interrupted, which a defer does
// not survive. The returned func ends the watch.
func removeOnSignal(dir string) (stop func()) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case <-ch:
			_ = removeAll(dir)
			osExit(130)
		case <-done:
		}
	}()
	return func() {
		signal.Stop(ch)
		close(done)
	}
}

// openProfile opens without blocking, so that a FIFO that got in is refused.
var openProfile = func(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}

// maxProfile bounds a coverage profile, as maxCollectOutput bounds what a run
// prints. A variable so that a test can state a small bound.
var maxProfile = int64(maxCollectOutput)

// readProfile reads a profile a test run left, and nothing else. The test
// binary can replace the name after the go command opened it, so the name must
// be a regular file, not a link (checked by name and again on the descriptor,
// which must be the same file), opened without blocking so that a FIFO is
// refused and not waited on, and read through a bound: longer is incomplete.
func readProfile(path string) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	f, err := openProfile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	after, err := f.Stat()
	if err != nil || !after.Mode().IsRegular() || !os.SameFile(before, after) {
		return nil, fmt.Errorf("%s changed while it was opened", path)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxProfile+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxProfile {
		return nil, fmt.Errorf("the profile is longer than %d bytes", maxProfile)
	}
	return b, nil
}

// profileNames maps each guard to the file name its profile lines carry:
// module path, then the file's path from the module directory. "" when the
// file is under no module the go tool listed.
func profileNames(mods []module, runIn string, guards []guard) []string {
	names := make([]string, len(guards))
	for i, g := range guards {
		abs, err := absPath(filepath.Join(runIn, g.pathFrom(runIn)))
		if err != nil {
			continue
		}
		if real, err := evalSymlinks(abs); err == nil {
			abs = real
		}
		best := -1
		for j, m := range mods {
			dir, err := evalSymlinks(m.Dir)
			if err != nil {
				dir = m.Dir
			}
			rel, err := filepath.Rel(dir, abs)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			if best < 0 || len(m.Dir) > len(mods[best].Dir) {
				best = j
				names[i] = m.Path + "/" + filepath.ToSlash(rel)
			}
		}
	}
	return names
}

// collectCoverage runs every top-level test alone, once, and maps each guard to
// the tests that execute it. A nil selection comes with the reason it could not
// be built, which the caller says on stderr.
func collectCoverage(cfg config, cmd []string, guards []guard, stdout io.Writer) (*selection, string) {
	tc, why := parseGoTest(cmd)
	if why != "" {
		return nil, why
	}
	runIn := cfg.runDir()
	start := time.Now()
	run := func(argv []string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), cfg.timeout)
		defer cancel()
		out, err := runTool(ctx, runIn, argv)
		if errors.Is(err, context.DeadlineExceeded) {
			return out, fmt.Errorf("timed out after %v", cfg.timeout)
		}
		return out, err
	}

	// The go command also reads test flags from GOFLAGS, and the -run that every
	// per-test and selected run gives on its command line wins over a -run there:
	// the full command would run the tests GOFLAGS names and the selection others.
	// So the tests the selection may name are the ones that -run names.
	// It is read from the environment and the go env file, never through a go
	// command that GOFLAGS steers, and the two go commands below run under the
	// value vetted here.
	flags := effectiveGOFLAGS()
	if why := goflagsVet(flags); why != "" {
		return nil, "GOFLAGS: " + why
	}
	only, why := goflagsRun(flags)
	if why != "" {
		return nil, "GOFLAGS: " + why
	}

	var out []byte
	var err error
	withGOFLAGS(flags, func() {
		out, err = run(append([]string{tc.bin, "list"}, append(tc.listFlags(), "-m", "-json")...))
	})
	if err != nil {
		return nil, fmt.Sprintf("`go list -m` failed: %v: %s", err, lastOf(out))
	}
	var mods []module
	dec := json.NewDecoder(strings.NewReader(string(out)))
	// Each object takes at least two bytes, so the count bounds the loop even if
	// a decode error were ever not returned: a syntax error leaves More true.
	for n := 0; dec.More() && n <= len(out); n++ {
		var m module
		if err := dec.Decode(&m); err != nil {
			return nil, "`go list -m` printed what is not JSON: " + err.Error()
		}
		mods = append(mods, m)
	}
	names := profileNames(mods, runIn, guards)

	withGOFLAGS(flags, func() { out, err = run(tc.argv(false, "-list", ".*")) })
	if err != nil {
		return nil, fmt.Sprintf("listing the tests failed: %v: %s", err, lastOf(out))
	}
	tests := listedTests(out)
	if only != nil {
		kept := tests[:0:0]
		for _, t := range tests {
			if only.MatchString(t) {
				kept = append(kept, t)
			}
		}
		tests = kept
	}
	if len(tests) == 0 {
		return nil, "the command lists no test"
	}

	scratch, err := mkScratch()
	if err != nil {
		return nil, "no scratch directory for the profiles: " + err.Error()
	}
	defer removeAll(scratch)
	defer removeOnSignal(scratch)()
	prof := filepath.Join(scratch, "cover.out")
	pkgs := strings.Join(tc.pkgs, ",")
	sel := &selection{tc: tc, tests: map[guardKey][]string{}, profiled: map[guardKey]bool{}}
	for _, t := range tests {
		if time.Since(start) > maxCollection {
			return nil, fmt.Sprintf("the collection exceeded %v", maxCollection)
		}
		// A profile left by the test before must never be read for this one.
		_ = removeAll(prof)
		argv := tc.argv(false, "-count=1", "-json", "-run", "^"+t+"$", "-coverpkg="+pkgs, "-coverprofile="+prof)
		out, err := run(argv)
		if err != nil {
			return nil, fmt.Sprintf("%s fails alone under coverage: %v: %s", t, err, lastOf(out))
		}
		if s := skippedTest(out); s != "" {
			return nil, fmt.Sprintf("%s skips under coverage, so its coverage is not what it kills with", s)
		}
		raw, err := readFile(prof)
		if err != nil {
			return nil, fmt.Sprintf("%s left no profile: %v", t, err)
		}
		blocks, err := parseProfile(raw)
		if err != nil {
			return nil, fmt.Sprintf("%s: %v", t, err)
		}
		done := map[guardKey]bool{}
		for i, g := range guards {
			if names[i] == "" || done[keyOf(g)] {
				continue
			}
			// A line is measured only when some block spans it. A file can be in
			// the profile and still not hold the line: a //line directive files
			// the blocks under another name and number.
			bs, in := blocks[names[i]]
			if !in || !spans(bs, g.line) {
				continue
			}
			done[keyOf(g)] = true // two sites on one line are one key
			sel.profiled[keyOf(g)] = true
			if blockCovers(bs, g.line) {
				sel.tests[keyOf(g)] = append(sel.tests[keyOf(g)], t)
			}
		}
	}
	var withTests, noTest, unprofiled int
	seen := map[guardKey]bool{}
	for _, g := range guards {
		k := keyOf(g)
		if seen[k] {
			continue
		}
		seen[k] = true
		switch p, _ := sel.pick(g); p {
		case pickTests:
			withTests++
		case pickNone:
			noTest++
		default:
			unprofiled++
		}
	}
	fmt.Fprintf(stdout, "mutsweep: coverage selection: %d tests run alone in %v; %d lines select tests, %d no test covers, %d outside the profile (full command)\n",
		len(tests), time.Since(start).Round(time.Millisecond), withTests, noTest, unprofiled)
	return sel, ""
}

// mutant runs one refusal's mutant with the tests the selection names.
//
// A nil selection is the old behaviour: the whole command. A refusal no test
// executes is answered without running anything -- never "caught", and never
// against an empty selection.
func mutant(cfg config, sel *selection, g guard, cmd []string) result {
	if sel == nil {
		return one(cfg, g, cmd)
	}
	p, tests := sel.pick(g)
	switch p {
	case pickNone:
		// Coverage cannot see everything (a test that returns early under coverage,
		// code after m.Run in TestMain), so NOT COVERED is never claimed unconfirmed:
		// the full command answers, and only a mutant it lets SURVIVE is filed so.
		r := one(cfg, g, cmd)
		if r.verdict == survived {
			r.verdict, r.note, r.triage = uncovered, notCoveredWhy, notCoveredWhy
			return r
		}
		r.note = joinNote("no test covers this line by coverage, full command", r.note)
		return r
	case pickTests:
		note := fmt.Sprintf("%d test(s) selected", len(tests))
		if tooLong(cfg, g, sel.tc.selected(tests)) {
			r := one(cfg, g, cmd)
			r.note = joinNote(note+", command line too long: full command", r.note)
			return r
		}
		if !sel.green(cfg, tests) {
			r := one(cfg, g, cmd)
			r.note = joinNote(note+", red with nothing mutated: full command", r.note)
			return r
		}
		r := one(cfg, g, sel.tc.selected(tests))
		if r.verdict == survived || r.verdict == hung {
			// The same blind spots as pickNone: another test can run the line
			// without asserting on it while the test that holds it is invisible
			// to coverage. Only the full command may say SURVIVED or HUNG.
			r = one(cfg, g, cmd)
			r.note = joinNote(note+", not caught by them: full command", r.note)
			return r
		}
		r.note = joinNote(note, r.note)
		return r
	}
	r := one(cfg, g, cmd)
	r.note = joinNote("outside the coverage profile: full command", r.note)
	return r
}

// commandLineLen is the length of argv as one Windows command line, counted
// pessimistically: each argument may be quoted (+2), each quote or backslash
// may be doubled (+1), and a space separates them (+1).
func commandLineLen(argv []string) int {
	n := 0
	for _, a := range argv {
		n += len(a) + 3
		n += strings.Count(a, `"`) + strings.Count(a, `\`)
	}
	return n
}

// tooLong reports whether mutate, given this guard and command, would start
// with a command line past the bound: mutate's own whole argument list is what
// the system sees, the guard's text and the file's path included. The longer of
// the two mutations a guard may be run with counts.
func tooLong(cfg config, g guard, cmd []string) bool {
	runIn := cfg.runIn
	if runIn == "" {
		runIn = cfg.dir
	}
	longest := commandLineLen(append([]string{cfg.mutate}, mutateArgs(cfg, g, runIn, cmd)...))
	if g.altFrom != "" {
		alt := g
		alt.from, alt.to = g.altFrom, g.altTo
		longest = max(longest, commandLineLen(append([]string{cfg.mutate}, mutateArgs(cfg, alt, runIn, cmd)...)))
	}
	return longest > maxRunPattern
}

func joinNote(a, b string) string {
	if b == "" {
		return a
	}
	return a + "; " + b
}
