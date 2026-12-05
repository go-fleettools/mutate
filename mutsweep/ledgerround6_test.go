package main

// Round 6 of #57: no branch name, and no absorption outside the one-to-one matching.
// Every subtest FAILS when the push passes.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// r6Refused says whether the verdict refuses for a removal the ledger or the base knows.
func r6Refused(v verdictOf) bool {
	return len(v.removed) > 0 || len(v.unread) > 0 || len(v.failed) > 0
}

// The four routes by which a guard swept on one name is pushed under another (the
// security r5 review's M1): every one is refused, the name decides nothing.
func TestAGuardSweptUnderOneNameAndDeletedIsRefusedWhateverRouteRenamesTheBranch(t *testing.T) {
	second := func(r ref) bool { return r.line == 11 }
	none := func(*testing.T, string) {}
	work := func(t *testing.T, w string) { gitIn(t, w, "checkout", "-q", "-b", "work") }
	for _, tc := range []struct {
		name             string
		prep, post, last func(t *testing.T, w string)
	}{
		{"P0 control: swept and pushed under one branch name", work, none, none},
		{"P1 swept on main, then checkout -b work", none, work, none},
		{"P2 swept on work, then branch -m", work, none,
			func(t *testing.T, w string) { gitIn(t, w, "branch", "-m", "work", "renamed") }},
		{"P3 swept on work, pushed from a detached HEAD", work, none,
			func(t *testing.T, w string) { gitIn(t, w, "checkout", "-q", "--detach") }},
		{"P4 swept on work, pushed from a second branch name at the same commit", work, none,
			func(t *testing.T, w string) { gitIn(t, w, "checkout", "-q", "-b", "other") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := r3Repo(t)
			gitIn(t, w, "checkout", "-q", "main") // HEAD is the merge base
			tc.prep(t, w)
			r3put(t, w, "f.go", r3FTwo)
			r3sweep(t, w, "f.go", r3FTwo, second)
			tc.post(t, w)
			r3commit(t, w, "second check")
			r3put(t, w, "f.go", r3F)
			r3commit(t, w, "second check deleted")
			tc.last(t, w)
			if v := judged(t, w); !r6Refused(v) {
				t.Errorf("PASSES: the swept guard is deleted and nothing refuses (refused %v broken %q)", v.refused, v.broken)
			}
		})
	}
}

// M2 (round 7: flipped from "IsRefused"): another branch's entry for a guard the base
// holds, whose body is not the base's, in a file the push does not touch, removes
// nothing, whatever the pushed branch is called or is not.
func TestAnotherBranchsEntryIsNotARemovalWhateverThePushedBranchIsCalled(t *testing.T) {
	for name, move := range map[string]func(t *testing.T, w string){
		"unchanged":      func(*testing.T, string) {},
		"renamed to its": func(t *testing.T, w string) { gitIn(t, w, "branch", "-m", "other") },
		"another local branch": func(t *testing.T, w string) {
			gitIn(t, w, "checkout", "-q", "-b", "other")
		},
		"detached": func(t *testing.T, w string) { gitIn(t, w, "checkout", "-q", "--detach") },
	} {
		t.Run(name, func(t *testing.T) {
			w := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
			root := rootOf(t, w)
			_, base, err := baseOf(w)
			if err != nil {
				t.Fatal(err)
			}
			fns, err := funcsOf(".", "g.go", []byte(totalGuarded))
			if err != nil || len(fns["Total"].refs) != 1 {
				t.Fatalf("refs %v, %v", fns, err)
			}
			r := fns["Total"].refs[0]
			if err := addToLedger(root, "other", []ledgerEntry{{"g.go", "Total", r.cond, "{ return 1 , nil ; } ;", fakeID, base}}); err != nil {
				t.Fatal(err)
			}
			move(t, w)
			if v := judged(t, w); r6Refused(v) {
				t.Errorf("an entry of another branch name that nothing of the push held was refused (refused %v)", v.refused)
			}
		})
	}
}

// Round 7 (zpkb): a guard the base never held, added by a commit of the push and
// rewritten by a later one to return success (any spelling), is still held by the
// head: an addition, not a refusal removed. It was refused in round 6.
func TestAnAddedGuardRewrittenToReturnSuccessInAnySpellingIsNotARemoval(t *testing.T) {
	const head = "package g\n\nimport \"errors\"\n\nvar none error\n\nvar _ = errors.New\n\n"
	for name, src := range map[string]string{
		"return e (var e error earlier)": head + "func One(with *int) error {\n\tvar e error\n\tif with == nil {\n\t\treturn e\n\t}\n\treturn nil\n}\n",
		"return none (package nil)":      head + "func One(with *int) error {\n\tif with == nil {\n\t\treturn none\n\t}\n\treturn nil\n}\n",
		"return errors.Join()":           head + "func One(with *int) error {\n\tif with == nil {\n\t\treturn errors.Join()\n\t}\n\treturn nil\n}\n",
		"return err (named result)":      head + "func One(with *int) (err error) {\n\tif with == nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n",
		"return nil":                     head + "func One(with *int) error {\n\tif with == nil {\n\t\treturn nil\n\t}\n\treturn nil\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			w := r3Repo(t)
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, "n.go", src)
			r3commit(t, w, "rewritten")
			if v := judged(t, w); r6Refused(v) {
				t.Errorf("an added guard the head still holds was refused (refused %v)", v.refused)
			}
		})
	}
}

// The seven bodies that return success are none of them seen to refuse, and the calls
// that are not a refusal in form are not either.
func TestNoSuccessReturningBodyIsSeenToRefuse(t *testing.T) {
	for _, body := range []string{
		"{ return nil ; }",
		"{ return e ; }",
		"{ return none ; }",
		"{ return errors . Join ( ) ; }",
		"{ return err ; }",
		"{ return ( * int ) ( nil ) ; }",
		"{ return error ( nil ) ; }",
		"{ a ( ) . Fatal ( ) ; }",
		"{ os . Exit ( ) ; }",
		"{ os . Exit ( x ) ; }",
		"{ os . Exit ( 0 ) ; }",
		"{ foo . Bar ( ) ; }",
		"{ panic ( nil ) ; }",
		"{ panic ( ) ; }",
	} {
		if got := answers(t, "refusesBody", func() bool { return refusesBody(body) }); got {
			t.Errorf("refusesBody(%q) accepts a body that is not a refusal", body)
		}
	}
	for _, body := range []string{"{ panic ( \"\" ) ; }", "{ os . Exit ( 3 ) ; }", "{ return wrap ( err ) ; }"} {
		if got := answers(t, "refusesBody", func() bool { return refusesBody(body) }); !got {
			t.Errorf("refusesBody(%q) does not see a refusal", body)
		}
	}
}

// S1: a path git would quote (a space, a non-ASCII name) is read by its NUL-separated
// name, so the removal is refused, not `failed`.
func TestARemovalInAPathGitQuotesIsRefusedNotFailed(t *testing.T) {
	for _, p := range []string{"sp ace/g.go", "é/g.go", "tab\there/g.go"} {
		t.Run(p, func(t *testing.T) {
			if strings.Contains(p, "\t") && filepath.Separator == '\\' {
				t.Skip("a tab is no path character on Windows")
			}
			w := removalRepo(t, map[string]string{p: totalGuarded}, map[string]string{p: totalUnguarded})
			v := judged(t, w)
			if len(v.removed) == 0 || len(v.failed) != 0 {
				t.Errorf("removed %q failed %q unread %q", removedOf(v), v.failed, v.unread)
			}
		})
	}
}

// What the gate reads is bounded: a ledger file, and a git answer, over their limit are
// errors that refuse, never read whole and never truncated.
func TestTheLedgerAndGitAnswersAreBounded(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.json"), []byte(strings.Repeat("a", 64)), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func(old int64) func() { return func() { maxLedgerBytes = old } }(maxLedgerBytes))
	maxLedgerBytes = 16
	if _, err := readLedgerAt(dir, "x.json", "r"); err == nil || !strings.Contains(err.Error(), "over 16 bytes") {
		t.Errorf("an oversized ledger was read: %v", err)
	}
	if b, err := readBounded(filepath.Join(dir, "x.json"), 64); err != nil || len(b) != 64 {
		t.Errorf("a file of exactly the limit is refused: %d bytes, %v", len(b), err)
	}
	// A path that is a directory cannot be read as a file: that error is not "over".
	if _, err := readBounded(dir, 64); err == nil || strings.Contains(err.Error(), "over") {
		t.Errorf("a directory was read: %v", err)
	}

	w := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	root := rootOf(t, w)
	if out, err := gitOut(root, "show", "HEAD:g.go"); err != nil || len(out) == 0 {
		t.Fatalf("control: %d bytes, %v", len(out), err)
	}
	t.Cleanup(func(old int) func() { return func() { maxGitOut = old } }(maxGitOut))
	maxGitOut = 8
	if out, err := gitOut(root, "show", "HEAD:g.go"); err == nil || !strings.Contains(err.Error(), "over 8 bytes") || out != nil {
		t.Errorf("an oversized git answer was returned: %d bytes, %v", len(out), err)
	}
}

// The ledger is read ONCE per verdict, not once per generated file.
func TestTheLedgerIsReadOnceForAVerdict(t *testing.T) {
	w := r3Repo(t)
	r3put(t, w, "n.go", r3One)
	r3sweep(t, w, "n.go", r3One, nil)
	r3commit(t, w, "guarded")
	root := rootOf(t, w)
	calls := 0
	real := gitBulk
	t.Cleanup(func() { gitBulk = real })
	gitBulk = func(dir, stdin string, args ...string) ([]byte, error) {
		calls++
		return real(dir, stdin, args...)
	}
	v := verdictOf{root: root}
	first, err := v.ledger()
	if err != nil || len(first["n.go"]) == 0 {
		t.Fatalf("ledger %v, %v", first, err)
	}
	after := calls
	if after == 0 {
		t.Fatal("the control read no history at all")
	}
	for i := 0; i < 3; i++ {
		if got, _ := v.ledger(); len(got["n.go"]) == 0 {
			t.Fatal("the second read lost the entries")
		}
	}
	if calls != after {
		t.Errorf("the ledger was read again: %d git calls, then %d", after, calls)
	}
}
