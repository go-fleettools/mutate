package main

// The evidence rule: a removed refusal is lifted, with no trailer, only when a
// recorded run proves the head still refuses what the refusal refused.
//
// `mutsweep evidence run` produces the record. It overlays the head's test files
// of the package on the commit D that held the guard, and wants one named test to
// pass there (control), to fail by its own assertion once exactly that guard is
// deleted (kill), and to pass at the head. The hook only reads records and object
// ids: it never runs a test. Every doubt keeps the refusal.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	evidenceVersion = 1
	evidenceSubdir  = "evidence"
	minEvidenceRuns = 2
)

// evidenceRecord names exactly one guard, as one function text held it, proven
// against one head tree and one overlaid set of test files.
type evidenceRecord struct {
	Version  int    `json:"version"`
	File     string `json:"file"`
	Func     string `json:"func"`
	Cond     string `json:"cond"`
	D        string `json:"d"`
	Form     string `json:"form"` // hash of the function's source at D
	HeadTree string `json:"head_tree"`
	Sum      string `json:"sum"` // the overlaid _test.go files and testdata/
	Test     string `json:"test"`
	Count    int    `json:"count"`
	Target   string `json:"target"`
	At       string `json:"at"`
}

func hashHex(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func evidenceKey(file, fn, cond string) string {
	return hashHex(fmt.Appendf(nil, "%d\x00%s\x00%s\x00%s", evidenceVersion, file, fn, cond))[:32]
}

func gitLine(dir string, args ...string) (string, error) {
	out, err := gitOut(dir, args...)
	return strings.TrimSpace(string(out)), err
}

// guardForm finds the `if` of cond in the function fn of src. n counts the ifs
// and case clauses of that condition: the guard is identified only when n is 1.
// form is the hash of the function's source, and mutant is the sweep's own
// deletion of that guard (false && (C) where deletion is not the guard removed);
// it is the zero guard when that `if` is not a refusal.
func guardForm(file string, src []byte, fn, cond string) (form string, mutant guard, n int) {
	fset := token.NewFileSet()
	f, err := parseSource(fset, path.Clean(file), src, parser.ParseComments)
	if err != nil {
		return "", guard{}, 0
	}
	for _, d := range f.Decls {
		fd, is := d.(*ast.FuncDecl)
		if !is || fd.Body == nil || funcKey(fd) != fn {
			continue
		}
		chained := map[*ast.IfStmt]bool{}
		ast.Inspect(fd.Body, func(x ast.Node) bool {
			ifs, is := x.(*ast.IfStmt)
			if !is {
				return true
			}
			if next, is := ifs.Else.(*ast.IfStmt); is {
				chained[next] = true
			}
			if norm(fset, ifs.Cond) != cond {
				return true
			}
			n++
			form = hashHex(src[fset.PositionFor(fd.Pos(), false).Offset:fset.PositionFor(fd.End(), false).Offset])
			if g := guardsOfIf(".", path.Base(file), fset, src, ifs, false, chained[ifs], false); len(g) == 1 {
				mutant = g[0]
			}
			return true
		})
		n += len(clausesOf(fset, fd.Body, cond))
	}
	return form, mutant, n
}

// blobAt is the object id of file at rev, "" when rev has no such file.
func blobAt(root, rev, file string) (string, error) {
	out, err := gitLine(root, "ls-tree", rev, "--", literal(file))
	if err != nil {
		return "", err
	}
	f := strings.Fields(out)
	if len(f) < 3 {
		return "", nil
	}
	return f[2], nil
}

// overlaySet lists the files of rev that are overlaid on D for the package in
// dir: its _test.go files and everything under its testdata/. sum covers their
// names, modes and contents.
func overlaySet(root, rev, dir string) (files []string, sum string, err error) {
	spec := "."
	if dir != "." {
		spec = literal(dir)
	}
	out, err := gitOut(root, "ls-tree", "-r", "-z", rev, "--", spec)
	if err != nil {
		return nil, "", err
	}
	var all bytes.Buffer
	tests := 0
	for _, entry := range strings.Split(string(out), "\x00") {
		meta, name, ok := strings.Cut(entry, "\t")
		if !ok {
			continue
		}
		rel := name
		if dir != "." {
			rel = strings.TrimPrefix(name, dir+"/")
		}
		isTest := !strings.Contains(rel, "/") && strings.HasSuffix(rel, "_test.go")
		if !isTest && !strings.HasPrefix(rel, "testdata/") {
			continue
		}
		// A link's blob is its target's name: what it reads is not in the sum.
		if !strings.HasPrefix(meta, "100") {
			return nil, "", fmt.Errorf("%s is not a regular file, so the sum cannot cover what it reads", name)
		}
		if isTest {
			tests++
		}
		files = append(files, name)
		fmt.Fprintf(&all, "%s\x00", entry)
	}
	if tests == 0 {
		return nil, "", fmt.Errorf("the package of %s has no _test.go at %s", dir, rev)
	}
	return files, hashHex(all.Bytes()), nil
}

// maxHolders bounds the commits asked whether they held a guard.
var maxHolders = maxRange

// holders is, for each text of the function fn that held the guard at the base,
// in base..HEAD or in a commit the branch dropped, the commits that held it.
func holders(root, base, file, fn, cond string) (map[string][]string, error) {
	out, err := gitLine(root, "rev-list", "--full-history", "--end-of-options", base+"..HEAD", "--", literal(file))
	if err != nil {
		return nil, err
	}
	loose, err := (&trees{root: root}).droppedCommits(base)
	if err != nil {
		return nil, err
	}
	commits := slices.Concat([]string{base}, strings.Fields(out), loose)
	if len(commits) > maxHolders {
		return nil, fmt.Errorf("over %d commits could have held it", maxHolders)
	}
	type read struct {
		form string
		n    int
	}
	seen := map[string]read{}
	held := map[string][]string{}
	for _, c := range commits {
		blob, err := blobAt(root, c, file)
		if err != nil {
			return nil, err
		}
		if blob == "" {
			continue
		}
		r, ok := seen[blob]
		if !ok {
			src, err := gitOut(root, "cat-file", "blob", blob)
			if err != nil {
				return nil, err
			}
			r.form, _, r.n = guardForm(file, src, fn, cond)
			seen[blob] = r
		}
		if r.n > 1 {
			return nil, fmt.Errorf("%s holds %d refusals of that condition: which one was removed is not known", c, r.n)
		}
		if r.n == 1 {
			// The id in full, so a record's D compares by value.
			id, err := gitLine(root, "rev-parse", "--verify", "--end-of-options", c+"^{commit}")
			if err != nil {
				return nil, err
			}
			held[r.form] = append(held[r.form], id)
		}
	}
	if len(held) == 0 {
		return nil, errors.New("no commit of the branch is found to hold it")
	}
	return held, nil
}

// evidenceFor reads the records of one guard. A file that cannot be read or
// parsed is no record.
func evidenceFor(file, fn, cond string) []evidenceRecord {
	dir, err := recordDir()
	if err != nil {
		return nil
	}
	// The key is hex, so the pattern has no metacharacter of its own.
	names, _ := filepath.Glob(filepath.Join(dir, evidenceSubdir, evidenceKey(file, fn, cond)+"-*.json"))
	var out []evidenceRecord
	for _, name := range names {
		var rec evidenceRecord
		b, err := os.ReadFile(name)
		if err == nil && json.Unmarshal(b, &rec) == nil {
			out = append(out, rec)
		}
	}
	return out
}

// evidenceHolds says why recs do not lift r; nil when they do, with the tests
// that proved it.
func evidenceHolds(root, base string, worktree bool, r removal, recs []evidenceRecord) (string, error) {
	if worktree {
		dirty, err := gitLine(root, "status", "--porcelain", "-uall")
		if err != nil {
			return "", err
		}
		if dirty != "" {
			return "", errors.New("the working tree differs from HEAD, which the records judged")
		}
	}
	tree, err := gitLine(root, "rev-parse", "--verify", "HEAD^{tree}")
	if err != nil {
		return "", err
	}
	_, sum, err := overlaySet(root, "HEAD", path.Dir(r.file))
	if err != nil {
		return "", err
	}
	held, err := holders(root, base, r.file, r.fn, r.cond)
	if err != nil {
		return "", err
	}
	var by []string
	for form, commits := range held {
		i := slices.IndexFunc(recs, func(e evidenceRecord) bool {
			return e.Version == evidenceVersion && e.File == r.file && e.Func == r.fn && e.Cond == r.cond &&
				e.Form == form && slices.Contains(commits, e.D) && e.HeadTree == tree && e.Sum == sum &&
				e.Count >= minEvidenceRuns && e.Test != ""
		})
		if i < 0 {
			slices.Sort(commits)
			return "", fmt.Errorf("no record for this head and these test files covers it as %s held it", commits[0])
		}
		by = append(by, recs[i].Test+" at "+recs[i].D)
	}
	slices.Sort(by)
	return strings.Join(by, ", "), nil
}

// liftByEvidence drops the removals that records prove the head still refuses.
// A case or default clause, and a condition kept with another refusal value,
// are not deletions of an `if` and are never lifted.
func liftByEvidence(v *verdictOf, base string, worktree bool, gone []removal) []removal {
	return slices.DeleteFunc(gone, func(r removal) bool {
		if r.clause != "" || r.changed {
			return false
		}
		recs := evidenceFor(r.file, r.fn, r.cond)
		if len(recs) == 0 {
			return false
		}
		by, err := evidenceHolds(v.root, base, worktree, r, recs)
		if err != nil {
			v.allowed = append(v.allowed, fmt.Sprintf("refusal KEPT, its evidence does not apply: %s — %v", r, err))
			return false
		}
		v.allowed = append(v.allowed, fmt.Sprintf("refusal REMOVED, lifted by evidence: %s — %s", r, by))
		return true
	})
}

// testEvent is the part of `go test -json` (cmd/test2json) the rule reads.
type testEvent struct {
	Action      string
	Test        string
	Output      string
	OutputType  string
	FailedBuild string
}

// judgeTestRun reads count runs of test. With kill, every run must fail by an
// assertion (an output of type "error" from the test or a subtest, then its fail
// event); without, every run must pass and nothing may fail. Anything else is
// unread and is an error.
func judgeTestRun(out []byte, exitErr error, test string, count int, kill bool) error {
	passes, fails, asserted := 0, 0, false
	for _, line := range bytes.Split(out, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var e testEvent
		if err := json.Unmarshal(line, &e); err != nil {
			return fmt.Errorf("a line that is no test event: %.200q", line)
		}
		if e.FailedBuild != "" || e.Action == "build-fail" {
			return errors.New("the build failed")
		}
		if strings.HasPrefix(e.Output, "panic: ") || strings.HasPrefix(e.Output, "fatal error: ") {
			return fmt.Errorf("a panic or a timeout: %s", strings.TrimSpace(e.Output))
		}
		ours := e.Test == test || strings.HasPrefix(e.Test, test+"/")
		switch {
		case e.OutputType == "error" && ours:
			asserted = true
		case e.Action == "fail" && e.Test != "" && !ours:
			return fmt.Errorf("another test failed: %s", e.Test)
		case e.Action == "fail" && e.Test == test:
			if !kill || !asserted {
				return fmt.Errorf("%s failed, and not as wanted (no assertion of its own, or it had to pass)", test)
			}
			fails, asserted = fails+1, false
		case e.Action == "pass" && e.Test == test:
			passes, asserted = passes+1, false
		case e.Action == "skip" && e.Test == test:
			return fmt.Errorf("%s was skipped", test)
		}
	}
	switch {
	case kill && (fails != count || passes != 0 || exitErr == nil):
		return fmt.Errorf("%s did not fail by assertion in every run: %d failed, %d passed, of %d", test, fails, passes, count)
	case !kill && (passes != count || exitErr != nil):
		return fmt.Errorf("%s did not pass in every run: %d passed of %d, go test said %v", test, passes, count, exitErr)
	}
	return nil
}

// runGo runs the go command in dir, outside any workspace and with no inherited
// flags. It returns standard output, which is all judgeTestRun reads.
var runGo = func(dir string, limit time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=")
	cmd.WaitDelay = time.Second
	return cmd.Output()
}

// buildableHere refuses a package with a source file this machine's build leaves
// out: what such a file refuses cannot be shown here.
func buildableHere(dir string) error {
	names, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	var src []string
	for _, n := range names {
		if !strings.HasSuffix(n, "_test.go") {
			src = append(src, filepath.Base(n))
		}
	}
	_, excluded, err := partitionByBuild(dir, src)
	if err != nil {
		return err
	}
	if len(excluded) > 0 {
		return fmt.Errorf("this build leaves out %s: the package's target is not this runner's", strings.Join(excluded, ", "))
	}
	return nil
}

// noOutsideReplace refuses a module that builds with code from outside its
// repository, which no sum of the record covers.
func noOutsideReplace(dir string) error {
	out, err := runGo(dir, time.Minute, "mod", "edit", "-json")
	if err != nil {
		return fmt.Errorf("go mod edit -json: %w", err)
	}
	var mod struct {
		Replace []struct {
			New struct{ Path, Version string }
		}
	}
	if err := json.Unmarshal(out, &mod); err != nil {
		return err
	}
	for _, r := range mod.Replace {
		p := r.New.Path
		if r.New.Version == "" && (filepath.IsAbs(p) || strings.HasPrefix(path.Clean(filepath.ToSlash(p)), "..")) {
			return fmt.Errorf("go.mod replaces a module with %s, outside the module", p)
		}
	}
	return nil
}

type evidenceAsk struct {
	dir, at, guard, test string
	count                int
	timeout              time.Duration
}

const evidenceUsage = "usage: mutsweep evidence run -at <commit> -guard '<file>:<func>:<cond>' -run <TestName> [-dir .] [-count 2] [-timeout 10m]"

// evidenceCmd is `mutsweep evidence run`: 0 when a record is written, 1 when the
// guard is not proven, 2 for a command line that asks nothing.
func evidenceCmd(argv []string, stdout, stderr io.Writer) int {
	if len(argv) == 0 || argv[0] != "run" {
		fmt.Fprintln(stderr, evidenceUsage)
		return 2
	}
	var a evidenceAsk
	fs := flag.NewFlagSet("mutsweep evidence run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&a.dir, "dir", ".", "a directory of the repository")
	fs.StringVar(&a.at, "at", "", "the commit that last held the guard")
	fs.StringVar(&a.guard, "guard", "", "<file from the repository root>:<func>:<condition>, as the hook names it")
	fs.StringVar(&a.test, "run", "", "the one top-level test that must fail without the guard")
	fs.IntVar(&a.count, "count", minEvidenceRuns, "runs of each step, at least 2")
	fs.DurationVar(&a.timeout, "timeout", 10*time.Minute, "limit of each go test")
	if fs.Parse(argv[1:]) != nil {
		return 2
	}
	if fs.NArg() > 0 || a.at == "" || strings.Count(a.guard, ":") < 2 || a.count < minEvidenceRuns ||
		!regexp.MustCompile(`^Test[\p{L}\p{N}_]*$`).MatchString(a.test) {
		fmt.Fprintln(stderr, evidenceUsage)
		return 2
	}
	rec, err := proveRemoval(a)
	if err != nil {
		fmt.Fprintf(stderr, "mutsweep evidence: NOT PROVEN, the refusal is kept: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "evidence recorded: %s:%s  if %s — %s at %s\n", rec.File, rec.Func, rec.Cond, rec.Test, rec.D)
	return 0
}

// proveRemoval runs the control, the kill and the head, and records them.
func proveRemoval(a evidenceAsk) (evidenceRecord, error) {
	parts := strings.SplitN(a.guard, ":", 3)
	rec := evidenceRecord{
		Version: evidenceVersion, File: parts[0], Func: parts[1], Cond: parts[2],
		Test: a.test, Count: a.count, Target: runtime.GOOS + "/" + runtime.GOARCH,
		At: time.Now().UTC().Format(time.RFC3339),
	}
	root, err := gitLine(a.dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return rec, err
	}
	dirty, err := gitLine(root, "status", "--porcelain", "-uall")
	if err != nil {
		return rec, err
	}
	if dirty != "" {
		return rec, errors.New("commit first: the head that is judged is a commit, and the working tree differs from it")
	}
	if rec.D, err = gitLine(root, "rev-parse", "--verify", "--end-of-options", a.at+"^{commit}"); err != nil {
		return rec, err
	}
	if rec.HeadTree, err = gitLine(root, "rev-parse", "--verify", "HEAD^{tree}"); err != nil {
		return rec, err
	}
	pkg := path.Dir(rec.File)
	files, sum, err := overlaySet(root, "HEAD", pkg)
	if err != nil {
		return rec, err
	}
	rec.Sum = sum

	records, err := recordDir()
	if err != nil {
		return rec, err
	}
	store := filepath.Join(records, evidenceSubdir)
	work := ""
	if err = os.MkdirAll(store, 0o755); err == nil {
		work, err = os.MkdirTemp(store, "work-")
	}
	if err != nil {
		return rec, err
	}
	defer os.RemoveAll(work)
	atD, atHead := filepath.Join(work, "d"), filepath.Join(work, "head")
	for _, co := range []struct{ dir, rev string }{{atD, rec.D}, {atHead, "HEAD"}} {
		// HEAD is named in full: the clone's own HEAD is not this worktree's.
		rev, err := gitLine(root, "rev-parse", "--verify", co.rev+"^{commit}")
		if err != nil {
			return rec, err
		}
		if _, err := gitOut(root, "clone", "--quiet", "--shared", "--no-checkout", root, co.dir); err != nil {
			return rec, err
		}
		if _, err := gitOut(co.dir, "-c", "core.autocrlf=false", "checkout", "--quiet", "--detach", rev); err != nil {
			return rec, err
		}
	}

	file := filepath.Join(atD, filepath.FromSlash(rec.File))
	src, err := os.ReadFile(file)
	if err != nil {
		return rec, err
	}
	form, mutant, n := guardForm(rec.File, src, rec.Func, rec.Cond)
	if n != 1 || mutant.from == "" {
		return rec, fmt.Errorf("%s holds %d refusals of that condition, and exactly one `if` refusal is needed", rec.D, n)
	}
	rec.Form = form

	pkgD, pkgHead := filepath.Join(atD, filepath.FromSlash(pkg)), filepath.Join(atHead, filepath.FromSlash(pkg))
	if err := overlay(atD, atHead, pkgD, files); err != nil {
		return rec, err
	}
	for _, dir := range []string{pkgD, pkgHead} {
		if err := errors.Join(buildableHere(dir), noOutsideReplace(dir)); err != nil {
			return rec, err
		}
	}
	step := func(what, dir string, kill bool) error {
		out, exit := runGo(dir, a.timeout+time.Minute, "test", "-json", fmt.Sprintf("-count=%d", a.count),
			"-timeout="+a.timeout.String(), "-run=^"+a.test+"$", ".")
		if err := judgeTestRun(out, exit, a.test, a.count, kill); err != nil {
			return fmt.Errorf("%s: %w", what, err)
		}
		return nil
	}
	if err := step("control, unmutated at "+rec.D, pkgD, false); err != nil {
		return rec, err
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(src), mutant.from, mutant.to, 1)), 0o644); err != nil {
		return rec, err
	}
	if err := step("kill, without the guard", pkgD, true); err != nil {
		return rec, err
	}
	if err := step("head", pkgHead, false); err != nil {
		return rec, err
	}
	b, _ := json.Marshal(rec) // strings and ints: it cannot fail
	name := fmt.Sprintf("%s-%s-%s.json", evidenceKey(rec.File, rec.Func, rec.Cond), rec.Form[:16], rec.HeadTree[:16])
	return rec, writeAtomic(store, name, b)
}

// overlay replaces D's test files and testdata/ of the package with the head's.
func overlay(atD, atHead, pkgD string, files []string) error {
	old, _ := filepath.Glob(filepath.Join(pkgD, "*_test.go"))
	for _, name := range append(old, filepath.Join(pkgD, "testdata")) {
		if err := os.RemoveAll(name); err != nil {
			return err
		}
	}
	for _, f := range files {
		from, to := filepath.Join(atHead, filepath.FromSlash(f)), filepath.Join(atD, filepath.FromSlash(f))
		b, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(to, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}
