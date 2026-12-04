package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func rootOf(t *testing.T, work string) string {
	t.Helper()
	return strings.TrimSpace(gitIn(t, work, "rev-parse", "--show-toplevel"))
}

// The ledger is the repository's, not a working directory's: a linked worktree and
// the main one name the same common directory, absolute even where git says ".git".
func TestTheCommonDirectoryIsTheSameForEveryWorktree(t *testing.T) {
	work, _ := ledgerRepo(t)
	root := rootOf(t, work)
	main, err := commonDir(root)
	if err != nil || !filepath.IsAbs(main) {
		t.Fatalf("commonDir = %q, %v", main, err)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, work, "worktree", "add", "-q", "-b", "side", wt)
	other, err := commonDir(wt)
	if err != nil || other != main {
		t.Errorf("linked worktree: %q, %v; main %q", other, err, main)
	}
	d1, n1, _ := ledgerFile(root, "a")
	d2, n2, _ := ledgerFile(wt, "b")
	if d1 != d2 || n1 != n2 {
		t.Errorf("two worktrees, two ledgers: %s/%s and %s/%s", d1, n1, d2, n2)
	}
}

func TestACommonDirectoryGitCannotNameIsAnError(t *testing.T) {
	work, _ := ledgerRepo(t)
	root := rootOf(t, work)
	withGit(t, func(a []string) ([]byte, error, bool) {
		if a[0] == "rev-parse" && a[1] == "--git-common-dir" {
			return nil, errors.New("git said no"), true
		}
		return nil, nil, false
	})
	if _, err := commonDir(root); err == nil || !strings.Contains(err.Error(), "git said no") {
		t.Errorf("commonDir err = %v", err)
	}
	if _, err := readLedger(root); err == nil {
		t.Error("a ledger of an unnamed repository was read as empty")
	}
	if err := addToLedger(root, "b", nil); err == nil {
		t.Error("an entry was filed under an unnamed repository")
	}
	if _, _, err := ledgerFile(root, "b"); err == nil {
		t.Error("an unnamed repository has a ledger file")
	}
}

// A deleted ledger is not "never swept": the marker says one was written.
func TestADeletedLedgerIsUnreadNotEmpty(t *testing.T) {
	work, _ := ledgerRepo(t)
	root := rootOf(t, work)
	dir, name, _ := ledgerFile(root, "feature")
	common, _ := commonDir(root)
	if _, err := os.Stat(markerAt(common)); err != nil {
		t.Fatalf("no marker after a sweep: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
	if _, err := readLedger(root); err == nil || !strings.Contains(err.Error(), "deleted") || !strings.Contains(err.Error(), "mutsweep-ledger") {
		t.Errorf("readLedger err = %v", err)
	}
	if err := addToLedger(root, "feature", []ledgerEntry{{File: "n.go"}}); err == nil {
		t.Error("a deleted ledger was healed by a new sweep")
	}
	if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
		t.Error("a ledger was written over a deleted one")
	}
	// The limit: with the marker gone too, nothing says a ledger existed.
	if err := os.Remove(markerAt(common)); err != nil {
		t.Fatal(err)
	}
	if l, err := readLedger(root); err != nil || len(l.Branches) != 0 {
		t.Errorf("both gone: %+v, %v", l, err)
	}
}

func TestAnAlteredLedgerIsUnread(t *testing.T) {
	work, _ := ledgerRepo(t)
	root := rootOf(t, work)
	common, _ := commonDir(root)
	dir, name, _ := ledgerFile(root, "feature")
	if err := os.WriteFile(filepath.Join(dir, name), []byte(`{"repo":"`+common+`","branches":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readLedger(root); err == nil || !strings.Contains(err.Error(), "altered") {
		t.Errorf("readLedger err = %v", err)
	}
	code, _, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush")
	if code != 2 || !strings.Contains(why, "UNREAD") {
		t.Errorf("exit %d\n%s", code, why)
	}
}

func TestAMarkerThatCannotBeReadIsAnError(t *testing.T) {
	work, _ := ledgerRepo(t)
	root := rootOf(t, work)
	common, _ := commonDir(root)
	if err := os.Remove(markerAt(common)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(markerAt(common), 0o755); err != nil { // a directory cannot be read as a file
		t.Fatal(err)
	}
	if _, err := readLedger(root); err == nil {
		t.Error("an unreadable marker was read as absent")
	}
}

func TestAMarkerThatCannotBeWrittenIsAnError(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"n.go": newGuarded})
	root := rootOf(t, work)
	common, _ := commonDir(root)
	if err := os.Chmod(common, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(common, 0o700) })
	if err := addToLedger(root, "feature", []ledgerEntry{{File: "n.go"}}); err == nil {
		t.Skip("this user can write a read-only directory")
	}
}

// A base file the build leaves out and that does not parse holds no refusal: it is
// not read, not refused, not said.
func TestAnExcludedBaseFileThatDoesNotParseHoldsNothing(t *testing.T) {
	bad := "//go:build ignore\n\npackage g\n\nfunc {\n"
	v := judged(t, removalRepo(t, map[string]string{"g.go": bad}, map[string]string{"g.go": bad + "// x\n"}))
	if len(v.removed) != 0 || len(v.broken) != 0 || len(v.unjudged) != 0 || len(v.failed) != 0 {
		t.Errorf("removed %q broken %q unjudged %q failed %q", removedOf(v), v.broken, v.unjudged, v.failed)
	}
}

// A base file the build left out, that does not parse, can become a BUILT file that
// does not parse: that is the head's refusal.
func TestABaseFileOutOfTheBuildThatTheHeadBuildsAndBreaksIsRefused(t *testing.T) {
	v := judged(t, removalRepo(t,
		map[string]string{"g.go": "//go:build ignore\n\npackage g\n\nfunc {\n"},
		map[string]string{"g.go": "package g\n\nfunc {\n"}))
	if len(v.broken) != 1 || !strings.HasPrefix(v.broken[0], "g.go: ") {
		t.Errorf("broken %q", v.broken)
	}
}

// A ledger that exists but cannot be read is an error, not an empty ledger.
func TestALedgerThatIsADirectoryCannotBeRead(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "x.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	l, err := readLedgerAt(dir, "x.json", "r")
	if err == nil {
		t.Fatalf("a directory was read as a ledger: %+v", l)
	}
	// The read's own error, not a parse of the empty bytes it left behind.
	if strings.Contains(err.Error(), "branch ledger") {
		t.Errorf("err = %v", err)
	}
}

func TestUnderADirectory(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		path string
		want bool
	}{
		"a directory":           {dir, true},
		"a path yet to be made": {filepath.Join(dir, "a", "b"), true},
		"a path under a file":   {filepath.Join(file, "a", "b"), false},
	} {
		if got := underADirectory(tc.path); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	old := statPath
	t.Cleanup(func() { statPath = old })
	calls := 0
	statPath = func(string) (os.FileInfo, error) {
		// A walk that never reaches the root would loop for ever: after a bound
		// it sees a directory, so the loop ends and the assertion below fails.
		if calls++; calls > 1000 {
			return old(dir)
		}
		return nil, errors.New("no stat")
	}
	if underADirectory(filepath.Join(dir, "a")) {
		t.Error("a root that cannot be read is a directory")
	}
	// A ledger "not found" under a place that is no directory is unread, not empty
	// (what Windows says for a path under a file).
	if _, err := readLedgerAt(filepath.Join(dir, "none"), "x.json", "r"); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("err = %v", err)
	}
}

// Which entries apply: the merge base is an ancestor of HEAD, and the branch is
// this one, or the commit is in HEAD's history, or it is no object here.
func TestWhichLedgerEntriesApply(t *testing.T) {
	work, base := ledgerRepo(t)
	root := rootOf(t, work)
	if err := os.WriteFile(filepath.Join(work, "k.go"), []byte("package g\n\nfunc K(x int) int {\n\tif x < 0 {\n\t\treturn 0\n\t}\n\treturn x\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", "k.go")
	gitIn(t, work, "commit", "-qm", "k")
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "checkout", "-q", "-b", "side", "main")
	if err := os.WriteFile(filepath.Join(work, "side.txt"), []byte("s\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", "side.txt")
	gitIn(t, work, "commit", "-qm", "side")
	sideHead := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "checkout", "-q", "feature")
	e := func(file, commit, b string) ledgerEntry {
		return ledgerEntry{File: file, Fn: "F", Cond: "c", Body: "b", Commit: commit, Base: b}
	}
	kept := e("k.go", head, base)
	kept.Fn, kept.Cond = "K", "x < 0"
	for br, es := range map[string][]ledgerEntry{
		"other":   {e("history.go", head, base), e("unknown.go", fakeID, base), e("foreign.go", sideHead, base), e("moved.go", head, fakeID), kept},
		"feature": {e("mine.go", sideHead, base)}, // a rebased branch: its commits are gone, its name is not
	} {
		if err := addToLedger(root, br, es); err != nil {
			t.Fatal(err)
		}
	}
	got, err := branchLedger(root)
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]bool{
		"g.go":       true,  // the reviewer's entry: its commit is no object here
		"k.go":       true,  // another branch's, in HEAD's history, its commit holds the guard
		"history.go": false, // in HEAD's history, but that commit lacks the guard: a draft
		"unknown.go": true,  // no such commit
		"foreign.go": false, // another branch's, in a history HEAD does not hold
		"moved.go":   false, // its merge base is not HEAD's ancestor
		"mine.go":    false, // this branch's, its commit is known and lacks the guard
	} {
		if (len(got[file]) == 1) != want {
			t.Errorf("%s: applies = %v, want %v (got %v)", file, len(got[file]) == 1, want, got[file])
		}
	}
}
