package main

// Tests of the fixes to the second security review of go-fleettools/mutate#69
// (review69_sec2_test.go holds the witnesses): every refusal added there has a
// test whose failure names it.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRefspecsOfReadsOnlyWhatTheShellHandsOverUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"no remote", nil, ""},
		{"remote only", []string{"origin"}, ""},
		{"one refspec", []string{"origin", "feature"}, "feature"},
		{"two refspecs", []string{"origin", "a", "+b:refs/heads/x"}, "a +b:refs/heads/x"},
		{"bare option", []string{"-u", "origin", "feature"}, "feature"},
		{"option after", []string{"origin", "feature", "--force"}, "feature"},
		{"option with =", []string{"--recurse-submodules=check", "origin", "feature"}, "feature"},
		{"option with value", []string{"-o", "ci.skip", "origin", "feature"}, "feature"},
		{"revision syntax", []string{"origin", "HEAD~2:refs/heads/x", "v1^"}, "HEAD~2:refs/heads/x v1^"},
		{"comment word", []string{"origin", "feature", "#", "decl"}, unparsableRefs},
		{"redirection word", []string{"origin", "feature", ">", "decl"}, unparsableRefs},
		{"redirection glued", []string{"origin", "feature", "2>/dev/null"}, unparsableRefs},
		{"double quotes", []string{"origin", `"feature"`}, unparsableRefs},
		{"single quotes", []string{"origin", `'feature'`}, unparsableRefs},
		{"expansion", []string{"origin", "$B"}, unparsableRefs},
		{"substitution", []string{"origin", "`b`"}, unparsableRefs},
		{"escape", []string{"origin", `a\ b`}, unparsableRefs},
		{"glob", []string{"origin", "feat*"}, unparsableRefs},
		{"tilde word", []string{"origin", "~root"}, unparsableRefs},
		{"background", []string{"origin", "feature", "&"}, unparsableRefs},
		{"unknown arity", []string{"origin", "feature", "--recurse-submodules", "check"}, unparsableRefs},
		{"option value missing", []string{"origin", "feature", "-o"}, unparsableRefs},
		{"option value not plain", []string{"-o", "$X", "origin", "feature"}, unparsableRefs},
		{"empty word", []string{"origin", ""}, unparsableRefs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := refspecsOf(tc.args); got != tc.want {
				t.Errorf("refspecsOf(%q) = %q, want %q", tc.args, got, tc.want)
			}
		})
	}
}

// A refspec the command cannot be read for sends nothing nameable: no tip, so no
// declaration is read, whatever local branch the words resolve to.
func TestPushedTipsOfAnUnparsableCommandIsEmptyNotHEAD(t *testing.T) {
	work := newPushRepo(t)
	tips := pushedTips(work, unparsableRefs)
	if tips == nil || len(tips) != 0 {
		t.Errorf("tips = %#v, want an empty non-nil list (nil means HEAD)", tips)
	}
}

func TestPushedTipsKeepsOnlyTheTipsThatCarryHEAD(t *testing.T) {
	work := newPushRepo(t)
	head := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "commit", "--allow-empty", "-m", "ahead")
	ahead := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	tips := pushedTips(work, "HEAD HEAD~1:refs/heads/behind")
	if len(tips) != 2 || tips[0] != ahead || tips[1] != head {
		t.Errorf("tips = %v, want HEAD %s and %s: a ref below HEAD publishes the commits it holds too", tips, ahead, head)
	}
	if tips := pushedTips(work, "HEAD~1"); len(tips) != 1 || tips[0] != head {
		t.Errorf("tips = %#v, want [%s]: a push of HEAD~1 alone still publishes what it holds", tips, head)
	}
}

func TestPushedTipsRefusesMoreWordsThanTheBound(t *testing.T) {
	work := newPushRepo(t)
	at := func(n int) []string {
		return pushedTips(work, strings.TrimSpace(strings.Repeat("HEAD ", n)))
	}
	if got := at(maxPushedTips); len(got) != maxPushedTips {
		t.Errorf("%d words resolved to %d tips, want all of them", maxPushedTips, len(got))
	}
	if got := at(maxPushedTips + 1); got == nil || len(got) != 0 {
		t.Errorf("%d words resolved to %#v, want a refusal (empty, non-nil)", maxPushedTips+1, got)
	}
}

// The declaration is in the history of EVERY pushed ref that carries the survivor:
// a second ref that holds it too is no obstacle.
func TestDeclarationHeldByEveryCarryingRefIsAccepted(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	gitIn(t, work, "commit", "--allow-empty", "-m", "declare", "-m", review69Trailer)
	gitIn(t, work, "branch", "tmp")
	code, msg, why := hookOn(t, work, "gitpush origin feature tmp:refs/heads/tmp")
	if code != 0 {
		t.Errorf("exit %d, want 0: both refs hold the declaration:\n%s\n%s", code, msg, why)
	}
}

// The intersection keeps a declaration only when every tip holds it, whatever the
// order of the tips.
func TestLoadEquivalentsIntersectsTheTips(t *testing.T) {
	work := newPushRepo(t)
	base := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "commit", "--allow-empty", "-m", "declare", "-m", review69Trailer)
	with := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "commit", "--allow-empty", "-m", "descendant")
	child := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "checkout", "-q", "-b", "other", base)
	gitIn(t, work, "commit", "--allow-empty", "-m", "unrelated")
	without := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	for _, tc := range []struct {
		tips []string
		want int
	}{
		{[]string{with}, 1},
		{[]string{with, child}, 1},
		{[]string{with, without}, 0},
		{[]string{without, with}, 0},
		{[]string{without}, 0},
	} {
		q, err := loadEquivalents(work, base, tc.tips...)
		if err != nil {
			t.Fatal(err)
		}
		if len(q.decls) != tc.want {
			t.Errorf("tips %v: %d declarations, want %d", tc.tips, len(q.decls), tc.want)
		}
	}
}

func TestADeclarationAfterADividerIsNotReadAndIsReported(t *testing.T) {
	work := newPushRepo(t)
	base := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "commit", "--allow-empty", "-m", "subject", "-m", "body\n---\n"+review69Trailer)
	q, err := loadEquivalents(work, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(q.decls) != 0 {
		t.Errorf("%d declarations read from a message whose last paragraph is not a trailer block", len(q.decls))
	}
	if !q.stray["g.go:Check"] {
		t.Errorf("the declaration outside the trailer block was not reported: %v", q.stray)
	}
}

func citationRepo(t *testing.T) string {
	t.Helper()
	work := newPushRepo(t)
	if err := os.WriteFile(filepath.Join(work, "cited.txt"), []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", "cited.txt")
	gitIn(t, work, "commit", "-m", "a cited file")
	old := modCacheDir
	t.Cleanup(func() { modCacheDir = old })
	modCacheDir = func() string { return "" }
	return work
}

func TestCitationsOfAProofAreBoundedAtTheLimit(t *testing.T) {
	work := citationRepo(t)
	proof := func(bogus int) string {
		// Two spaces: the pattern consumes the separator after a citation.
		return strings.Repeat("no.such:1  ", bogus) + "cited.txt:2"
	}
	if !citationsOK(work, nil, "g.go", proof(maxCitations-1)) {
		t.Errorf("%d citations, the last one valid: refused, the bound is %d", maxCitations, maxCitations)
	}
	if citationsOK(work, nil, "g.go", proof(maxCitations)) {
		t.Errorf("%d citations accepted, the bound is %d", maxCitations+1, maxCitations)
	}
}

func TestCitationsBoundIsReportedThroughTheRefusal(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	// "(x:1)(y:1)": each token brings its own separators, and the commit message
	// keeps them (white space runs are collapsed on the way).
	proof := strings.Repeat("(no.such:1)", maxCitations) + "(g.go:5-8)"
	gitIn(t, work, "commit", "--allow-empty", "-m", "declare", "-m", "Mutant-Equivalent: g.go:Check: n > 100: "+proof)
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("exit %d, want 2: %d citations are over the bound:\n%s\n%s", code, maxCitations+1, msg, why)
	}
}

func TestRequiredModuleVersionMustBeAVersion(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	cache := t.TempDir()
	dir := filepath.Join(cache, "example.com", "m@v1.0.0", "x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("a\nb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := modCacheDir
	defer func() { modCacheDir = old }()
	modCacheDir = func() string { return cache }
	for _, tc := range []struct {
		version string
		want    bool
	}{
		{"v1.0.0/x", false},
	} {
		req := "module example.com/g\n\ngo 1.27\n\nrequire example.com/m " + tc.version + "\n"
		if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte(req), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, work, "commit", "-qam", "go.mod "+tc.version)
		// "v1.0.0/x" is no version: it would name cache/example.com/m@v1.0.0/x, the
		// directory of another path, and the citation of f.txt would be read there.
		if got := citedInModule(work, []string{"HEAD"}, "g.go", cite{path: "example.com/m/f.txt", from: 1, to: 2}); got != tc.want {
			t.Errorf("version %q: citation valid = %v, want %v", tc.version, got, tc.want)
		}
	}
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte("module example.com/g\n\ngo 1.27\n\nrequire example.com/m v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "commit", "-qam", "a version")
	if !citedInModule(work, []string{"HEAD"}, "g.go", cite{path: "example.com/m/x/f.txt", from: 1, to: 2}) {
		t.Error("a citation of a file of a required module at its pinned version was refused")
	}
}

func TestRequiredModulePathMustBeAModulePath(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	cache := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cache, "example.com", "m@v1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "example.com", "m@v1.0.0", "f.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := modCacheDir
	defer func() { modCacheDir = old }()
	modCacheDir = func() string { return cache }
	// "example.com/m/" ends in a slash: CheckPath refuses it, the cache path it
	// builds is the same directory as a valid one.
	if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte("module example.com/g\n\ngo 1.27\n\nrequire example.com/m/ v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "commit", "-qam", "a module path with a trailing slash")
	if citedInModule(work, []string{"HEAD"}, "g.go", cite{path: "example.com/m//f.txt", from: 1, to: 1}) {
		t.Error("a citation was validated against a module path the go command refuses")
	}
}

func TestUnderDirIsStrict(t *testing.T) {
	sep := string(filepath.Separator)
	dir := filepath.Join(sep, "cache")
	for _, tc := range []struct {
		file string
		want bool
	}{
		{filepath.Join(dir, "m@v1", "f"), true},
		{filepath.Join(dir, "..", "outside"), false},
		{filepath.Join(sep, "other", "f"), false},
		{dir, false},
		{filepath.Join(dir, "..cache", "f"), true},
	} {
		if got := underDir(dir, tc.file); got != tc.want {
			t.Errorf("underDir(%q, %q) = %v, want %v", dir, tc.file, got, tc.want)
		}
	}
}
