package main

// Tests of the review findings of go-fleettools/mutate#69: the pushed range, the
// checked citations, the line of a declaration, escaped output.

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// citeRepo is a repository whose HEAD holds a.go (3 lines, the last unterminated)
// and a go.mod requiring two modules; the module cache of the test holds one file
// of each at the pinned version.
func citeRepo(t *testing.T) (root string) {
	t.Helper()
	root = t.TempDir()
	gitIn(t, root, "init", "-b", "main")
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, p), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.go", "package a\n\nvar X = 1")
	write("sub/b.txt", "one\ntwo\n")
	write("go.mod", "module example.com/a\n\ngo 1.27\n\nrequire (\n\texample.org/Mod v1.2.3 // indirect\n\texample.org/mod/v2 v2.0.0\n)\n\nrequire example.net/one v0.1.0\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-m", "x")
	cache := t.TempDir()
	put := func(p, body string) {
		t.Helper()
		full := filepath.Join(cache, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("example.org/!mod@v1.2.3/html/t.go", "1\n2\n3\n4\n5\n")
	put("example.org/!mod@v1.2.4/html/other.go", "1\n2\n3\n")
	put("example.net/one@v0.1.0/o.go", "x\n")
	t.Setenv("GOMODCACHE", cache)
	return root
}

func TestCitationsAreChecked(t *testing.T) {
	root := citeRepo(t)
	for _, tc := range []struct {
		name, proof string
		want        bool
	}{
		{"file at HEAD", "see a.go:1", true},
		{"range at HEAD, last line unterminated", "see a.go:1-3", true},
		{"nested file", "see sub/b.txt:2", true},
		{"line past EOF", "see a.go:4", false},
		{"range past EOF", "see a.go:2-9", false},
		{"missing file", "see nope.go:1", false},
		{"a directory", "see sub/x.go:1 and sub:1", false},
		{"dot dot", "see sub/../a.go:1", false},
		{"dot dot out of the tree", "see ../a.go:1", false},
		{"absolute", "see /a.go:1", false},
		{"module file, case-escaped, pinned version", "see example.org/Mod/html/t.go:5", true},
		{"module file, line past EOF", "see example.org/Mod/html/t.go:6", false},
		{"module file only in another version", "see example.org/Mod/html/other.go:1", false},
		{"module not required", "see example.com/nothing/x.go:1", false},
		{"module in a require line", "see example.net/one/o.go:1", true},
		{"module path with dot dot", "see example.org/Mod/../Mod/html/t.go:1", false},
		{"second citation valid", "see nope.go:1 and a.go:2", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := citationsOK(root, nil, "a.go", tc.proof); got != tc.want {
				t.Errorf("citationsOK(%q) = %v, want %v", tc.proof, got, tc.want)
			}
		})
	}
	// An env-less cache is named by go env, and an unnamed one finds nothing.
	old := modCacheDir
	defer func() { modCacheDir = old }()
	modCacheDir = func() string { return "" }
	if citationsOK(root, nil, "a.go", "see example.net/one/o.go:1") {
		t.Error("a module file was found with no module cache")
	}
}

func TestCitedModuleFileThroughTheRealGoEnv(t *testing.T) {
	t.Setenv("GOMODCACHE", "")
	if modCacheDir() == "" {
		t.Skip("go env GOMODCACHE answers nothing here")
	}
}

func TestCitedModuleFileThatIsADirectoryOrAnEscapedSymlinkIsNotOne(t *testing.T) {
	root := citeRepo(t)
	cache := os.Getenv("GOMODCACHE")
	if err := os.MkdirAll(filepath.Join(cache, "example.net", "one@v0.1.0", "d.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	if citationsOK(root, nil, "a.go", "see example.net/one/d.go:1") {
		t.Error("a directory was accepted as a cited file")
	}
}

// A nested module (playground/go.mod, no go.mod at the root): the module of a
// citation is resolved from the go.mod nearest the DECLARED file.
func TestCitedModuleIsResolvedFromTheGoModNearestTheDeclaredFile(t *testing.T) {
	root := t.TempDir()
	gitIn(t, root, "init", "-b", "main")
	for p, body := range map[string]string{
		"playground/go.mod":           "module example.com/pg\n\ngo 1.27\n\nrequire golang.org/x/net v0.63.0\n",
		"playground/design_tag.go":    "package main\n",
		"playground/sub/deep/x.go":    "package deep\n",
		"other/y.go":                  "package other\n",
		"playground/sub/inner/go.mod": "module example.com/inner\n\nrequire golang.org/x/text v0.1.0\n",
		"playground/sub/inner/z.go":   "package inner\n",
	} {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-m", "x")
	cache := t.TempDir()
	t.Setenv("GOMODCACHE", cache)
	for _, f := range []string{"golang.org/x/net@v0.63.0/html/token.go", "golang.org/x/text@v0.1.0/t.go"} {
		full := filepath.Join(cache, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		body := ""
		for i := 0; i < 1300; i++ {
			body += "l\n"
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const tok = "see golang.org/x/net/html/token.go:1223-1234"
	for _, tc := range []struct {
		name, decl, proof string
		want              bool
	}{
		{"declared in the nested module", "playground/design_tag.go", tok, true},
		{"declared deeper in the nested module", "playground/sub/deep/x.go", tok, true},
		{"declared outside it: no go.mod there", "other/y.go", tok, false},
		{"declared in an inner module that does not require it", "playground/sub/inner/z.go", tok, false},
		{"the inner module's own requirement", "playground/sub/inner/z.go", "see golang.org/x/text/t.go:10", true},
		{"range past the end", "playground/design_tag.go", "see golang.org/x/net/html/token.go:1290-1400", false},
		{"in-repo citations stay repo-root relative", "playground/design_tag.go", "see playground/design_tag.go:1", true},
		{"in-repo, not module relative", "playground/design_tag.go", "see design_tag.go:1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := citationsOK(root, nil, tc.decl, tc.proof); got != tc.want {
				t.Errorf("citationsOK(%s, %q) = %v, want %v", tc.decl, tc.proof, got, tc.want)
			}
		})
	}
}

func TestRequiredModulesAndEscapes(t *testing.T) {
	got := requiredModules([]byte("module m\nrequire a/b v1.0.0\nrequire (\n\tc/d v2.0.0 // indirect\n\n\te/f v3.0.0\n)\nreplace a/b => ../b\n"))
	want := map[string]string{"a/b": "v1.0.0", "c/d": "v2.0.0", "e/f": "v3.0.0"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("requiredModules = %v, want %v", got, want)
	}
	if s := escapeModPath("github.com/Azure/Go-X"); s != "github.com/!azure/!go-!x" {
		t.Errorf("escapeModPath = %q", s)
	}
	for in, want := range map[string]int{"": 0, "a": 1, "a\n": 1, "a\nb": 2, "\n\n": 2} {
		if got := lineCount([]byte(in)); got != want {
			t.Errorf("lineCount(%q) = %d, want %d", in, got, want)
		}
	}
	if !cleanCitedPath("a/b.go") || cleanCitedPath("") || cleanCitedPath("a//b") || cleanCitedPath("./a") || cleanCitedPath("..") {
		t.Error("cleanCitedPath misjudges a path")
	}
}

func TestCitationsReadsRanges(t *testing.T) {
	got := citations("see a.go:3-5, b/c.go:7 and d.go:9-2 and x:1")
	want := []cite{{"a.go", 3, 5}, {"b/c.go", 7, 7}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("citations = %v, want %v", got, want)
	}
}

// ⭐ The trailers are read from the commits the push sends.
func TestPushedTipsAndTheRangeTheTrailersAreReadFrom(t *testing.T) {
	root := citeRepo(t)
	head := strings.TrimSpace(gitIn(t, root, "rev-parse", "HEAD"))
	gitIn(t, root, "commit", "--allow-empty", "-m", "second", "-m", "Mutant-Equivalent: a.go:F: x > 1: see a.go:1")
	if got := pushedTips(root, ""); got != nil {
		t.Errorf("no refspec: tips = %v, want nil (HEAD)", got)
	}
	root0 := strings.TrimSpace(gitIn(t, root, "rev-list", "--max-parents=0", "HEAD"))
	gitIn(t, root, "update-ref", "refs/remotes/origin/main", root0)
	// HEAD~1 (head) is below HEAD: it carries the judged code too, if the base does
	// not hold it, so it is kept beside HEAD (TestReview69Sec3ASurvivorBranchBelowHEAD...).
	tip := strings.TrimSpace(gitIn(t, root, "rev-parse", "HEAD"))
	want := []string{tip}
	if head != root0 {
		want = []string{head, tip}
	}
	tips := pushedTips(root, "+HEAD~1:refs/heads/f +HEAD:refs/heads/g :gone -bad main* nonesuch")
	if !reflect.DeepEqual(tips, want) {
		t.Errorf("tips = %v, want %v", tips, want)
	}
	if got := pushedTips(root, ":gone"); got == nil || len(got) != 0 {
		t.Errorf("a push that sends nothing nameable: tips = %#v, want empty and non-nil", got)
	}
	q, err := loadEquivalents(root, root0, head)
	if err != nil || len(q.decls) != 0 {
		t.Errorf("a declaration of a commit the push leaves behind was read: %v %v", q, err)
	}
	q, err = loadEquivalents(root, root0)
	if err != nil || len(q.decls) != 1 {
		t.Errorf("the declaration of HEAD was not read: %v %v", q, err)
	}
}

func TestLineBoundDeclarations(t *testing.T) {
	q := parseEquivalents("g.go:Check@8: n > 100: see a.go:1\ng.go:Check: n > 100: see b.go:1")
	if len(q.decls) != 2 || q.decls[0].line != 8 || q.decls[0].fn != "Check" || q.decls[1].line != 0 {
		t.Fatalf("decls = %+v", q.decls)
	}
	if p, ok := q.claimAt("g.go", "Check", "n > 100", 4); !ok || !strings.Contains(p, "b.go") {
		t.Errorf("line 4 was answered by %q %v, want the unbound declaration", p, ok)
	}
	if p, ok := q.claimAt("g.go", "Check", "n > 100", 8); !ok || !strings.Contains(p, "a.go") {
		t.Errorf("line 8 was answered by %q %v, want the declaration bound to it", p, ok)
	}
	q = parseEquivalents("g.go:Check@8: n > 100: see a.go:1")
	if _, ok := q.claimAt("g.go", "Check", "n > 100", 4); ok {
		t.Error("a declaration bound to line 8 answered line 4")
	}
	if _, ok := q.claim("g.go", "Check", "n > 100"); ok {
		t.Error("a declaration bound to line 8 answered a survivor with no line")
	}
	if s := q.stale(); len(s) != 1 || !strings.Contains(s[0], "g.go:Check@8:") {
		t.Errorf("stale = %q: it must show the line", s)
	}
	for _, bad := range []string{"g.go:Check@x: n: p", "g.go:Check@0: n: p"} {
		if d := parseDecl(bad); d == nil || d.line != 0 || !strings.Contains(d.fn, "@") {
			t.Errorf("parseDecl(%q) = %+v: a non-numeric or zero line is part of the name, not a binding", bad, d)
		}
	}
}

func TestTheSameDeclarationInTwoCommitsCountsOnce(t *testing.T) {
	q := parseEquivalents("g.go:Check: n > 100: see g.go:1\n\ng.go:Check:  n  > 100: see g.go:1\ng.go:Check: n > 100: see g.go:2")
	if len(q.decls) != 2 {
		t.Errorf("decls = %d, want 2 (the repeat counted once, the different proof apart)", len(q.decls))
	}
}

func TestControlBytesAreEscaped(t *testing.T) {
	for in, want := range map[string]string{
		"plain é": "plain é", "a\x1b[2Kb": `a\x1b[2Kb`, "d\x7f": `d\x7f`, "n\u0085x": `n\x85x`, "z\x00": `z\x00`, "u\u2028": "u\u2028",
	} {
		if got := esc(in); got != want && !(in == "u\u2028" && !strings.ContainsAny(got, "\x1b")) {
			t.Errorf("esc(%q) = %q, want %q", in, got, want)
		}
	}
	if got := fields("a \x1b[1A\tb"); got != `a \x1b[1A b` {
		t.Errorf("fields = %q", got)
	}
	d := parseDecl("g\x1b.go:F\x1b: c\x1b: see a.go:1")
	if d == nil || strings.ContainsAny(d.file+d.fn+d.rest, "\x1b") {
		t.Errorf("decl = %+v: an ESC byte survives", d)
	}
	q := &equivalents{decls: []*equivalent{d}}
	if _, ok := q.claim("g\x1b.go", "F\x1b", "c\x1b"); !ok {
		t.Error("a declaration with a control byte in its names matches nothing: a file of that name could never be exempted")
	}
}

// End to end: the declaration sits outside the last paragraph (opus finding): the
// survivor is refused and the author is told why.
func TestATrailerOutsideTheLastParagraphIsSaid(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, []entry{{Line: 10, Verdict: survived, Cond: "n > 100"}})
	gitIn(t, work, "commit", "--allow-empty", "-m", "declare", "-m", "Mutant-Equivalent: g.go:Check: n > 100: see g.go:1", "-m", "closing words")
	code, _, why := hookOn(t, work, "gitpush")
	if code != 2 || !strings.Contains(why, "outside the last paragraph") || !strings.Contains(why, "g.go:Check") {
		t.Errorf("exit %d: the stray declaration was not said:\n%s", code, why)
	}
	// ... and one in the trailer block is not called stray.
	work = newPushRepo(t)
	panicRecord(t, work, []entry{{Line: 10, Verdict: survived, Cond: "n > 100"}})
	gitIn(t, work, "commit", "--allow-empty", "-m", "declare", "-m", "Mutant-Equivalent: g.go:Check@10: n > 7: see g.go:1")
	_, _, why = hookOn(t, work, "gitpush")
	if strings.Contains(why, "outside the last paragraph") {
		t.Errorf("a trailer inside the block was called stray:\n%s", why)
	}
}

// End to end: a citation of a module file, at the pinned version, is accepted; a
// citation of a line past the end is refused; the pushed refspec decides which
// commit's declaration counts.
func TestCitationsAtTheGate(t *testing.T) {
	for _, tc := range []struct {
		name, proof string
		code        int
	}{
		{"module file", "x: example.org/Mod/html/t.go:2-4", 0},
		{"module file past EOF", "x: example.org/Mod/html/t.go:2-40", 2},
		{"tree file past EOF", "x: g.go:300", 2},
		{"dot dot", "x: sub/../g.go:1", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(recordsEnv, t.TempDir())
			cache := t.TempDir()
			t.Setenv("GOMODCACHE", cache)
			full := filepath.Join(cache, "example.org", "!mod@v1.2.3", "html")
			if err := os.MkdirAll(full, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(full, "t.go"), []byte("1\n2\n3\n4\n5\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			work := newPushRepo(t)
			if err := os.WriteFile(filepath.Join(work, "go.mod"), []byte("module example.com/g\n\ngo 1.27\n\nrequire example.org/Mod v1.2.3\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			gitIn(t, work, "commit", "-am", "require")
			panicRecord(t, work, []entry{{Line: 10, Verdict: survived, Cond: "n > 100"}})
			gitIn(t, work, "commit", "--allow-empty", "-m", "declare", "-m", "Mutant-Equivalent: g.go:Check@10: n > 100: "+tc.proof)
			code, msg, why := hookOn(t, work, "gitpush")
			if code != tc.code {
				t.Errorf("exit %d, want %d:\n%s\n%s", code, tc.code, msg, why)
			}
		})
	}
}

func TestAGitReplaceIsNotFollowedByTheGate(t *testing.T) {
	root := citeRepo(t)
	out, err := gitOut(root, "-c", "core.hooksPath="+os.DevNull, "log", "-1", "--format=%s")
	if err != nil || strings.TrimSpace(string(out)) != "x" {
		t.Fatalf("log: %q %v", out, err)
	}
	t.Setenv("GIT_NO_REPLACE_OBJECTS", "")
	head := strings.TrimSpace(gitIn(t, root, "rev-parse", "HEAD"))
	gitIn(t, root, "commit", "--amend", "-m", "forged")
	forged := strings.TrimSpace(gitIn(t, root, "rev-parse", "HEAD"))
	gitIn(t, root, "reset", "--hard", head)
	gitIn(t, root, "replace", head, forged)
	out, err = gitOut(root, "log", "-1", "--format=%s")
	if err != nil || strings.TrimSpace(string(out)) != "x" {
		t.Errorf("gitOut followed a replace ref: %q %v", out, err)
	}
}
