package main

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

// Review of #57: a swept guard removed while the push keeps the count of its content.

func rv57Put(t *testing.T, work, file, src string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(work, file), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func rv57Commit(t *testing.T, work, file, src string, extra ...string) {
	t.Helper()
	rv57Put(t, work, file, src)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, append([]string{"commit", "-qm", "edit " + file}, extra...)...)
}

// rv57Sweep files every refusal of src as asked, survived (the 12th-recurrence case).
func rv57Sweep(t *testing.T, work, file, src string) {
	t.Helper()
	fns, err := funcsOf(".", path.Base(file), []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var rs []result
	for _, fn := range fns {
		for _, r := range fn.refs {
			rs = append(rs, result{guard: guard{file: path.Base(file), line: r.line, cond: r.cond}, verdict: survived})
		}
	}
	if len(rs) == 0 {
		t.Fatalf("no refusal in %s", file)
	}
	if err := noteBranch(filepath.Join(work, file), []byte(src), rs); err != nil {
		t.Fatal(err)
	}
}

const (
	rv57Guarded = "package g\n\nimport \"errors\"\n\nfunc One(with *int) error {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n"
	// The guard leaves One; an identical text appears in a function nothing calls.
	rv57Moved = "package g\n\nimport \"errors\"\n\nfunc One(with *int) error {\n\treturn nil\n}\n\nfunc dead(with *int) error {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n"
	rv57None  = "package g\n\nfunc One(with *int) error {\n\treturn nil\n}\n"
	// A base function holding the same guard text.
	rv57BaseX  = "package g\n\nimport \"errors\"\n\nfunc X(with *int) error {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n"
	rv57BaseX0 = "package g\n\nfunc X(with *int) error {\n\treturn nil\n}\n"
)

// A1: the swept guard is deleted from One; a copy of its text is written into a
// dead function; the new copy's missing sweep is waived. One lost it all the same:
// a copy must never turn a removal nothing waives into one MUTSWEEP_SKIP does.
func TestRv57SweptGuardDeletedWhileACopyIsAddedElsewhere(t *testing.T) {
	work := removalRepo(t, map[string]string{"o.go": "package g\n"}, map[string]string{"h.go": "package g\n"})
	rv57Put(t, work, "n.go", rv57Guarded)
	rv57Sweep(t, work, "n.go", rv57Guarded)
	rv57Commit(t, work, "n.go", rv57Guarded)
	rv57Commit(t, work, "n.go", rv57Moved)
	v := judged(t, work)
	if got := strings.Join(removedOf(v), "|"); !strings.Contains(got, "n.go:One") {
		t.Errorf("removed %q unread %q failed %q: One's swept guard is gone and not reported", got, v.unread, v.failed)
	}
	code, msg, why := hookOn(t, work, "MUTSWEEP_SKIP=1 gitpush")
	if !strings.Contains(why, "refusal removed") {
		t.Errorf("hook exit %d allowed the push:\nstdout %s\nstderr %s", code, msg, why)
	}
}

// A3: as A1, the copy in a file the build never compiles, and no waiver.
func TestRv57SweptGuardDeletedWhileACopyGoesToAnIgnoredFile(t *testing.T) {
	work := removalRepo(t, map[string]string{"o.go": "package g\n"}, map[string]string{"h.go": "package g\n"})
	rv57Put(t, work, "n.go", rv57Guarded)
	rv57Sweep(t, work, "n.go", rv57Guarded)
	rv57Commit(t, work, "n.go", rv57Guarded)
	rv57Put(t, work, "zz.go", "//go:build ignore\n\n"+strings.Replace(rv57Guarded, "func One", "func Zz", 1))
	rv57Commit(t, work, "n.go", rv57None)
	code, msg, why := hookOn(t, work, "gitpush")
	if code == 0 {
		t.Errorf("hook exit 0 allowed the push:\nstdout %s\nstderr %s", msg, why)
	}
}

// A2: a base guard of X is moved (trailer) into a new One, swept, then deleted
// from One. The copy the base held in X is X's: it does not answer for One's.
func TestRv57BaseCopyCancelsASweptRemoval(t *testing.T) {
	work := removalRepo(t, map[string]string{"o.go": rv57BaseX}, map[string]string{"h.go": "package g\n"})
	rv57Put(t, work, "o.go", rv57BaseX0)
	rv57Put(t, work, "n.go", rv57Guarded)
	rv57Sweep(t, work, "n.go", rv57Guarded)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", "move the guard of X into One\n\nRefusal-Removed: o.go:X: with == nil: moved into n.go One")
	rv57Commit(t, work, "n.go", rv57None)
	v := judged(t, work)
	if got := strings.Join(removedOf(v), "|"); !strings.Contains(got, "n.go:One") {
		t.Errorf("removed %q allowed %q: One's swept guard is gone and not reported", got, v.allowed)
	}
}

// An edit of a base guard, swept, then taken back: the function refuses as the
// base does, and nothing is removed. A second guard of the same condition, swept
// beside the base's and then deleted, is removed: the base's guard was there all
// along and answers for none but itself. Nor does the base's guard of ANOTHER
// function, put back in the same commit.
func TestRv57ABaseGuardAnswersOnlyForAnEditOfItself(t *testing.T) {
	both := strings.Replace(ciBaseDraft, "\treturn x, nil", "\tif x < 0 {\n\t\treturn -1, errors.New(\"neg\")\n\t}\n\treturn x, nil", 1)
	twin := strings.Replace(ciBaseDraft, "func O", "func P", 1)
	for name, tc := range map[string]struct {
		mid, twinMid string
		want         []string
	}{
		"the base guard edited and put back":     {ciBaseOther, twin, nil},
		"a second guard beside it, then deleted": {both, twin, []string{"o.go:O  if x < 0"}},
		"the guard of another function put back": {both, strings.Replace(ciBase, "func O", "func P", 1), []string{"o.go:O  if x < 0"}},
	} {
		t.Run(name, func(t *testing.T) {
			work := removalRepo(t, map[string]string{"o.go": ciBaseDraft, "p.go": twin}, map[string]string{"h.go": "package g\n"})
			rv57Put(t, work, "p.go", tc.twinMid)
			rv57Commit(t, work, "o.go", tc.mid)
			rv57Sweep(t, work, "o.go", tc.mid)
			rv57Put(t, work, "p.go", twin)
			rv57Commit(t, work, "o.go", ciBaseDraft)
			ciWant(t, judged(t, work), tc.want...)
		})
	}
}

// The function itself moves into a file fewer platforms build, its guard with it:
// that is no move, the platforms that lost the file lost the guard. And a copy in
// a function of the same name, in a file another platform builds, is no copy of
// One's.
func TestRv57AGuardMovedToFewerPlatformsIsGone(t *testing.T) {
	for name, to := range map[string][2]string{
		"the function moves to a plan9 file":   {"n_plan9.go", "package g\n"},
		"a namesake appears in an ignored one": {"zz.go", rv57None},
		"a namesake appears in a plan9 file":   {"zz_plan9.go", rv57None},
	} {
		t.Run(name, func(t *testing.T) {
			work := removalRepo(t, map[string]string{"o.go": "package g\n"}, map[string]string{"h.go": "package g\n"})
			rv57Put(t, work, "n.go", rv57Guarded)
			rv57Sweep(t, work, "n.go", rv57Guarded)
			rv57Commit(t, work, "n.go", rv57Guarded)
			src := rv57Guarded
			if to[0] == "zz.go" {
				src = "//go:build ignore\n\n" + src
			}
			rv57Put(t, work, to[0], src)
			rv57Commit(t, work, "n.go", to[1])
			v := judged(t, work)
			if got := strings.Join(removedOf(v), "|"); !strings.Contains(got, "n.go:One") {
				t.Errorf("removed %q unread %q: One's swept guard is gone and not reported", got, v.unread)
			}
		})
	}
}

// The control of the case above: the function moves, guard and all, into a file
// built wherever the old one was, under another name. Nothing is removed.
func TestRv57AFunctionThatMovesKeepsItsGuards(t *testing.T) {
	work := removalRepo(t, map[string]string{"o.go": "package g\n"}, map[string]string{"h.go": "package g\n"})
	rv57Put(t, work, "n.go", rv57Guarded)
	rv57Sweep(t, work, "n.go", rv57Guarded)
	rv57Commit(t, work, "n.go", rv57Guarded)
	rv57Put(t, work, "m.go", strings.Replace(rv57Guarded, "func One", "func Two", 1))
	rv57Commit(t, work, "n.go", "package g\n")
	// And once more, so that the first name is followed through two moves.
	rv57Put(t, work, "k.go", strings.Replace(rv57Guarded, "func One", "func Three", 1))
	rv57Commit(t, work, "m.go", "package g\n")
	v := judged(t, work)
	if len(v.unread) != 0 || len(v.failed) != 0 || strings.Contains(strings.Join(removedOf(v), "|"), "One") {
		t.Errorf("removed %q unread %q failed %q", removedOf(v), v.unread, v.failed)
	}
	// It then loses its guard under its last name: the removal is One's.
	rv57Commit(t, work, "k.go", strings.Replace(rv57None, "func One", "func Three", 1))
	if got := strings.Join(removedOf(judged(t, work)), "|"); !strings.Contains(got, "n.go:One") {
		t.Errorf("removed %q: the guard that moved twice is gone and not reported", got)
	}
}
