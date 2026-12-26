package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// removed.go: a push that DELETES a refusal its base has. The fixtures are real
// repositories, because "what the base had" and "what the push sends" are git's
// answers and a fake of both would only test the fake.

const (
	// goneFile marks a file the push deletes.
	goneFile = "\x00deleted"

	totalGuarded = `package g

import "errors"

func Total(xs []int) (int, error) {
	if len(xs) == 0 {
		return 0, errors.New("empty")
	}
	sum := 0
	for _, x := range xs {
		sum += x
	}
	return sum, nil
}
`
	totalUnguarded = `package g

func Total(xs []int) (int, error) {
	sum := 0
	for _, x := range xs {
		sum += x
	}
	return sum, nil
}
`
	// The same refusal, moved into a helper the function calls.
	totalHelper = `package g

import "errors"

func Total(xs []int) (int, error) {
	if err := nonEmpty(xs); err != nil {
		return 0, err
	}
	sum := 0
	for _, x := range xs {
		sum += x
	}
	return sum, nil
}

func nonEmpty(xs []int) error {
	if len(xs) == 0 {
		return errors.New("empty")
	}
	return nil
}
`
	totalHelperTest = `package g

import "testing"

func TestTotal(t *testing.T) {
	if _, err := Total(nil); err == nil {
		t.Fatal("an empty slice was summed")
	}
	if n, err := Total([]int{1, 2}); err != nil || n != 3 {
		t.Fatalf("Total = %d, %v", n, err)
	}
}
`
)

// removalRepo is an origin whose main holds base, and a clone on a branch whose
// one commit makes head of it (a goneFile value deletes the file). commitArgs are
// extra arguments of that commit, for a trailer.
//
// ⛔ Built ONCE per distinct (base, head, commitArgs) and copied for every test
// that asks (#93): the build is ten git processes, and on Windows under -race a
// process costs more than the whole copy of this small repository. The copy is a
// file-for-file clone of what the build produced, so a test sees the repository it
// always saw; only the origin's URL, which names the template, is re-pointed.
func removalRepo(t *testing.T, base, head map[string]string, commitArgs ...string) string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	tmpl := removalTemplate(t, base, head, commitArgs)
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(tmpl)); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(root, "work")
	gitIn(t, work, "remote", "set-url", "origin", filepath.Join(root, "origin.git"))
	return work
}

var (
	removalTemplatesMu   sync.Mutex
	removalTemplatesRoot string
	removalTemplates     = map[string]string{}
)

// removalTemplate returns the directory holding the built repositories for this
// key, building it on the first ask. Tests of this package run one at a time.
func removalTemplate(t *testing.T, base, head map[string]string, commitArgs []string) string {
	t.Helper()
	removalTemplatesMu.Lock()
	defer removalTemplatesMu.Unlock()
	key := fmt.Sprintf("%q|%q|%q", base, head, commitArgs) // fmt prints maps in key order
	if dir, ok := removalTemplates[key]; ok {
		return dir
	}
	if removalTemplatesRoot == "" {
		dir, err := os.MkdirTemp("", "mutsweep-templates-")
		if err != nil {
			t.Fatal(err)
		}
		removalTemplatesRoot = dir
	}
	dir, err := os.MkdirTemp(removalTemplatesRoot, "t")
	if err != nil {
		t.Fatal(err)
	}
	buildRemovalRepo(t, dir, base, head, commitArgs)
	removalTemplates[key] = dir
	return dir
}

func buildRemovalRepo(t *testing.T, root string, base, head map[string]string, commitArgs []string) {
	t.Helper()
	origin, work := filepath.Join(root, "origin.git"), filepath.Join(root, "work")
	gitIn(t, root, "init", "--bare", "-b", "main", origin)
	gitIn(t, root, "init", "-b", "main", work)
	apply := func(files map[string]string) {
		for name, body := range files {
			p := filepath.Join(work, filepath.FromSlash(name))
			if body == goneFile {
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
				continue
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	apply(map[string]string{"go.mod": "module example.com/g\n\ngo 1.27\n"})
	apply(base)
	gitIn(t, work, "add", ".")
	gitIn(t, work, "commit", "-m", "base")
	gitIn(t, work, "remote", "add", "origin", origin)
	gitIn(t, work, "push", "origin", "main")
	gitIn(t, work, "checkout", "-b", "feature")
	apply(head)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, append([]string{"commit", "-m", "change"}, commitArgs...)...)
}

func judged(t *testing.T, work string) verdictOf {
	t.Helper()
	v, err := judge(work, "")
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func removedOf(v verdictOf) []string {
	var out []string
	for _, r := range v.removed {
		out = append(out, r.String())
	}
	return out
}

func TestJudgeSeesWhichRefusalsAPushDeletesAndWhichItKeeps(t *testing.T) {
	const keepsOneOfTwo = `package g

func F(a, b int) int {
	if a < 0 {
		return 0
	}
	return a + b
}
`
	const twoSame = `package g

func F(a, b int) int {
	if a < 0 {
		return 0
	}
	if a < 0 {
		return 1
	}
	return a + b
}
`
	const twoDifferent = `package g

func F(a, b int) int {
	if a < 0 {
		return 0
	}
	if a > 9 {
		return 9
	}
	return a + b
}
`
	const method = `package g

type Set[K comparable] struct{ m map[K]bool }

func (s *Set[K]) Add(k K) {
	if s == nil {
		return
	}
	s.m[k] = true
}

type Plain struct{}

func (p Plain) Name() string {
	if p == (Plain{}) {
		return ""
	}
	return "x"
}

type Wrapped struct{}

func (w (*Wrapped)) Name() string {
	if w == nil {
		return ""
	}
	return "w"
}
`
	const methodGone = `package g

type Set[K comparable] struct{ m map[K]bool }

func (s *Set[K]) Add(k K) {
	s.m[k] = true
}

type Plain struct{}

func (p Plain) Name() string {
	return "x"
}

type Wrapped struct{}

func (w (*Wrapped)) Name() string {
	return "w"
}
`
	const literal = `package g

var check = func(n int) error {
	if n < 0 {
		return errNeg
	}
	return nil
}

var errNeg error
`
	const literalGone = `package g

var check = func(n int) error {
	return nil
}

var errNeg error
`
	const reformatted = `package g

import "errors"

func Total(xs []int) (int, error) {
	sum := 0
	for _, x := range xs {
		sum += x
	}

	if len( xs )==0 {
		return 0, errors.New("a different message, the same refusal")
	}
	return sum, nil
}
`
	const chain = `package g

import "errors"

func Total(xs []int) (int, error) {
	if err := a(xs); err != nil {
		return 0, err
	}
	return 0, nil
}

func a(xs []int) error {
	if len(xs) > 1000 {
		return errors.New("long")
	}
	return a2(xs)
}

func a2(xs []int) error {
	_ = (func() {})
	(func() {})()
	return b(xs)
}

func b(xs []int) error {
	if len(xs) == 0 {
		return errors.New("empty")
	}
	return a2(xs)
}
`
	const stray = `package g

import "errors"

func Total(xs []int) (int, error) {
	return 0, nil
}

func neverCalled(xs []int) error {
	if len(xs) == 0 {
		return errors.New("empty")
	}
	return nil
}
`
	for _, tc := range []struct {
		name       string
		base, head map[string]string
		removed    []string
	}{
		{
			name: "the control: a refusal deleted",
			base: map[string]string{"g.go": totalGuarded}, head: map[string]string{"g.go": totalUnguarded},
			removed: []string{"g.go:Total  if len(xs) == 0"},
		},
		{
			name: "moved into a helper the function calls, in the same file",
			base: map[string]string{"g.go": totalGuarded}, head: map[string]string{"g.go": totalHelper},
		},
		{
			name: "moved into a helper in another file of the package",
			base: map[string]string{"g.go": totalGuarded},
			head: map[string]string{"g.go": totalUnguarded + "\nfunc other(xs []int) { _ = nonEmpty(xs) }\n", "h.go": strings.Replace(totalHelper[strings.Index(totalHelper, "func nonEmpty"):], "func", "package g\n\nimport \"errors\"\n\nfunc", 1)},
			// Total does not call it: not a move, the refusal is gone.
			removed: []string{"g.go:Total  if len(xs) == 0"},
		},
		{
			name: "moved into a helper in another file that Total does call",
			base: map[string]string{"g.go": totalGuarded},
			head: map[string]string{
				"g.go": strings.Replace(totalUnguarded, "sum := 0", "if err := nonEmpty(xs); err != nil {\n\t\treturn 0, err\n\t}\n\tsum := 0", 1),
				"h.go": "package g\n\nimport \"errors\"\n\n" + totalHelper[strings.Index(totalHelper, "func nonEmpty"):],
			},
		},
		{
			// #119 (F3-e), flipped: this case wanted [] for a guard moved and given
			// "a different message, the same refusal". Not provable: the message is a
			// returned value a caller may compare, and a literal that differs is not the
			// byte-identical return of the old one. Reformatting alone still answers
			// (the next case, the same fixture with the message kept).
			name: "moved and reformatted inside the same function, with another message",
			base: map[string]string{"g.go": totalGuarded}, head: map[string]string{"g.go": reformatted},
			removed: []string{"g.go:Total  if len(xs) == 0  (its returned value or error changed)"},
		},
		{
			name: "moved and reformatted inside the same function, same message",
			base: map[string]string{"g.go": totalGuarded},
			head: map[string]string{"g.go": strings.Replace(reformatted, "a different message, the same refusal", "empty", 1)},
		},
		{
			name: "reached through a chain of helpers that calls itself in a cycle",
			base: map[string]string{"g.go": totalGuarded}, head: map[string]string{"g.go": chain},
		},
		{
			name: "moved to a function nothing calls",
			base: map[string]string{"g.go": totalGuarded}, head: map[string]string{"g.go": stray},
			removed: []string{"g.go:Total  if len(xs) == 0"},
		},
		{
			name: "two identical refusals, one kept",
			base: map[string]string{"g.go": twoSame}, head: map[string]string{"g.go": keepsOneOfTwo},
			removed: []string{"g.go:F  if a < 0"},
		},
		{
			name: "a condition edited in place is the sweep's to judge, not a removal",
			base: map[string]string{"g.go": twoSame}, head: map[string]string{"g.go": strings.Replace(twoSame, "a < 0 {\n\t\treturn 1", "a < 1 {\n\t\treturn 1", 1)},
		},
		{
			name: "one edited in place and one deleted: one is gone",
			base: map[string]string{"g.go": twoDifferent}, head: map[string]string{"g.go": strings.Replace(keepsOneOfTwo, "a < 0", "a < 5", 1)},
			removed: []string{"g.go:F  if a > 9"},
		},
		{
			name: "methods are named by their type, pointer or not, generic or not",
			base: map[string]string{"g.go": method}, head: map[string]string{"g.go": methodGone},
			removed: []string{"g.go:Plain.Name  if p == (Plain{})", "g.go:Set.Add  if s == nil", "g.go:Wrapped.Name  if w == nil"},
		},
		{
			name: "a refusal in a package-level function literal",
			base: map[string]string{"g.go": literal}, head: map[string]string{"g.go": literalGone},
			removed: []string{"g.go:(package level)  if n < 0"},
		},
		{
			name:    "the function itself is deleted: a removal",
			base:    map[string]string{"g.go": totalGuarded + "\nfunc Old(n int) int {\n\tif n < 0 {\n\t\treturn 0\n\t}\n\treturn n\n}\n"},
			head:    map[string]string{"g.go": totalGuarded},
			removed: []string{"g.go:Old  if n < 0"},
		},
		{
			name: "the function is renamed, its refusal kept",
			base: map[string]string{"g.go": totalGuarded},
			head: map[string]string{"g.go": strings.Replace(totalGuarded, "Total", "Sum", 1)},
		},
		{
			name:    "the whole file is deleted: a removal",
			base:    map[string]string{"g.go": totalGuarded, "k.go": "package g\n"},
			head:    map[string]string{"g.go": goneFile},
			removed: []string{"g.go:Total  if len(xs) == 0"},
		},
		{
			name:    "the last file of a package deleted with its directory",
			base:    map[string]string{"sub/s.go": totalGuarded, "g.go": "package g\n"},
			head:    map[string]string{"sub/s.go": goneFile},
			removed: []string{"sub/s.go:Total  if len(xs) == 0"},
		},
		{
			name:    "a package that is not at the root",
			base:    map[string]string{"sub/s.go": totalGuarded, "sub/deeper/d.go": "package d\n"},
			head:    map[string]string{"sub/s.go": totalUnguarded},
			removed: []string{"sub/s.go:Total  if len(xs) == 0"},
		},
		{
			name: "generated code is the generator's",
			base: map[string]string{"g.go": "// Code generated by x. DO NOT EDIT.\n\n" + totalGuarded},
			head: map[string]string{"g.go": "// Code generated by x. DO NOT EDIT.\n\n" + totalUnguarded},
		},
		{
			name: "a test file is not judged",
			base: map[string]string{"g_test.go": totalGuarded}, head: map[string]string{"g_test.go": totalUnguarded},
		},
		{
			name: "a new file has nothing to compare",
			base: map[string]string{"g.go": totalGuarded},
			head: map[string]string{"g.go": totalGuarded, "new.go": totalUnguarded},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := judged(t, removalRepo(t, tc.base, tc.head))
			if got := removedOf(v); strings.Join(got, "|") != strings.Join(tc.removed, "|") {
				t.Errorf("removed = %q, want %q", got, tc.removed)
			}
			if len(v.unjudged) != 0 {
				t.Errorf("unjudged: %q", v.unjudged)
			}
		})
	}
}

func TestATrailerWithAReasonAnswersTheRemovalAndTheReasonIsPrinted(t *testing.T) {
	base, head := map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded}
	for _, tc := range []struct {
		name    string
		trailer string
		allowed bool
	}{
		{"matching, the reason holds a colon", "Refusal-Removed: g.go:Total: len(xs) == 0: callers check: see #12", true},
		{"matching, spaces around the parts", "Refusal-Removed:  g.go : Total :  len(xs) == 0: reviewed by X ", true},
		{"no reason", "Refusal-Removed: g.go:Total: len(xs) == 0:", false},
		{"no reason after the condition's colon", "Refusal-Removed: g.go:Total: len(xs) == 0: ", false},
		{"old form: a reason, no condition", "Refusal-Removed: g.go:Total: callers check", false},
		{"another condition", "Refusal-Removed: g.go:Total: len(xs) > 0: callers check", false},
		{"a blank reason", "Refusal-Removed: g.go:Total:   ", false},
		{"no function", "Refusal-Removed: g.go: reason", false},
		{"another function", "Refusal-Removed: g.go:Other: len(xs) == 0: reason", false},
		{"another file", "Refusal-Removed: h.go:Total: len(xs) == 0: reason", false},
		{"another trailer", "Reviewed-By: g.go:Total: len(xs) == 0: reason", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := removalRepo(t, base, head, "-m", tc.trailer)
			v := judged(t, work)
			if tc.allowed {
				if len(v.removed) != 0 || len(v.allowed) != 1 || !strings.Contains(v.allowed[0], "g.go:Total  if len(xs) == 0") {
					t.Fatalf("removed %q, allowed %q: the trailer did not answer", removedOf(v), v.allowed)
				}
				return
			}
			if len(v.removed) != 1 || len(v.allowed) != 0 {
				t.Errorf("removed %q, allowed %q: a trailer that does not name the removal and a reason answered it", removedOf(v), v.allowed)
			}
		})
	}
}

// A trailer on the BASE commit, or in a commit the push does not send, is not
// an answer: only the pushed range speaks.
func TestATrailerOutsideThePushedRangeAnswersNothing(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	gitIn(t, work, "checkout", "main")
	gitIn(t, work, "commit", "--allow-empty", "-m", "elsewhere", "-m", "Refusal-Removed: g.go:Total: len(xs) == 0: not mine")
	gitIn(t, work, "checkout", "feature")
	if v := judged(t, work); len(v.removed) != 1 || len(v.allowed) != 0 {
		t.Errorf("removed %q, allowed %q", removedOf(v), v.allowed)
	}
}

// The controls, end to end, through the hook that is installed.
func TestTheHookRefusesADeletedRefusalAndNamesTheWayThrough(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	code, msg, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 2 || msg != "" {
		t.Fatalf("a deleted refusal was allowed (exit %d, %q)", code, msg)
	}
	for _, want := range []string{
		"DELETES refusal(s)",
		"refusal removed  g.go:Total  if len(xs) == 0",
		"Removing a guard to quiet mutsweep is refused practice",
		"write the test that asserts",
		"BOTH sides",
		"add a seam",
		"one home",
		"independent reviewer",
		"Refusal-Removed: g.go:Total: len(xs) == 0: <reason>",
		"There is no variable that skips this.",
	} {
		if !strings.Contains(why, want) {
			t.Errorf("the refusal does not say %q:\n%s", want, why)
		}
	}
	if strings.Contains(why, "never swept") || strings.Contains(why, "SURVIVED") {
		t.Errorf("a removal-only refusal talks about sweeps:\n%s", why)
	}
}

// ⛔ The waiver is for what has not been swept. It does not reach a deletion.
func TestTheWaiverDoesNotWaiveADeletedRefusal(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	code, msg, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush")
	if code != 2 || !strings.Contains(why, "refusal removed  g.go:Total") {
		t.Fatalf("the waiver waived a deleted refusal (exit %d, %q):\n%s", code, msg, why)
	}
}

func TestADeletionWithATrailerIsAllowedAndTheReasonIsSaid(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded},
		"-m", "Refusal-Removed: g.go:Total: len(xs) == 0: the only caller validates, reviewed by the owner")
	code, msg, why := hookOn(t, work, "gitpush -u origin feature")
	if code != 0 || why != "" {
		t.Fatalf("a deletion with a trailer was refused (exit %d):\n%s", code, why)
	}
	for _, want := range []string{"refusal REMOVED, allowed by Refusal-Removed", "g.go:Total  if len(xs) == 0", "the only caller validates, reviewed by the owner"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the reason was not said to the user (%q missing): %q", want, msg)
		}
	}
}

// Moved into a helper: allowed, after a sweep covers what the move changed.
func TestMovingARefusalIntoAHelperIsAllowed(t *testing.T) {
	work := removalRepo(t,
		map[string]string{"g.go": totalGuarded, "g_test.go": totalHelperTest},
		map[string]string{"g.go": totalHelper})
	bin := buildMutate(t)
	var out, errOut strings.Builder
	if c := run([]string{"-dir", work, "-mutate-bin", bin, "--", "go", "test", "./..."}, &out, &errOut); c != 0 {
		t.Fatalf("the sweep of the moved refusal exited %d:\n%s\n%s", c, out.String(), errOut.String())
	}
	if code, msg, why := hookOn(t, work, "gitpush -u origin feature"); code != 0 || msg != "" || why != "" {
		t.Errorf("a refusal moved into a helper was not allowed in silence: exit %d, %q, %q", code, msg, why)
	}
}

// A removal and an unswept change in one push: both are said.
func TestARemovalAndAnUnsweptChangeAreBothRefused(t *testing.T) {
	work := removalRepo(t,
		map[string]string{"g.go": totalGuarded, "k.go": guardedOne},
		map[string]string{"g.go": totalUnguarded, "k.go": guardedTwo})
	code, _, why := hookOn(t, work, "gitpush")
	if code != 2 || !strings.Contains(why, "DELETES refusal(s)") || !strings.Contains(why, "never swept as committed") {
		t.Fatalf("exit %d, one of the two was not said:\n%s", code, why)
	}
	if strings.Index(why, "DELETES") > strings.Index(why, "never swept") {
		t.Errorf("the removal should come first:\n%s", why)
	}
}

// Two removals in one function: each is asked for by its own line, with its condition.
func TestOneTrailerIsAskedPerRemovedCondition(t *testing.T) {
	const two = `package g

func F(a int) int {
	if a < 0 {
		return 0
	}
	if a > 9 {
		return 9
	}
	return a
}
`
	const none = `package g

func F(a int) int {
	return a
}
`
	work := removalRepo(t, map[string]string{"g.go": two}, map[string]string{"g.go": none})
	_, _, why := hookOn(t, work, "gitpush")
	for _, want := range []string{"Refusal-Removed: g.go:F: a < 0: <reason>", "Refusal-Removed: g.go:F: a > 9: <reason>"} {
		if n := strings.Count(why, want); n != 1 {
			t.Errorf("%q was asked %d times, want once:\n%s", want, n, why)
		}
	}
	if !strings.Contains(why, "g.go:F  if a < 0") || !strings.Contains(why, "g.go:F  if a > 9") {
		t.Errorf("a removal was not listed:\n%s", why)
	}
}

// --- where git or the source cannot answer: allowed, and said -------------

func TestWhatTheRemovalCheckCannotReadIsSaidNotSilent(t *testing.T) {
	removing := func(t *testing.T) string {
		return removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	}
	blobReads := map[string]int{"the base blob": 1, "a sibling blob": 2} // nth batch read that fails
	for _, tc := range []struct {
		name string
		work func(t *testing.T) string
		fail func(args []string) bool // which git call fails
		want string
	}{
		{"the file list", removing, func(a []string) bool { return a[0] == "diff" && slices.Contains(a, "--diff-filter=MDT") },
			"NOT JUDGED refusals removed: "},
		{"the list of what the push touches", func(t *testing.T) string {
			work := removing(t)
			_, base, err := baseOf(work)
			if err != nil {
				t.Fatal(err)
			}
			if err := addToLedger(rootOf(t, work), "other", []ledgerEntry{{"x.go", "F", "c", "b", fakeID, base, "", 0, "", 0}}); err != nil {
				t.Fatal(err)
			}
			return work
		}, func(a []string) bool {
			// Only the touched-files call: the trailers' log would otherwise fail
			// too and say the same words.
			return a[0] == "log" && slices.Contains(a, "--name-only")
		},
			// ⛔ UNREAD, which no waiver reaches: the ledger was not read against the push.
			"NOT JUDGED branch ledger not read against the push: "},
		// The package's blobs are read by one cat-file per side (gitBlobs): the base's
		// first, then HEAD's: blobReads names the first one that fails.
		{"the base blob", removing, nil, "NOT JUDGED g.go: "},
		{"the package listing", removing, func(a []string) bool { return a[0] == "ls-tree" },
			"NOT JUDGED g.go: "},
		// judgeFile shows HEAD:g.go first; the second is the package's.
		{"the package listing at HEAD", removing, func(a []string) bool { return a[0] == "ls-tree" && slices.Contains(a, "HEAD") },
			"NOT JUDGED g.go: "},
		{"a sibling blob", removing, nil, "NOT JUDGED g.go: "},
		{"the trailers", removing, func(a []string) bool { return a[0] == "log" },
			"NOT JUDGED refusals removed: "},
		// The trailers were read; only the messages' text, for a stray trailer, fails.
		{"the messages", removing, func(a []string) bool { return a[0] == "log" && slices.Contains(a, "--format=%B") },
			"NOT JUDGED refusals removed: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work := tc.work(t)
			if n := blobReads[tc.name]; n > 0 {
				failBlobsFrom(t, n, "git said no")
			}
			withGit(t, func(args []string) ([]byte, error, bool) {
				if tc.fail != nil && tc.fail(args) {
					return nil, errors.New("git said no"), true
				}
				return nil, nil, false
			})
			v := judged(t, work)
			found := false
			for _, u := range slices.Concat(v.failed, v.unread) {
				found = found || strings.HasPrefix(u, strings.TrimPrefix(tc.want, "NOT JUDGED ")) && strings.Contains(u, "git said no")
			}
			if !found {
				t.Errorf("failed = %q (unjudged %q), want one starting %q holding the git error", v.failed, v.unjudged, tc.want)
			}
			if len(v.removed) != 0 {
				t.Errorf("a removal was reported although git could not answer: %q", removedOf(v))
			}
		})
	}
}

// A base that does not parse is said (refusing it would deadlock the push that
// repairs it); a HEAD that does not parse is a REFUSAL, because it is the way to
// switch the check off.
func TestASourceThatDoesNotParseIsSaidAtTheBaseAndRefusedAtTheHead(t *testing.T) {
	broken := "package g\n\nfunc {\n"
	v := judged(t, removalRepo(t, map[string]string{"g.go": broken}, map[string]string{"g.go": totalUnguarded}))
	if len(v.removed) != 0 || len(v.broken) != 0 || !strings.Contains(strings.Join(v.unjudged, "\n"), "g.go") {
		t.Errorf("base: removed %q, broken %q, unjudged %q", removedOf(v), v.broken, v.unjudged)
	}
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": broken})
	v = judged(t, work)
	if len(v.broken) != 1 || !strings.HasPrefix(v.broken[0], "g.go: ") {
		t.Errorf("head: broken %q", v.broken)
	}
	code, msg, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush")
	if code != 2 || !strings.Contains(why, "unreadable  g.go: ") || !strings.Contains(why, "There is no") {
		t.Errorf("the waiver reached an unreadable package (exit %d, %q):\n%s", code, msg, why)
	}
}

// A sibling that cannot be parsed makes the package unreadable: that is said
// against the changed file, not skipped.
func TestASiblingThatDoesNotParseIsSaidAgainstTheChangedFile(t *testing.T) {
	broken := "package g\n\nfunc {\n"
	work := removalRepo(t,
		map[string]string{"g.go": totalGuarded, "h.go": broken},
		map[string]string{"g.go": totalGuarded + "\n// edited\n"})
	v := judged(t, work)
	found := false
	for _, u := range v.unjudged {
		found = found || strings.HasPrefix(u, "g.go: h.go: ")
	}
	if !found {
		t.Errorf("unjudged = %q, want one starting %q", v.unjudged, "g.go: h.go: ")
	}
}

// With nothing removed the trailers are not even read.
func TestTrailersAreNotReadWhenNothingIsRemoved(t *testing.T) {
	work := removalRepo(t,
		map[string]string{"g.go": totalGuarded},
		map[string]string{"g.go": totalGuarded + "\n// edited\n"})
	logged := false
	withGit(t, func(args []string) ([]byte, error, bool) {
		if args[0] == "log" {
			logged = true
			return nil, errors.New("git said no"), true
		}
		return nil, nil, false
	})
	v := judged(t, work)
	if logged || len(v.unjudged) != 0 {
		t.Errorf("log read = %v, unjudged = %q: nothing was removed, so nothing asks for a trailer", logged, v.unjudged)
	}
}

// A receiver list the parser accepts empty (with an error) still names a plain
// function, instead of indexing a receiver that is not there.
func TestFuncKeyOfAnEmptyReceiverIsThePlainName(t *testing.T) {
	f, _ := parser.ParseFile(token.NewFileSet(), "x.go", "package p\nfunc () M() {}\n", 0)
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv != nil && len(fd.Recv.List) == 0 {
			if got := funcKey(fd); got != "M" {
				t.Errorf("funcKey = %q, want M", got)
			}
			return
		}
	}
	t.Skip("the parser no longer keeps an empty receiver list")
}

func TestFuncKeyAndCalleeName(t *testing.T) {
	fns, err := funcsOf(".", "x.go", []byte(`package g

func Plain() {}

func (r *Gen[A, B]) M() { r.f(); g(); (func(){})(); h[int](); k[int, string]() }
`))
	if err != nil {
		t.Fatal(err)
	}
	if fns["Plain"] == nil || fns["Gen.M"] == nil || fns[packageLevel] == nil || len(fns) != 3 {
		t.Fatalf("keys = %v", fns)
	}
	if got := strings.Join(fns["Gen.M"].calls, ","); got != ".f,g,,h,k" {
		t.Errorf("calls = %q", got)
	}
}
