package main

// Round 7 of #57: a ledger entry is NOT a removal when its guard is absent from the
// push base, absent from the pushed head AND absent from every commit of the push
// (base..head): a draft swept in a dirty tree and reverted before any commit, which
// the push neither adds nor removes (go-authn/harden#8). A guard some commit of the
// push held and a later commit dropped, or one the base held, stays a removal.
// Content decides, never a branch name.

import (
	"errors"
	"testing"
)

const r7Extra = "\nfunc G() int { return 2 }\n"

// (a) The harden#8 shape: the guard was swept in the dirty tree, reverted, never
// committed; the push edits other lines of the same file.
func TestADraftNeverCommittedIsNotARemoval(t *testing.T) {
	w := r3Repo(t)
	second := func(r ref) bool { return r.line == 11 }
	r3put(t, w, "f.go", r3FTwo)
	r3sweep(t, w, "f.go", r3FTwo, second)
	r3put(t, w, "f.go", r3F+r7Extra)
	r3commit(t, w, "edit another line of the file")
	if v := judged(t, w); r6Refused(v) {
		t.Errorf("a never-committed draft was refused: removed %q unread %q failed %q", removedOf(v), v.unread, v.failed)
	}
}

// (b) The draft was committed in the push and a later commit of the push drops it.
func TestADraftCommittedThenDroppedInTheRangeIsRefused(t *testing.T) {
	w := r3Repo(t)
	second := func(r ref) bool { return r.line == 11 }
	r3put(t, w, "f.go", r3FTwo)
	r3commit(t, w, "second check")
	r3sweep(t, w, "f.go", r3FTwo, second)
	r3put(t, w, "f.go", r3F)
	r3commit(t, w, "drop the second check")
	if v := judged(t, w); !r6Refused(v) {
		t.Errorf("PASSES: a guard committed and dropped in the push was not refused (refused %v)", v.refused)
	}
}

// (c) The base holds the guard and the head does not.
func TestAGuardOfTheBaseGoneAtTheHeadIsRefused(t *testing.T) {
	w := removalRepo(t, map[string]string{"f.go": r3FTwo}, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
	r3sweep(t, w, "f.go", r3FTwo, func(r ref) bool { return r.line == 11 })
	r3put(t, w, "f.go", r3F)
	r3commit(t, w, "drop the second check")
	if v := judged(t, w); !r6Refused(v) {
		t.Errorf("PASSES: a guard of the base gone at the head was not refused (refused %v)", v.refused)
	}
}

// The zpkb shape (go-zpkg/zpkb exactpin): the base holds NO such guard, a commit of the
// push adds it, a later commit rewrites its body, and the head still holds it. That is
// an addition, so the older body is no refusal that was removed.
const (
	r7NoGuard   = "package g\n\nfunc F(a, b func() error) error {\n\t_ = a()\n\t_ = b()\n\treturn nil\n}\n"
	r7Rewritten = "package g\n\nfunc F(a, b func() error) error {\n\terr := a()\n\tif err != nil {\n\t\t_ = b()\n\t\treturn err\n\t}\n\t_ = b()\n\treturn nil\n}\n"
)

func r7AddedThen(t *testing.T, then string) string {
	w := removalRepo(t, map[string]string{"f.go": r7NoGuard}, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
	r3put(t, w, "f.go", r3F)
	r3commit(t, w, "add the guard")
	r3sweep(t, w, "f.go", r3F, func(r ref) bool { return r.line == 5 })
	r3put(t, w, "f.go", then)
	r3commit(t, w, "then")
	return w
}

func TestAGuardAddedInTheRangeAndRewrittenAtTheHeadIsNotARemoval(t *testing.T) {
	w := r7AddedThen(t, r7Rewritten)
	if v := judged(t, w); r6Refused(v) {
		t.Errorf("an added guard whose body a later commit rewrote was refused: removed %q unread %q failed %q", removedOf(v), v.unread, v.failed)
	}
}

// Base 0, range 1, head 0: added, then dropped by a later commit of the push.
func TestAGuardAddedInTheRangeAndDroppedAtTheHeadIsRefused(t *testing.T) {
	w := r7AddedThen(t, r7NoGuard)
	if v := judged(t, w); !r6Refused(v) {
		t.Errorf("PASSES: a guard added then dropped inside the push was not refused (refused %v)", v.refused)
	}
}

// Base 1, range 2, head 1 is TestADraftCommittedThenDroppedInTheRangeIsRefused above:
// the second `err != nil` is beyond the base's one, a commit held it, the head does not.

// A guard swept at a commit the base holds, in a file the push does not touch, is
// not this push's: main's own later edit is no removal by it.
func TestAnInheritedEntryInAnUntouchedFileIsNotJudged(t *testing.T) {
	w := r3Repo(t)
	gitIn(t, w, "checkout", "-q", "main")
	r3put(t, w, "n.go", r3One)
	r3commit(t, w, "guard")
	r3sweep(t, w, "n.go", r3One, nil)
	r3put(t, w, "n.go", r3OneNone)
	r3commit(t, w, "main drops the guard")
	gitIn(t, w, "push", "origin", "main")
	gitIn(t, w, "checkout", "-q", "feature")
	gitIn(t, w, "rebase", "main")
	if v := judged(t, w); r6Refused(v) {
		t.Errorf("an inherited entry was judged: removed %q unread %q failed %q", removedOf(v), v.unread, v.failed)
	}
}

// The same entry swept BEFORE the commit that holds the guard (a dirty-tree draft on
// main, which then drops the guard): in none of base, head or the range, so not a
// removal by this push. Flipped in round 7 (it was refused in round 6).
func TestADirtyTreeDraftOfAnUntouchedFileIsNotARemoval(t *testing.T) {
	w := r3Repo(t)
	gitIn(t, w, "checkout", "-q", "main")
	r3put(t, w, "n.go", r3One)
	r3sweep(t, w, "n.go", r3One, nil)
	r3commit(t, w, "guard")
	r3put(t, w, "n.go", r3OneNone)
	r3commit(t, w, "main drops the guard")
	gitIn(t, w, "push", "origin", "main")
	gitIn(t, w, "checkout", "-q", "feature")
	gitIn(t, w, "rebase", "main")
	if v := judged(t, w); r6Refused(v) {
		t.Errorf("a draft in none of base, head or range was refused: removed %q", removedOf(v))
	}
}

// A guard committed, swept and then reset or amended away never reached the push.
func TestASweptGuardResetOrAmendedAwayIsNotARemoval(t *testing.T) {
	second := func(r ref) bool { return r.line == 11 }
	for name, away := range map[string]func(t *testing.T, w string){
		"reset": func(t *testing.T, w string) { gitIn(t, w, "reset", "-q", "--hard", "HEAD~1") },
		"amend": func(t *testing.T, w string) {
			r3put(t, w, "f.go", r3F)
			gitIn(t, w, "add", "-A")
			gitIn(t, w, "commit", "-q", "--amend", "--allow-empty", "-m", "amended")
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := r3Repo(t)
			r3put(t, w, "f.go", r3FTwo)
			r3commit(t, w, "second check")
			r3sweep(t, w, "f.go", r3FTwo, second)
			away(t, w)
			if v := judged(t, w); r6Refused(v) {
				t.Errorf("a guard no commit of the push held was refused: removed %q", removedOf(v))
			}
		})
	}
}

// seenInRange keeps every entry when it cannot read the range.
func TestSeenInRangeKeepsEverythingWhenItCannotRead(t *testing.T) {
	e := []ledgerEntry{{File: "f.go", Fn: "F", Cond: "c", Body: "b"}}
	if got := seenInRange(t.TempDir(), "nope", "HEAD", "f.go", e); len(got) != 1 {
		t.Errorf("unreadable range: kept %d of 1", len(got))
	}
	if got := seenInRange(t.TempDir(), "nope", "HEAD", "f.go", nil); len(got) != 0 {
		t.Errorf("no entries: kept %d", len(got))
	}
}

const (
	r7Valid  = "package g\n\nfunc F(x *int) error {\n\tif x == nil {\n\t\treturn errors.New(\"x\")\n\t}\n\treturn nil\n}\n"
	r7Broken = "package g\n\nfunc F( {\n"
)

// A file that does not parse at the base, or at a commit of the push, keeps every entry.
func TestSeenInRangeKeepsEverythingWhenAFileDoesNotParse(t *testing.T) {
	e := []ledgerEntry{{File: "f.go", Fn: "F", Cond: "c", Body: "b"}}
	for name, tc := range map[string][2]string{
		"base does not parse":   {r7Broken, r7Valid},
		"commit does not parse": {r7Valid, r7Broken},
	} {
		t.Run(name, func(t *testing.T) {
			w := removalRepo(t, map[string]string{"f.go": tc[0]}, map[string]string{"f.go": tc[1]})
			_, base, err := baseOf(w)
			if err != nil {
				t.Fatal(err)
			}
			if got := seenInRange(rootOf(t, w), base, "HEAD", "f.go", e); len(got) != 1 {
				t.Errorf("kept %d of 1", len(got))
			}
		})
	}
}

// A commit in the MIDDLE of the push that does not parse, between a base and a head that do.
func TestSeenInRangeKeepsEverythingWhenAMiddleCommitDoesNotParse(t *testing.T) {
	w := removalRepo(t, map[string]string{"f.go": r7Valid}, map[string]string{"f.go": r7Broken})
	_, base, err := baseOf(w)
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, w, "f.go", r7Valid)
	commitAllFiles(t, w, "fixed")
	e := []ledgerEntry{{File: "f.go", Fn: "F", Cond: "c", Body: "b"}}
	if got := seenInRange(rootOf(t, w), base, "HEAD", "f.go", e); len(got) != 1 {
		t.Errorf("kept %d of 1", len(got))
	}
}

// A push of more than maxRangeCommits commits is not read: every entry stays.
func TestSeenInRangeKeepsEverythingPastTheCommitBound(t *testing.T) {
	w := removalRepo(t, map[string]string{"f.go": r7Valid}, map[string]string{"h.go": "package g\n"})
	_, base, err := baseOf(w)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= maxRangeCommits; i++ {
		gitIn(t, w, "commit", "-q", "--allow-empty", "-m", "x")
	}
	e := []ledgerEntry{{File: "f.go", Fn: "F", Cond: "c", Body: "b"}}
	if got := seenInRange(rootOf(t, w), base, "HEAD", "f.go", e); len(got) != 1 {
		t.Errorf("kept %d of 1 past the bound", len(got))
	}
}

// movedTo: a function of the entries defined by another file of the push is moved; one
// defined nowhere is not; a package that cannot be listed answers true.
func TestMovedToReadsThePackage(t *testing.T) {
	w := removalRepo(t, map[string]string{"a/g.go": "package a\n\nfunc H() int { return 1 }\n"}, map[string]string{"a/z.go": "package a\n"})
	root := rootOf(t, w)
	touched := []string{"a/g.go"}
	if !movedTo(root, "HEAD", "a/f.go", touched, []ledgerEntry{{Fn: "H"}}, map[string]pkgReadOf{}) {
		t.Error("a function defined in a touched file of the package was not seen as moved")
	}
	if movedTo(root, "HEAD", "a/f.go", touched, []ledgerEntry{{Fn: "Nope"}}, map[string]pkgReadOf{}) {
		t.Error("a function defined nowhere was seen as moved")
	}
	withGit(t, func(args []string) ([]byte, error, bool) {
		if args[0] == "ls-tree" {
			return nil, errors.New("git said no"), true
		}
		return nil, nil, false
	})
	if !movedTo(root, "HEAD", "a/f.go", touched, []ledgerEntry{{Fn: "H"}}, map[string]pkgReadOf{}) {
		t.Error("an unreadable package was not judged")
	}
}
