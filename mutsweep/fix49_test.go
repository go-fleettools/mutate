package main

// The fixes of the adversarial review of #49, and the branch ledger (ledger.go).

import (
	"errors"
	"go/ast"
	"go/parser"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAlwaysFalseAndAlwaysTrueFoldTheConstants(t *testing.T) {
	for _, tc := range []struct {
		src           string
		false_, true_ bool
	}{
		{"false", true, false},
		{"true", false, true},
		{"(false)", true, false},
		{"(true)", false, true},
		{"!true", true, false},
		{"!false", false, true},
		{"x", false, false},
		{"!x", false, false},
		{"false && x", true, false},
		{"x && false", true, false},
		{"true && x", false, false},
		{"true && true", false, true},
		{"false || false", true, false},
		{"false || x", false, false},
		{"true || x", false, true},
		{"x || true", false, true},
		{"x || y", false, false},
		{"x == y", false, false},
		{"x + y > 1", false, false},
	} {
		e, err := parser.ParseExpr(tc.src)
		if err != nil {
			t.Fatal(err)
		}
		if got := alwaysFalse(e); got != tc.false_ {
			t.Errorf("alwaysFalse(%s) = %v", tc.src, got)
		}
		if got := alwaysTrue(e); got != tc.true_ {
			t.Errorf("alwaysTrue(%s) = %v", tc.src, got)
		}
	}
}

func TestWhatARefusalReturnsIsPartOfIt(t *testing.T) {
	two := func(a, b string) string {
		return "package g\n\nfunc F(a, b int) (int, error) {\n\tif a < 0 {\n\t\t" + a + "\n\t}\n\tif b < 0 {\n\t\t" + b + "\n\t}\n\treturn 1, nil\n}\n"
	}
	for _, tc := range []struct {
		name       string
		base, head string
		removed    []string
	}{
		{"a reworded message is the same refusal",
			two(`return 0, errors.New("a")`, `return 0, errors.New("b")`), two(`return 0, errors.New("A!")`, `return 0, errors.New("B!")`), nil},
		{"a refusal made a success is gone, and says what changed",
			two(`return 0, errors.New("a")`, `return 0, errors.New("b")`), two(`return 0, nil`, `return 0, errors.New("b")`),
			[]string{"g.go:F  if a < 0  (its returned value or error changed)"}},
		{"a changed value is a changed return",
			two(`return 1, nil`, `return 2, nil`), two(`return 1, nil`, `return 3, nil`),
			[]string{"g.go:F  if b < 0  (its returned value or error changed)"}},
		{"a comment is not a body",
			two(`return 0, nil`, `return 1, nil`), two("// why\n\t\treturn 0, nil", `return 1, nil`), nil},
		{"a character literal is blanked like a string",
			two(`return 'a', nil`, `return 1, nil`), two(`return 'b', nil`, `return 1, nil`), nil},
		{"two guards merged into one OR, same body",
			two(`return 0, nil`, `return 0, nil`),
			"package g\n\nfunc F(a, b int) (int, error) {\n\tif a < 0 || b < 0 {\n\t\treturn 0, nil\n\t}\n\treturn 1, nil\n}\n", nil},
		{"merged with a different body is a removal of both",
			two(`return 0, nil`, `return 0, nil`),
			"package g\n\nfunc F(a, b int) (int, error) {\n\tif a < 0 || b < 0 {\n\t\treturn 1, nil\n\t}\n\treturn 1, nil\n}\n",
			[]string{"g.go:F  if a < 0", "g.go:F  if b < 0"}},
		{"an OR that names only one removed condition is a widened guard",
			two(`return 0, nil`, `return 1, nil`),
			"package g\n\nfunc F(a, b int) (int, error) {\n\tif a < 0 || c < 0 {\n\t\treturn 0, nil\n\t}\n\treturn 1, nil\n}\n",
			[]string{"g.go:F  if b < 0"}},
		{"an OR repeating one condition cannot answer two refusals",
			two(`return 0, nil`, `return 1, nil`),
			"package g\n\nfunc F(a, b int) (int, error) {\n\tif a < 0 || a < 0 {\n\t\treturn 0, nil\n\t}\n\treturn 1, nil\n}\n",
			[]string{"g.go:F  if b < 0"}},
		{"a guard that can never fire refuses nothing",
			two(`return 0, nil`, `return 1, nil`),
			strings.Replace(two(`return 0, nil`, `return 1, nil`), "if b < 0", "if !true || b < 0 && false", 1),
			[]string{"g.go:F  if b < 0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := judged(t, removalRepo(t, map[string]string{"g.go": tc.base}, map[string]string{"g.go": tc.head}))
			if got := removedOf(v); strings.Join(got, "|") != strings.Join(tc.removed, "|") {
				t.Errorf("removed = %q, want %q", got, tc.removed)
			}
		})
	}
}

// A callee that had the check before the push does not answer its deletion; one
// that GAINED it does.
func TestACalleeAnswersOnlyWhatItGained(t *testing.T) {
	const caller = `package g

func Load(p string) error {
	if p == "" {
		return errEmpty
	}
	return read(p)
}
`
	const callerNoGuard = `package g

func Load(p string) error {
	return read(p)
}
`
	const helperWithout = "\nfunc read(p string) error {\n\treturn nil\n}\n"
	const helperWith = "\nfunc read(p string) error {\n\tif p == \"\" {\n\t\treturn errEmpty\n\t}\n\treturn nil\n}\n"
	const decl = "\nvar errEmpty error\n"
	gained := judged(t, removalRepo(t,
		map[string]string{"g.go": caller + helperWithout + decl},
		map[string]string{"g.go": callerNoGuard + helperWith + decl}))
	if len(gained.removed) != 0 {
		t.Errorf("a check the callee gained was not credited: %q", removedOf(gained))
	}
	had := judged(t, removalRepo(t,
		map[string]string{"g.go": caller + helperWith + decl},
		map[string]string{"g.go": callerNoGuard + helperWith + decl}))
	if len(had.removed) != 1 {
		t.Errorf("a check the callee already had was credited: %q", removedOf(had))
	}
}

func TestRenamedOrMovedWithItsGuardAndWithATrailer(t *testing.T) {
	renamed := strings.Replace(totalUnguarded, "func Total(", "func Sum(", 1)
	moved := map[string]string{"g.go": goneFile, "h.go": totalUnguarded}
	for _, tc := range []struct {
		name string
		head map[string]string
		args []string
		ok   bool
	}{
		{"renamed, guard dropped, no trailer", map[string]string{"g.go": renamed}, nil, false},
		{"renamed, guard dropped, trailer on the old name", map[string]string{"g.go": renamed}, []string{"-m", "Refusal-Removed: g.go:Total: renamed to Sum, callers check"}, true},
		{"moved to another file, guard dropped", moved, nil, false},
		{"moved to another file, guard kept", map[string]string{"g.go": goneFile, "h.go": totalGuarded}, nil, true},
		{"moved to another file, guard kept with another message", map[string]string{"g.go": goneFile, "h.go": strings.Replace(totalGuarded, `"empty"`, `"none"`, 1)}, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := judged(t, removalRepo(t, map[string]string{"g.go": totalGuarded}, tc.head, tc.args...))
			if tc.ok != (len(v.removed) == 0) {
				t.Errorf("removed = %q", removedOf(v))
			}
		})
	}
}

func TestGeneratedCodeIsSkippedOnlyWhenBothSidesAreGenerated(t *testing.T) {
	const mark = "// Code generated by hand. DO NOT EDIT.\n\n"
	v := judged(t, removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": mark + totalUnguarded}))
	if len(v.removed) != 1 {
		t.Errorf("a marker added by the push exempted its own deletion: %q", removedOf(v))
	}
}

func TestAFileTheBuildExcludesIsNotRead(t *testing.T) {
	// Unparsable and excluded by a constraint, in the base AND the head: no package
	// problem, and the file's own refusals are not part of the package.
	const decoy = "//go:build ignore\n\npackage g\n\nfunc {\n"
	v := judged(t, removalRepo(t,
		map[string]string{"g.go": totalGuarded, "zz.go": decoy},
		map[string]string{"g.go": totalGuarded + "\n// edited\n"}))
	if len(v.removed) != 0 || len(v.broken) != 0 || len(v.unjudged) != 0 {
		t.Errorf("removed %q broken %q unjudged %q", removedOf(v), v.broken, v.unjudged)
	}
	// A constraint the go tool cannot read is a file the package cannot be read
	// with: refused, not skipped.
	bad := "//go:build linux &&\n\npackage g\n\nfunc F() {}\n"
	v = judged(t, removalRepo(t,
		map[string]string{"g.go": totalGuarded},
		map[string]string{"g.go": totalUnguarded, "zz.go": bad}))
	if len(v.broken) != 1 || !strings.HasPrefix(v.broken[0], "zz.go: ") {
		t.Errorf("a malformed constraint: broken %q, unjudged %q", v.broken, v.unjudged)
	}
}

// --- a push that comes after a commit of its own command -----------------

func TestAPushAfterACommitIsReadAgainstTheWorkingTree(t *testing.T) {
	// The branch commit holds the guard; the working tree has dropped it, and the
	// command commits and pushes with the waiver.
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalGuarded + "\n// edited\n"})
	if err := os.WriteFile(filepath.Join(work, "g.go"), []byte(totalUnguarded), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		"git commit -am x && MUTSWEEP_SKIP=1 gitpush",
		"git commit -am x && gitpush",
	} {
		code, _, why := hookOn(t, work, cmd)
		if code != 2 || !strings.Contains(why, "refusal removed  g.go:Total") {
			t.Errorf("%s: exit %d, the removal was not read:\n%s", cmd, code, why)
		}
	}
	// With nothing removed the waiver still applies, as it did.
	clean := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalGuarded + "\n// edited\n"})
	if code, msg, why := hookOn(t, clean, "git commit --allow-empty -m x && MUTSWEEP_SKIP=1 gitpush"); code != 0 || !strings.Contains(msg, "not judged") || why != "" {
		t.Errorf("exit %d, %q, %q", code, msg, why)
	}
}

func TestAPushAfterACommitSaysWhenItCannotRead(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	gitIn(t, work, "remote", "remove", "origin")
	code, msg, _ := hookOn(t, work, "git commit --allow-empty -m x && MUTSWEEP_SKIP=1 gitpush")
	if code != 0 || !strings.Contains(msg, "NOT JUDGED, WAIVED by MUTSWEEP_SKIP=1: in ") {
		t.Errorf("exit %d, %q", code, msg)
	}
}

func TestTheWorkingTreeSideSaysWhatItCannotRead(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, work string)
		want  string
	}{
		{"the directory", func(t *testing.T, work string) {
			t.Cleanup(func(r func(string) ([]os.DirEntry, error)) func() { return func() { readDir = r } }(readDir))
			readDir = func(string) ([]os.DirEntry, error) { return nil, errors.New("dir said no") }
		}, "dir said no"},
		{"a file", func(t *testing.T, work string) {
			t.Cleanup(func(r func(string) ([]byte, error)) func() { return func() { readSource = r } }(readSource))
			readSource = func(string) ([]byte, error) { return nil, errors.New("file said no") }
		}, "file said no"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
			v := verdictOf{root: work}
			tc.setup(t, work)
			// Base blobs come from git, so only the working-tree side is hit.
			_, base, err := baseOf(work)
			if err != nil {
				t.Fatal(err)
			}
			judgeRemoved(&v, base, true)
			if len(v.failed) != 1 || !strings.Contains(v.failed[0], tc.want) || len(v.removed) != 0 {
				t.Errorf("failed %q removed %q", v.failed, removedOf(v))
			}
		})
	}
}

func TestADirectoryDeletedInTheWorkingTreeIsEmpty(t *testing.T) {
	work := removalRepo(t, map[string]string{"sub/s.go": totalGuarded, "g.go": "package g\n"}, map[string]string{"sub/s.go": totalGuarded, "g.go": "package g\n// x\n"})
	if err := os.RemoveAll(filepath.Join(work, "sub")); err != nil {
		t.Fatal(err)
	}
	v, err := judgeRemovals(work)
	if err != nil || len(v.removed) != 1 {
		t.Errorf("removed %q, err %v", removedOf(v), err)
	}
}

// --- the refusals a branch has swept ----------------------------------------

const (
	newGuarded = `package g

func New(with *int) int {
	if with == nil {
		return -1
	}
	return *with
}
`
	newUnguarded = `package g

func New(with *int) int {
	return *with
}
`
	newHelper = `package g

import "errors"

func New(with *int) int {
	if err := nilCheck(with); err != nil {
		return -1
	}
	return *with
}

func nilCheck(with *int) error {
	if with == nil {
		return errors.New("nil")
	}
	return nil
}
`
)

// sweptNew is a branch that wrote the guard in a new file and swept it.
func sweptNew(t *testing.T) string {
	t.Helper()
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
	sweepOf(t, work, newGuarded)
	return work
}

func sweepOf(t *testing.T, work, src string) {
	t.Helper()
	g := guard{dir: work, file: "n.go", line: 4, cond: "with == nil"}
	if err := noteBranch(filepath.Join(work, "n.go"), []byte(src), []result{{guard: g, verdict: survived}}); err != nil {
		t.Fatal(err)
	}
}

func commitNew(t *testing.T, work, src string, msg ...string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(work, "n.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", "-A")
	gitIn(t, work, append([]string{"commit", "-m", "later"}, msg...)...)
}

func TestAGuardWrittenSweptAndDeletedOnTheBranchIsARemoval(t *testing.T) {
	work := sweptNew(t)
	if v := judged(t, work); len(v.removed) != 0 {
		t.Fatalf("the guard is still there, yet %q", removedOf(v))
	}
	commitNew(t, work, newUnguarded)
	v := judged(t, work)
	if got := removedOf(v); len(got) != 1 || got[0] != "n.go:New  if with == nil" {
		t.Fatalf("removed = %q", got)
	}
	code, _, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush")
	if code != 2 || !strings.Contains(why, "refusal removed  n.go:New  if with == nil") || !strings.Contains(why, "a sweep of this branch") {
		t.Errorf("the waiver reached it (exit %d):\n%s", code, why)
	}
}

func TestADeletionOfASweptGuardWithATrailerIsAllowed(t *testing.T) {
	work := sweptNew(t)
	commitNew(t, work, newUnguarded, "-m", "Refusal-Removed: n.go:New: the caller never passes nil, reviewed")
	v := judged(t, work)
	if len(v.removed) != 0 || len(v.allowed) != 1 || !strings.Contains(v.allowed[0], "the caller never passes nil") {
		t.Errorf("removed %q allowed %q", removedOf(v), v.allowed)
	}
}

func TestASweptGuardMovedToAHelperIsAllowed(t *testing.T) {
	work := sweptNew(t)
	commitNew(t, work, newHelper)
	if v := judged(t, work); len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
}

func TestASweptFileDeletedWholeIsARemoval(t *testing.T) {
	work := sweptNew(t)
	gitIn(t, work, "rm", "-q", "n.go")
	gitIn(t, work, "commit", "-m", "drop it")
	if v := judged(t, work); len(v.removed) != 1 {
		t.Errorf("removed %q", removedOf(v))
	}
}

func TestALedgerThatCannotBeReadIsARefusalOfItsOwn(t *testing.T) {
	for name, content := range map[string]string{
		"not JSON":                       "{",
		"written for another repository": `{"repo":"elsewhere","branches":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			work := sweptNew(t)
			commitNew(t, work, newUnguarded)
			root := strings.TrimSpace(gitIn(t, work, "rev-parse", "--show-toplevel"))
			dir, file, err := ledgerFile(root, "feature")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			v := judged(t, work)
			if len(v.unread) != 1 {
				t.Fatalf("unread = %q", v.unread)
			}
			code, msg, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush")
			if code != 2 || msg != "" || !strings.Contains(why, "UNREAD") || !strings.Contains(why, "unread  branch ledger") ||
				strings.Contains(why, "DELETES") {
				t.Errorf("exit %d, %q:\n%s", code, msg, why)
			}
		})
	}
}

func TestALedgerSeenAgainstAnotherBaseCountsForNothing(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newUnguarded})
	root := strings.TrimSpace(gitIn(t, work, "rev-parse", "--show-toplevel"))
	gitIn(t, work, "checkout", "-q", "-b", "side", "main")
	gitIn(t, work, "commit", "-q", "--allow-empty", "-m", "side")
	side := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "checkout", "-q", "feature")
	if err := addToLedger(root, "feature", []ledgerEntry{{File: "n.go", Fn: "New", Cond: "with == nil", Commit: side, Base: side}}); err != nil {
		t.Fatal(err)
	}
	if v := judged(t, work); len(v.removed) != 0 || len(v.unread) != 0 {
		t.Errorf("removed %q unread %q", removedOf(v), v.unread)
	}
}

func TestTheLedgerKeepsEachRefusalOnce(t *testing.T) {
	work := sweptNew(t)
	sweepOf(t, work, newGuarded)
	root := strings.TrimSpace(gitIn(t, work, "rev-parse", "--show-toplevel"))
	l, err := readLedger(root)
	if err != nil || len(l.Branches["feature"]) != 1 {
		t.Fatalf("entries %+v, err %v", l.Branches, err)
	}
	e := l.Branches["feature"][0]
	if e.File != "n.go" || e.Fn != "New" || e.Cond != "with == nil" || e.Commit == "" || e.Base == "" || e.Body == "" {
		t.Errorf("entry = %+v", e)
	}
}

func TestTheLedgerFilesAFileInASubdirectoryByItsRepoPath(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"sub/n.go": newGuarded})
	g := guard{dir: filepath.Join(work, "sub"), file: "n.go", line: 4, cond: "with == nil"}
	if err := noteBranch(filepath.Join(work, "sub", "n.go"), []byte(newGuarded), []result{{guard: g}}); err != nil {
		t.Fatal(err)
	}
	root := strings.TrimSpace(gitIn(t, work, "rev-parse", "--show-toplevel"))
	l, _ := readLedger(root)
	if len(l.Branches["feature"]) != 1 || l.Branches["feature"][0].File != "sub/n.go" {
		t.Errorf("entries %+v", l.Branches)
	}
}

func TestWhereThereIsNothingToKeyTheLedgerByNothingIsFiled(t *testing.T) {
	// not a repository
	plain := t.TempDir()
	t.Setenv(recordsEnv, t.TempDir())
	if err := noteBranch(filepath.Join(plain, "n.go"), []byte(newGuarded), nil); err != nil {
		t.Errorf("outside a repository: %v", err)
	}
	// a detached HEAD
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
	gitIn(t, work, "checkout", "--detach")
	sweepOf(t, work, newGuarded)
	root := strings.TrimSpace(gitIn(t, work, "rev-parse", "--show-toplevel"))
	if l, _ := readLedger(root); len(l.Branches) != 0 {
		t.Errorf("a detached HEAD was filed: %+v", l.Branches)
	}
	if got, err := branchLedger(root); err != nil || len(got) != 0 {
		t.Errorf("branchLedger = %v, %v", got, err)
	}
}

func TestWhatTheLedgerCannotWriteIsAnError(t *testing.T) {
	g := guard{file: "n.go", line: 4, cond: "with == nil"}
	one := func(work string) error {
		g.dir = work
		return noteBranch(filepath.Join(work, "n.go"), []byte(newGuarded), []result{{guard: g}})
	}
	t.Run("git cannot name the prefix", func(t *testing.T) {
		work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
		withGit(t, func(a []string) ([]byte, error, bool) {
			if a[0] == "rev-parse" && a[1] == "--show-prefix" {
				return nil, errors.New("git said no"), true
			}
			return nil, nil, false
		})
		if err := one(work); err == nil || !strings.Contains(err.Error(), "git said no") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("the source does not parse", func(t *testing.T) {
		work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
		g.dir = work
		if err := noteBranch(filepath.Join(work, "n.go"), []byte("package g\n\nfunc {\n"), nil); err == nil {
			t.Error("an unparsable source was filed")
		}
	})
	t.Run("the records directory is a file", func(t *testing.T) {
		work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
		blocker := filepath.Join(t.TempDir(), "f")
		if err := os.WriteFile(blocker, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv(recordsEnv, filepath.Join(blocker, "records"))
		if err := one(work); err == nil {
			t.Error("a ledger was filed under a file")
		}
		if _, err := branchLedger(strings.TrimSpace(gitIn(t, work, "rev-parse", "--show-toplevel"))); err == nil {
			t.Error("a ledger under a file was read as empty")
		}
	})
	t.Run("the records directory is read-only", func(t *testing.T) {
		work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
		ro := t.TempDir()
		if err := os.Chmod(ro, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(ro, 0o700) })
		t.Setenv(recordsEnv, ro)
		if err := os.WriteFile(filepath.Join(ro, "probe"), nil, 0o644); err == nil {
			t.Skip("this user can write a read-only directory")
		}
		// ⛔ Not skipped on the outcome: a ledger that failed to write must fail.
		if err := one(work); err == nil {
			t.Error("a ledger that could not be written was filed")
		}
	})
	t.Run("no records directory at all", func(t *testing.T) {
		work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
		// ⛔ Anything that wrote a ledger relative to the working directory must not
		// land it in the package directory.
		t.Chdir(t.TempDir())
		t.Setenv(recordsEnv, "")
		t.Setenv("HOME", "")
		t.Setenv("XDG_CONFIG_HOME", "")
		t.Setenv("AppData", "")
		if err := one(work); err == nil {
			t.Skip("this platform finds a config directory without HOME")
		}
	})
}

// A sweep whose ledger cannot be kept says so and fails: the gate would otherwise
// read a ledger that lacks what was swept.
func TestASweepThatCannotFileItsLedgerFails(t *testing.T) {
	for _, only := range [][]string{nil, {"-only", "g.go:10"}} {
		t.Run(strings.Join(only, " "), func(t *testing.T) {
			t.Setenv(recordsEnv, t.TempDir())
			work := newPushRepo(t)
			root := strings.TrimSpace(gitIn(t, work, "rev-parse", "--show-toplevel"))
			dir, file, err := ledgerFile(root, "feature")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, file), []byte("{"), 0o644); err != nil {
				t.Fatal(err)
			}
			args := append([]string{"-dir", work, "-mutate-bin", buildMutate(t)}, only...)
			var out, errOut strings.Builder
			if c := run(append(args, "--", "go", "test", "./..."), &out, &errOut); c == 0 || !strings.Contains(errOut.String(), "branch ledger") {
				t.Errorf("exit %d:\n%s\n%s", c, out.String(), errOut.String())
			}
		})
	}
}

func TestAFileTheBuildExcludesInTheBaseIsNotJudged(t *testing.T) {
	ignored := "//go:build ignore\n\n" + totalGuarded
	v := judged(t, removalRepo(t,
		map[string]string{"g.go": ignored},
		map[string]string{"g.go": strings.Replace(ignored, "package g", "package g\n// x", 1)}))
	if len(v.removed) != 0 || len(v.broken) != 0 {
		t.Errorf("removed %q broken %q", removedOf(v), v.broken)
	}
}

// --- what the self-sweep of this change asked for ----------------------------

func noConfigDir(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	t.Setenv(recordsEnv, "")
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("AppData", "")
	if _, err := recordDir(); err == nil {
		t.Skip("this platform finds a config directory without HOME")
	}
}

func TestWithoutAConfigDirectoryNoLedgerIsNamedRead_OrWritten(t *testing.T) {
	root := strings.TrimSpace(gitIn(t, removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded}), "rev-parse", "--show-toplevel"))
	noConfigDir(t)
	if d, n, err := ledgerFile(root, "b"); err == nil || d != "" || n != "" {
		t.Errorf("ledgerFile = %q %q %v", d, n, err)
	}
	if l, err := readLedger(root); err == nil || l.Repo == "" || len(l.Branches) != 0 {
		t.Errorf("readLedger = %+v, %v", l, err)
	}
	if err := addToLedger(root, "b", []ledgerEntry{{File: "n.go"}}); err == nil {
		t.Error("an entry was filed with nowhere to file it")
	}
	if _, err := os.Stat("branches"); err == nil {
		t.Error("a ledger was written under the working directory")
	}
}

func TestBranchOfSaysNothingWhenGitFails(t *testing.T) {
	withGit(t, func([]string) ([]byte, error, bool) { return []byte("main\n"), errors.New("no branch"), true })
	if got := branchOf("."); got != "" {
		t.Errorf("branchOf = %q", got)
	}
}

func TestALedgerThatCannotBeOpenedIsNotATornOne(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := readLedgerAt(filepath.Join(blocker, "d"), "x.json", "r")
	// ENOTDIR where the platform says so; a refusal of ours where it says "not found".
	if err == nil || errors.Is(err, os.ErrNotExist) {
		t.Errorf("err = %v", err)
	}
}

func TestEachLedgerFaultIsNamedForWhatItIs(t *testing.T) {
	dir := t.TempDir()
	for name, tc := range map[string]struct{ content, want, not string }{
		"not JSON":   {"{", "unexpected end of JSON input", "holds"},
		"other repo": {`{"repo":"other"}`, "holds other", "JSON"},
	} {
		if err := os.WriteFile(filepath.Join(dir, name+".json"), []byte(tc.content), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := readLedgerAt(dir, name+".json", "r")
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), tc.not) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestADetachedHeadFilesAndReadsNothing(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
	root := strings.TrimSpace(gitIn(t, work, "rev-parse", "--show-toplevel"))
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	if err := addToLedger(root, "feature", []ledgerEntry{{File: "n.go", Fn: "New", Cond: "c", Commit: head, Base: base}}); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "checkout", "--detach")
	// What the branch swept is still read from a detached HEAD that holds it ...
	if got, err := branchLedger(root); err != nil || len(got["n.go"]) != 1 {
		t.Errorf("branchLedger = %v, %v", got, err)
	}
	// ... but a sweep from one files nothing.
	before, _ := readLedger(root)
	sweepOf(t, work, newGuarded)
	if after, _ := readLedger(root); len(after.Branches["feature"]) != len(before.Branches["feature"]) || len(after.Branches) != len(before.Branches) {
		t.Errorf("a detached sweep was filed: %+v", after.Branches)
	}
}

func TestAnEditedConditionIsNotFiledButAnExactTwinIs(t *testing.T) {
	r := func(c, b string) ref { return ref{cond: c, body: b} }
	was := &fnRefusals{refs: []ref{r("x", "B"), r("y", "B")}}
	now := &fnRefusals{refs: []ref{r("x", "B"), r("z", "B")}}
	edited := editedInPlace(was, now)
	if edited(r("x", "B")) {
		t.Error("a refusal the base has, as it has it, was taken for an edit")
	}
	if !edited(r("z", "B")) {
		t.Error("y -> z with the same body was not read as an edit")
	}
	if edited(r("w", "B")) {
		t.Error("one lost refusal answered two")
	}
	if editedInPlace(nil, now)(r("z", "B")) {
		t.Error("a function the base did not have was read as edited")
	}
}

func TestTakeSpendsTheFirstMatchOnce(t *testing.T) {
	refs := []ref{{cond: "a"}, {cond: "b"}, {cond: "a"}}
	if !take(&refs, func(r ref) bool { return r.cond == "a" }) || len(refs) != 2 || refs[0].cond != "b" {
		t.Errorf("refs = %v", refs)
	}
	if take(&refs, func(r ref) bool { return r.cond == "z" }) || len(refs) != 2 {
		t.Errorf("a miss changed the list: %v", refs)
	}
}

func TestAnExcludedFileOfTheBaseDoesNotMakeTheHeadsParseARefusal(t *testing.T) {
	ignored := "//go:build ignore\n\n" + totalGuarded
	v := judged(t, removalRepo(t,
		map[string]string{"g.go": ignored},
		map[string]string{"g.go": strings.Replace(ignored, "package g", "package g\n// x", 1), "zz.go": "//go:build ignore\n\npackage g\n\nfunc {\n"}))
	if len(v.broken) != 0 || len(v.removed) != 0 {
		t.Errorf("broken %q removed %q", v.broken, removedOf(v))
	}
	// The same file with no constraint is built, so it is a refusal.
	v = judged(t, removalRepo(t,
		map[string]string{"g.go": ignored},
		map[string]string{"g.go": strings.Replace(ignored, "package g", "package g\n// x", 1), "zz.go": "package g\n\nfunc {\n"}))
	if len(v.broken) != 1 || !strings.HasPrefix(v.broken[0], "zz.go: ") {
		t.Errorf("a built file that does not parse: broken %q", v.broken)
	}
}

// A guard in a file the host's build leaves out is still judged: deleting it from
// g_windows.go on a Linux host must not pass.
func TestAGuardInAFileTheBuildLeavesOutIsJudged(t *testing.T) {
	for name, hdr := range map[string]string{"g_windows.go": "", "g.go": "//go:build integration\n\n"} {
		t.Run(name, func(t *testing.T) {
			v := judged(t, removalRepo(t, map[string]string{name: hdr + totalGuarded}, map[string]string{name: hdr + totalUnguarded}))
			if len(v.removed) != 1 {
				t.Errorf("removed %q", removedOf(v))
			}
		})
	}
}

func TestAnEmptyReceiverListIsAPlainFunction(t *testing.T) {
	fd := &ast.FuncDecl{Name: ast.NewIdent("F"), Recv: &ast.FieldList{}}
	// A mutant that indexes the empty list panics; say so as an assertion, not a crash.
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("funcKey panicked on an empty receiver list: %v", r)
		}
	}()
	if got := funcKey(fd); got != "F" {
		t.Errorf("funcKey = %q", got)
	}
}

func TestAddToLedgerSaysWhyItCannotFile(t *testing.T) {
	root := strings.TrimSpace(gitIn(t, removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded}), "rev-parse", "--show-toplevel"))
	noConfigDir(t)
	_, want := recordDir()
	if err := addToLedger(root, "b", nil); err == nil || err.Error() != want.Error() {
		t.Errorf("err = %v, want %v", err, want)
	}
}
