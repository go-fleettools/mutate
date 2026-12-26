package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The repository of these tests is the cgoDarwin case: a guard deleted with its
// function, and a head that refuses more than it did.
const evidenceBaseSrc = `package m

import "errors"

func Check(n int) error {
	if n < 0 {
		return errors.New("negative")
	}
	if n > 100 {
		return errors.New("too big")
	}
	return nil
}

func File(n int) error {
	return Check(n)
}
`

const evidenceHeadSrc = `package m

import "errors"

func File(n int) error {
	if n < 0 || n > 100 {
		return errors.New("refused")
	}
	return nil
}
`

const evidenceHeadTest = `package m

import "testing"

func TestNegative(t *testing.T) {
	if File(-1) == nil {
		t.Error("a negative was accepted")
	}
}
`

type evidenceRepo struct {
	t       *testing.T
	root    string
	records string
	base    string // the commit that last held the guards
}

func (r *evidenceRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "core.autocrlf=false"}, args...)...)
	cmd.Dir = r.root
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *evidenceRepo) write(name, body string) {
	r.t.Helper()
	p := filepath.Join(r.root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *evidenceRepo) commit(msg string) string {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", msg)
	return r.git("rev-parse", "HEAD")
}

// newEvidenceRepo commits base, then head with test as its test file. dir is the
// package's directory.
func newEvidenceRepo(t *testing.T, dir, base, head, test string, files ...string) *evidenceRepo {
	t.Helper()
	r := &evidenceRepo{t: t, root: t.TempDir(), records: t.TempDir()}
	t.Setenv(recordsEnv, r.records)
	r.git("init", "-q", "-b", "main")
	r.write("go.mod", "module example.com/m\n\ngo 1.24\n")
	r.write(dir+"m.go", base)
	for i := 0; i+1 < len(files); i += 2 {
		r.write(files[i], files[i+1])
	}
	r.base = r.commit("base")
	r.git("update-ref", "refs/remotes/origin/main", r.base)
	r.git("checkout", "-q", "-b", "work")
	r.write(dir+"m.go", head)
	r.write(dir+"m_test.go", test)
	r.commit("head")
	return r
}

func (r *evidenceRepo) prove(guard, test string, more ...string) (int, string) {
	r.t.Helper()
	var out, errb bytes.Buffer
	argv := append([]string{"evidence", "run", "-dir", r.root, "-at", r.base, "-guard", guard, "-run", test}, more...)
	code := run(argv, &out, &errb)
	return code, out.String() + errb.String()
}

// judge runs the hook's removal judgement and names the conditions it keeps.
func (r *evidenceRepo) judge(worktree bool) (kept []string, v *verdictOf) {
	r.t.Helper()
	v = &verdictOf{root: r.root}
	judgeRemoved(v, r.base, worktree)
	if len(v.failed)+len(v.unread) > 0 {
		r.t.Fatalf("not judged: %v %v", v.failed, v.unread)
	}
	for _, g := range v.removed {
		kept = append(kept, g.cond)
	}
	slices.Sort(kept)
	return kept, v
}

func (r *evidenceRepo) recordFiles() []string {
	names, _ := filepath.Glob(filepath.Join(r.records, evidenceSubdir, "*"))
	return names
}

func TestEvidenceLiftsTheGuardItNamesAndNoOther(t *testing.T) {
	r := newEvidenceRepo(t, "", evidenceBaseSrc, evidenceHeadSrc, evidenceHeadTest)
	both := []string{"n < 0", "n > 100"}
	if kept, _ := r.judge(false); !slices.Equal(kept, both) {
		t.Fatalf("without evidence kept %q", kept)
	}
	if code, out := r.prove("m.go:Check:n < 0", "TestNegative"); code != 0 || !strings.Contains(out, "evidence recorded: m.go:Check  if n < 0") {
		t.Fatalf("code %d: %s", code, out)
	}
	if n := r.recordFiles(); len(n) != 1 {
		t.Fatalf("records and no work left behind: %q", n)
	}
	// The record of one guard does not lift its neighbour in the same function.
	for _, worktree := range []bool{false, true} {
		kept, v := r.judge(worktree)
		if !slices.Equal(kept, []string{"n > 100"}) {
			t.Fatalf("worktree %v: kept %q, %v", worktree, kept, v.allowed)
		}
		if len(v.allowed) != 1 || !strings.Contains(v.allowed[0], "lifted by evidence: m.go:Check  if n < 0") ||
			!strings.Contains(v.allowed[0], "TestNegative at "+r.base) {
			t.Fatalf("allowed %q", v.allowed)
		}
	}

	keptWhy := func(worktree bool, why string) {
		t.Helper()
		kept, v := r.judge(worktree)
		if !slices.Equal(kept, both) || len(v.allowed) != 1 || !strings.Contains(v.allowed[0], why) {
			t.Fatalf("want both kept for %q: %q %q", why, kept, v.allowed)
		}
	}
	// A record that was altered in any field that binds it applies to nothing.
	name := r.recordFiles()[0]
	good, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	for field, value := range map[string]any{
		"version": 0, "file": "x.go", "func": "File", "cond": "n > 100", "form": "0",
		"d": "0123", "head_tree": "0", "sum": "0", "count": 1, "test": "",
	} {
		var m map[string]any
		if err := json.Unmarshal(good, &m); err != nil {
			t.Fatal(err)
		}
		m[field] = value
		b, _ := json.Marshal(m)
		if err := os.WriteFile(name, b, 0o644); err != nil {
			t.Fatal(err)
		}
		keptWhy(false, "no record for this head")
	}
	// Junk is no record at all.
	if err := os.WriteFile(name, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if kept, v := r.judge(false); !slices.Equal(kept, both) || len(v.allowed) != 0 {
		t.Fatalf("junk: %q %q", kept, v.allowed)
	}
	if err := os.WriteFile(name, good, 0o644); err != nil {
		t.Fatal(err)
	}

	// The working tree is not what the record judged.
	r.write("m_test.go", evidenceHeadTest+"// edited\n")
	keptWhy(true, "working tree differs")
	// A test helper edited after the record: the sum no longer matches.
	_, before, err := overlaySet(r.root, "HEAD", ".")
	if err != nil {
		t.Fatal(err)
	}
	r.write("helper_test.go", "package m\n")
	r.commit("helper")
	if _, after, err := overlaySet(r.root, "HEAD", "."); err != nil || after == before {
		t.Fatalf("the sum did not change: %v", err)
	}
	keptWhy(false, "no record for this head")
}

func TestEvidenceKeepsWhatIsNotProven(t *testing.T) {
	negative := "m.go:Check:n < 0"
	for _, tc := range []struct{ name, test, want string }{
		{"the test fails without any mutation", `package m
import "testing"
func TestX(t *testing.T) { if File(-1) != nil { t.Error("refused") } }
`, "control"},
		{"the mutant survives", `package m
import "testing"
func TestX(t *testing.T) { if File(1) != nil { t.Error("refused") } }
`, "kill, without the guard: TestX did not fail"},
		{"the test does not build at D", `package m
import "testing"
func TestX(t *testing.T) { _ = onlyAtHead }
`, "the build failed"},
		{"a panic is not an assertion", `package m
import "testing"
func TestX(t *testing.T) { if File(-1) == nil { panic("accepted") } }
`, "a panic"},
		{"an exit is not an assertion", `package m
import ("os"; "testing")
func TestX(t *testing.T) { if File(-1) == nil { os.Exit(3) } }
`, "TestX did not fail by assertion"},
		{"no test is matched", `package m
import "testing"
func TestY(t *testing.T) { _ = File }
`, "did not pass in every run"},
		// It fails the mutant once and lets it pass the next time.
		{"the runs disagree", `package m
import "testing"
var runs int
func TestX(t *testing.T) {
	if File(-1) == nil {
		if runs++; runs == 1 { t.Error("accepted") }
	}
}
`, "kill, without the guard: TestX did not fail by assertion in every run: 1 failed, 1 passed, of 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			head := evidenceHeadSrc
			if tc.name == "the test does not build at D" {
				head += "\nconst onlyAtHead = 1\n"
			}
			r := newEvidenceRepo(t, "", evidenceBaseSrc, head, tc.test)
			code, out := r.prove(negative, "TestX")
			if code != 1 || !strings.Contains(out, "NOT PROVEN") || !strings.Contains(out, tc.want) {
				t.Fatalf("code %d, want %q: %s", code, tc.want, out)
			}
			if n := r.recordFiles(); len(n) != 0 {
				t.Fatalf("left %q", n)
			}
		})
	}
}

// A package in a subdirectory, with testdata overlaid, a subtest's assertion,
// and a guard whose mutant is false && (C) because it has an Init statement.
func TestEvidenceOverlaysTestdataAndAcceptsASubtest(t *testing.T) {
	base := `package m

import "errors"

func File(n int) error {
	if m := n; m < 0 {
		return errors.New("negative")
	}
	return nil
}
`
	head := strings.Replace(base, "if m := n; m < 0 {", "if n < 1 {", 1)
	r := newEvidenceRepo(t, "p/", base, head, `package m

import (
	"os"
	"testing"
)

func TestNegative(t *testing.T) {
	b, err := os.ReadFile("testdata/in")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("sub", func(t *testing.T) {
		if string(b) != "new" || File(-1) == nil {
			t.Error("a negative was accepted")
		}
	})
}
`, "p/testdata/in", "old", "p/old_test.go", "package m\n\nfunc broken( {\n")
	r.write("p/testdata/in", "new")
	r.git("rm", "-q", "p/old_test.go")
	r.commit("testdata")
	if code, out := r.prove("p/m.go:File:m < 0", "TestNegative"); code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
	if kept, v := r.judge(false); len(kept) != 0 || len(v.allowed) != 1 {
		t.Fatalf("kept %q %q", kept, v.allowed)
	}
}

// A draft guard committed and dropped on the branch is a form of its own: a
// record taken on the base's text does not speak for it.
func TestEvidenceWantsEveryFormThatHeldTheGuard(t *testing.T) {
	r := newEvidenceRepo(t, "", evidenceBaseSrc, evidenceHeadSrc, evidenceHeadTest)
	head := r.git("rev-parse", "HEAD")
	r.write("m.go", strings.Replace(evidenceBaseSrc, `"negative"`, `"below zero"`, 1))
	draft := r.commit("draft")
	r.write("m.go", evidenceHeadSrc)
	r.commit("again")
	if code, out := r.prove("m.go:Check:n < 0", "TestNegative"); code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
	held, err := holders(r.root, r.base, "m.go", "Check", "n < 0")
	if err != nil || len(held) != 2 {
		t.Fatalf("forms %v %v (head was %s)", held, err, head)
	}
	if kept, v := r.judge(false); !slices.Contains(kept, "n < 0") || !strings.Contains(v.allowed[0], "as "+draft+" held it") {
		t.Fatalf("kept %q %q", kept, v.allowed)
	}
	r.base, draft = draft, r.base
	if code, out := r.prove("m.go:Check:n < 0", "TestNegative"); code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
	r.base = draft
	if kept, v := r.judge(false); slices.Contains(kept, "n < 0") {
		t.Fatalf("kept %q %q", kept, v.allowed)
	}
}

func TestEvidenceNeverLiftsAClauseOrAChangedValue(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	gone := []removal{{file: "m.go", fn: "F", cond: "x", clause: "case"}, {file: "m.go", fn: "F", cond: "x", changed: true}}
	v := &verdictOf{}
	// There is a record under their key, which must not even be asked.
	dir := &evidenceRepo{t: t, root: os.Getenv(recordsEnv)}
	dir.write(evidenceSubdir+"/"+evidenceKey("m.go", "F", "x")+"-a.json", "{}")
	if got := liftByEvidence(v, "", false, slices.Clone(gone)); !slices.Equal(got, gone) || len(v.allowed) != 0 {
		t.Fatalf("%v %v", got, v.allowed)
	}
}

func TestGuardForm(t *testing.T) {
	src := []byte(`package m

func F(x, y int) int {
	if x > 0 {
		return 1
	} else if y > 0 {
		return 2
	}
	switch {
	case x == 7:
		return 3
	}
	if x == 7 {
		return 4
	}
	if x == 9 {
		x++
	}
	return 0
}

func G() {}
`)
	for _, tc := range []struct {
		fn, cond string
		n        int
		mutant   string
	}{
		{"F", "y > 0", 1, "false && (y > 0)"},
		{"F", "x == 7", 2, ""},
		{"F", "x == 9", 1, ""},
		{"F", "nothing", 0, ""},
		{"H", "y > 0", 0, ""},
	} {
		_, g, n := guardForm("m.go", src, tc.fn, tc.cond)
		if n != tc.n || (tc.mutant != "" && !strings.Contains(g.to, tc.mutant)) || (tc.n == 1 && tc.mutant == "" && g.from != "") {
			t.Errorf("%s %s: n %d, to %q", tc.fn, tc.cond, n, g.to)
		}
	}
	// A partial tree of a source that does not parse is not read, even where it
	// holds the guard.
	for _, bad := range []string{"not go", "package m\nfunc F(x int) int {\n\tif x > 0 {\n\t\treturn 1\n\t}\n\treturn 0\n}\nfunc G( {\n"} {
		if form, _, n := guardForm("m.go", []byte(bad), "F", "x > 0"); form != "" || n != 0 {
			t.Errorf("%q %d", form, n)
		}
	}
}

func TestJudgeTestRun(t *testing.T) {
	failed := errors.New("exit status 1")
	ev := func(action, test, more string) string {
		return `{"Action":"` + action + `","Test":"` + test + `"` + more + "}\n"
	}
	assert := ev("output", "TestA/s", `,"OutputType":"error","Output":"no"`)
	kill := assert + ev("fail", "TestA/s", "") + ev("fail", "TestA", "")
	pass := ev("pass", "TestA", "")
	for _, tc := range []struct {
		name, out string
		exit      error
		kill      bool
		want      string
	}{
		{"kill", kill + "\n" + kill + ev("fail", "", ""), failed, true, ""},
		{"pass", pass + pass + ev("pass", "", ""), nil, false, ""},
		{"not JSON", "boom", failed, true, "no test event"},
		{"build", ev("fail", "", `,"FailedBuild":"m"`), failed, true, "build failed"},
		{"vet", ev("build-fail", "", ""), failed, true, "build failed"},
		{"panic", assert + ev("output", "TestA", `,"Output":"panic: x\n"`), failed, true, "a panic"},
		{"fatal", ev("output", "", `,"Output":"fatal error: x\n"`), failed, true, "a panic"},
		{"other test", ev("fail", "TestAB", ""), failed, true, "another test"},
		{"no assertion", kill + ev("fail", "TestA", ""), failed, true, "not as wanted"},
		{"another's assertion", ev("output", "TestB", `,"OutputType":"error"`) + ev("fail", "TestA", ""), failed, true, "not as wanted"},
		{"an assertion of an earlier run", assert + pass + ev("fail", "TestA", ""), failed, true, "not as wanted"},
		{"control fails", kill, failed, false, "not as wanted"},
		{"skip", ev("skip", "TestA", ""), nil, false, "skipped"},
		{"one kill of two", kill, failed, true, "1 failed"},
		{"a kill and a pass", kill + kill + pass, failed, true, "1 passed"},
		{"kill with exit 0", kill + kill, nil, true, "did not fail"},
		{"one pass of two", pass, nil, false, "did not pass"},
		{"pass with a failing exit", pass + pass, failed, false, "did not pass"},
		{"no test matched", ev("pass", "", ""), nil, false, "0 passed"},
	} {
		err := judgeTestRun([]byte(tc.out), tc.exit, "TestA", 2, tc.kill)
		if (err == nil) != (tc.want == "") || (err != nil && !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

func TestEvidenceUsage(t *testing.T) {
	ok := []string{"run", "-at", "x", "-guard", "a:b:c", "-run", "TestA"}
	for _, argv := range [][]string{
		nil, {"walk"}, {"run", "-nope"}, append(slices.Clone(ok), "extra"), append(slices.Clone(ok), "-at", ""),
		append(slices.Clone(ok), "-guard", "a:b"), append(slices.Clone(ok), "-count", "1"),
		append(slices.Clone(ok), "-run", "TestA|TestB"),
	} {
		var out, errb bytes.Buffer
		if code := evidenceCmd(argv, &out, &errb); code != 2 || errb.Len() == 0 {
			t.Errorf("%q: code %d %s", argv, code, errb.String())
		}
	}
}

func TestEvidenceRefusesATargetOrAModuleItCannotSum(t *testing.T) {
	negative := "m.go:Check:n < 0"
	r := newEvidenceRepo(t, "", evidenceBaseSrc, evidenceHeadSrc, evidenceHeadTest,
		"other.go", "//go:build never\n\npackage m\n")
	if code, out := r.prove(negative, "TestNegative"); code != 1 || !strings.Contains(out, "leaves out other.go") {
		t.Fatalf("code %d: %s", code, out)
	}
	outside := filepath.ToSlash(t.TempDir())
	r = newEvidenceRepo(t, "", evidenceBaseSrc, evidenceHeadSrc, evidenceHeadTest)
	r.write("go.mod", "module example.com/m\n\ngo 1.24\n\nreplace example.com/x => \""+outside+"\"\n")
	r.commit("replace")
	if code, out := r.prove(negative, "TestNegative"); code != 1 || !strings.Contains(out, "outside the module") {
		t.Fatalf("code %d: %s", code, out)
	}
	dir := t.TempDir()
	if err := noOutsideReplace(dir); err == nil || !strings.Contains(err.Error(), "go mod edit") {
		t.Fatal(err)
	}
	was := runGo
	t.Cleanup(func() { runGo = was })
	runGo = func(string, time.Duration, ...string) ([]byte, error) { return []byte("{"), nil }
	if err := noOutsideReplace(dir); err == nil {
		t.Fatal("junk accepted")
	}
	if err := buildableHere(filepath.Join(dir, "none")); err != nil {
		t.Fatalf("no file is nothing left out: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "d.go"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := buildableHere(dir); err == nil {
		t.Fatal("an unreadable source accepted")
	}
}

func TestOverlaySetAndOverlayRefusals(t *testing.T) {
	r := newEvidenceRepo(t, "", evidenceBaseSrc, evidenceHeadSrc, evidenceHeadTest, "p/x.go", "package p\n")
	if _, _, err := overlaySet(r.root, "HEAD", "p"); err == nil || !strings.Contains(err.Error(), "no _test.go") {
		t.Fatal(err)
	}
	if _, _, err := overlaySet(r.root, "nothing", "."); err == nil {
		t.Fatal("an unknown revision read")
	}
	// A link in the index, which needs no file system that has links.
	blob := r.git("rev-parse", "HEAD:m.go")
	r.git("update-index", "--add", "--cacheinfo", "120000,"+blob+",testdata/link")
	r.git("commit", "-q", "-m", "link")
	if _, _, err := overlaySet(r.root, "HEAD", "."); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatal(err)
	}

	d := t.TempDir()
	if err := overlay(d, d, d, []string{"absent"}); err == nil {
		t.Fatal("an absent file overlaid")
	}
	from := t.TempDir()
	for _, p := range []string{"a/b", "c"} {
		r := &evidenceRepo{t: t, root: from}
		r.write(p, "x")
	}
	to := t.TempDir()
	(&evidenceRepo{t: t, root: to}).write("a", "a file where a directory is wanted")
	var pe *os.PathError
	if err := overlay(to, from, d, []string{"a/b"}); !errors.As(err, &pe) || pe.Op != "mkdir" {
		t.Fatalf("a directory made over a file: %v", err)
	}
	if err := os.Mkdir(filepath.Join(to, "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := overlay(to, from, d, []string{"c"}); err == nil {
		t.Fatal("a file written over a directory")
	}
}

// Each git or file failure on the way is said, and the refusal is kept.
func TestEvidenceFailsClosed(t *testing.T) {
	negative := "m.go:Check:n < 0"
	r := newEvidenceRepo(t, "", evidenceBaseSrc, evidenceHeadSrc, evidenceHeadTest)
	if code, out := r.prove(negative, "TestNegative"); code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
	gone := removal{file: "m.go", fn: "Check", cond: "n < 0"}
	recs := evidenceFor(gone.file, gone.fn, gone.cond)

	was := gitOut
	t.Cleanup(func() { gitOut = was })
	// failing runs do with the nth git call that has word failing.
	failing := func(word string, nth int, do func()) {
		seen := 0
		gitOut = func(dir string, args ...string) ([]byte, error) {
			if slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, word) }) {
				if seen++; seen == nth {
					return nil, errors.New("git failed on " + word)
				}
			}
			return was(dir, args...)
		}
		defer func() { gitOut = was }()
		do()
	}
	for _, at := range []struct {
		word string
		nth  int
	}{{"status", 1}, {"^{tree}", 1}, {"ls-tree", 1}, {"rev-list", 1}, {"-g", 1}, {"ls-tree", 2}, {"cat-file", 1}, {"^{commit}", 3}} {
		failing(at.word, at.nth, func() {
			// The failure is the reason said, not a later "no record".
			if by, err := evidenceHolds(r.root, r.base, true, gone, recs); err == nil || !strings.Contains(err.Error(), "git failed") {
				t.Errorf("%s #%d: lifted by %q: %v", at.word, at.nth, by, err)
			}
		})
	}
	// The first two --verify ask for origin/HEAD and origin/main.
	failing("--verify", 3, func() {
		if _, err := holders(r.root, r.base, "m.go", "Check", "n < 0"); err == nil {
			t.Error("a holder with no id")
		}
	})
	for _, at := range []struct {
		word string
		nth  int
	}{{"--show-toplevel", 1}, {"status", 1}, {"^{commit}", 1}, {"^{tree}", 1}, {"ls-tree", 1}, {"^{commit}", 2}, {"clone", 1}, {"--detach", 1}} {
		failing(at.word, at.nth, func() {
			if code, out := r.prove(negative, "TestNegative"); code != 1 || !strings.Contains(out, "git failed") {
				t.Errorf("%s #%d: code %d %s", at.word, at.nth, code, out)
			}
		})
	}

	// One commit that cannot be read, beside one that holds the guard, is not
	// skipped. The base is read first.
	for _, word := range []string{"ls-tree", "cat-file"} {
		failing(word, 2, func() {
			if held, err := holders(r.root, r.base, "m.go", "Check", "n < 0"); err == nil {
				t.Errorf("%s: held %v", word, held)
			}
		})
	}
	if blob, err := blobAt(r.root, "nothing", "m.go"); err == nil {
		t.Errorf("an unknown revision holds %q", blob)
	}

	for guard, why := range map[string]string{"none.go:Check:n < 0": "open ", "m.go:Check:n < 7": "exactly one"} {
		if code, out := r.prove(guard, "TestNegative"); code != 1 || !strings.Contains(out, why) {
			t.Errorf("%s: code %d %s", guard, code, out)
		}
	}
	if _, err := holders(r.root, r.base, "m.go", "Check", "n < 7"); err == nil || !strings.Contains(err.Error(), "no commit") {
		t.Error(err)
	}
	if _, err := holders(r.root, r.base, "none.go", "Check", "n < 0"); err == nil {
		t.Error("an absent file held a guard")
	}
	twice := newEvidenceRepo(t, "", strings.Replace(evidenceBaseSrc, "n > 100", "n < 0", 1), evidenceHeadSrc, evidenceHeadTest)
	if _, err := holders(twice.root, twice.base, "m.go", "Check", "n < 0"); err == nil || !strings.Contains(err.Error(), "which one") {
		t.Error(err)
	}

	cap := maxHolders
	maxHolders = 0
	if _, err := holders(r.root, r.base, "m.go", "Check", "n < 0"); err == nil || !strings.Contains(err.Error(), "over 0 commits") {
		t.Error(err)
	}
	maxHolders = cap

	// A head with a test file to overlay that the checkout does not hold.
	heads := 0
	gitOut = func(dir string, args ...string) ([]byte, error) {
		out, err := was(dir, args...)
		if slices.Contains(args, "--detach") {
			if heads++; heads == 2 {
				os.Remove(filepath.Join(dir, "m_test.go"))
			}
		}
		return out, err
	}
	if code, out := r.prove(negative, "TestNegative"); code != 1 || !strings.Contains(out, "m_test.go") {
		t.Errorf("code %d %s", code, out)
	}
	gitOut = was

	// The mutant cannot be written, and the head fails.
	goWas := runGo
	t.Cleanup(func() { runGo = goWas })
	for _, broken := range []string{"mutant", "head"} {
		runGo = func(dir string, limit time.Duration, args ...string) ([]byte, error) {
			if args[0] != "test" {
				return goWas(dir, limit, args...)
			}
			if broken == "head" && filepath.Base(dir) == "head" {
				return nil, errors.New("exit status 1")
			}
			out, err := goWas(dir, limit, args...)
			if broken == "mutant" {
				p := filepath.Join(dir, "m.go")
				os.Remove(p)
				os.Mkdir(p, 0o755)
			}
			return out, err
		}
		code, out := r.prove(negative, "TestNegative")
		if code != 1 || (broken == "head" && !strings.Contains(out, "head: ")) ||
			(broken == "mutant" && (strings.Contains(out, "kill, without") || !strings.Contains(out, "m.go"))) {
			t.Errorf("%s: code %d %s", broken, code, out)
		}
	}
	runGo = goWas

	r.write("untracked", "x")
	if code, out := r.prove(negative, "TestNegative"); code != 1 || !strings.Contains(out, "commit first") {
		t.Errorf("code %d %s", code, out)
	}
	os.Remove(filepath.Join(r.root, "untracked"))

	if err := overlay("", "", "a\x00b", nil); err == nil {
		t.Error("a test file set that cannot be cleared")
	}

	// No place for records, and none is looked for in the working directory.
	stray := &evidenceRepo{t: t, root: t.TempDir()}
	stray.write(evidenceSubdir+"/"+evidenceKey("m.go", "Check", "n < 0")+"-a.json", "{}")
	t.Chdir(stray.root)
	for _, name := range []string{recordsEnv, "HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(name, "")
	}
	if recs := evidenceFor("m.go", "Check", "n < 0"); recs != nil {
		t.Error(recs)
	}
	if code, out := r.prove(negative, "TestNegative"); code != 1 {
		t.Errorf("code %d %s", code, out)
	}
	t.Setenv("HOME", t.TempDir())
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(recordsEnv, blocked)
	if code, out := r.prove(negative, "TestNegative"); code != 1 || !strings.Contains(out, blocked) {
		t.Errorf("code %d %s", code, out)
	}
}
