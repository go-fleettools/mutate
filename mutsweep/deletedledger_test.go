package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// cloud-boot guest-init, 2026-12-15: a push whose commits DELETE a file holding
// guards of the branch ledger was refused with « branch ledger not read against
// the push: git show HEAD:<file> ... does not exist in 'HEAD' », trailers or not.
//
// Root cause: follow tied a function the push renamed into another file to its
// first name and rekeyed the head under it, so the head state held a key naming the
// file the push deletes; callsOf (called again after the rekeys, for the guards
// that are gone) read that file at HEAD, where it is absent.

const (
	delFn    = "func %s(with *int) (err error) {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n"
	delExtra = "func Extra(x int) error {\n\tif x < 0 {\n\t\treturn errors.New(\"neg\")\n\t}\n\treturn nil\n}\n"
	delHead  = "package g\n\nimport \"errors\"\n\n"
)

func delSrc(fn string, extra bool) string {
	s := delHead + strings.Replace(delFn, "%s", fn, 1)
	if extra {
		s += "\n" + delExtra
	}
	return s
}

// delRepo is a branch that wrote n.go (One and Extra, swept), moved One to m.go
// (Two) and then to p.go (Three), deleting the file each time and dropping Extra.
func delRepo(t *testing.T, trailer string) string {
	t.Helper()
	work := ciRepo(t)
	first := delSrc("One", true)
	ciPut(t, work, "n.go", first)
	ciSweep(t, work, "n.go", first)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", "add n.go")
	for _, mv := range [][2]string{{"n.go", "m.go"}, {"m.go", "p.go"}} {
		ciPut(t, work, mv[1], delSrc(map[string]string{"m.go": "Two", "p.go": "Three"}[mv[1]], false))
		if err := os.Remove(filepath.Join(work, mv[0])); err != nil {
			t.Fatal(err)
		}
		gitIn(t, work, "add", "-A")
		args := []string{"commit", "-qm", "move " + mv[0] + " to " + mv[1]}
		if trailer != "" && mv[1] == "p.go" {
			args = append(args, "-m", trailer)
		}
		gitIn(t, work, args...)
	}
	return work
}

const delTrailer = "Refusal-Removed: n.go:Extra: x < 0: dropped with the file"

func TestAFileThePushDeletesWithATrailerIsAllowed(t *testing.T) {
	ciWant(t, judged(t, delRepo(t, delTrailer)))
}

func TestAFileThePushDeletesWithoutATrailerIsRefused(t *testing.T) {
	ciWant(t, judged(t, delRepo(t, "")), "n.go:Extra  if x < 0")
}

// The working tree: an absent file is absent; any other failure is an error.
func TestAnAbsentFileOfTheWorkingTreeIsToldFromAnUnreadableOne(t *testing.T) {
	tr := &trees{root: t.TempDir(), parsed: map[string]state{}}
	if g, err := tr.callsOf(state{"gone.go\x00f": nil}, true); err != nil || len(g.fns) != 0 {
		t.Fatalf("an absent file holds no function and no error, got %v, %v", g, err)
	}
	if err := os.WriteFile(filepath.Join(tr.root, "d"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.callsOf(state{"d/a.go\x00f": nil}, true); err == nil {
		t.Fatal("a path under a file (ENOTDIR) read as an absent file")
	}
}

// A path the system cannot even look up (a name too long, ENAMETOOLONG) is no
// absence either, though its directory exists: only "does not exist" is one.
func TestAPathTooLongToLookUpIsNotAnAbsentFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows answers a long name with its own error text")
	}
	tr := &trees{root: t.TempDir(), parsed: map[string]state{}}
	if err := os.Mkdir(filepath.Join(tr.root, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.callsOf(state{"x/" + strings.Repeat("a", 300) + ".go\x00f": nil}, true); err == nil {
		t.Fatal("a name too long to look up read as an absent file")
	}
}

// A file in a directory the push deletes is absent too; a root that is gone is not.
func TestAFileInADeletedDirectoryIsAbsentButAGoneRootIsNot(t *testing.T) {
	tr := &trees{root: t.TempDir(), parsed: map[string]state{}}
	if g, err := tr.callsOf(state{"x/y/gone.go\x00f": nil}, true); err != nil || len(g.fns) != 0 {
		t.Fatalf("a file in deleted directories holds nothing and no error, got %v, %v", g, err)
	}
	tr = &trees{root: filepath.Join(t.TempDir(), "nowhere"), parsed: map[string]state{}}
	if _, err := tr.callsOf(state{"gone.go\x00f": nil}, true); err == nil {
		t.Fatal("a root that does not exist read as an absent file")
	}
}

// The question "is it absent" is a read, and counts against the bound.
func TestTheQuestionOfAnAbsentFileCountsAsARead(t *testing.T) {
	tr := &trees{root: t.TempDir(), parsed: map[string]state{}, work: maxWork - 1}
	if _, err := tr.callsOf(state{"gone.go\x00f": nil}, true); err == nil {
		t.Fatal("the absence question was free")
	}
}

// A HEAD git cannot read (here: no repository) is not an absent file.
func TestAHeadGitCannotReadIsNotAnAbsentFile(t *testing.T) {
	tr := &trees{root: t.TempDir(), parsed: map[string]state{}}
	if g, err := tr.callsOf(state{"a.go\x00f": nil}, false); err == nil {
		t.Fatalf("an unreadable HEAD gave a call graph %+v", g)
	}
}

// Anything but an absent path stays unread: a bad rev must not read as a deleted file.
func TestAnUnreadableHeadIsStillUnread(t *testing.T) {
	work := delRepo(t, delTrailer)
	tr := &trees{root: work}
	if _, err := tr.callsOf(state{"p.go\x00Three": nil}, false); err != nil {
		t.Fatalf("a file at HEAD is not read: %v", err)
	}
	if g, err := tr.callsOf(state{"m.go\x00Two": nil}, false); err != nil || len(g.fns) != 0 {
		t.Fatalf("a file HEAD lacks holds no function and no error, got %v, %v", g, err)
	}
	// A corrupt object: the blob of p.go is gone from the object store.
	blob := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD:p.go"))
	obj := filepath.Join(work, ".git", "objects", blob[:2], blob[2:])
	if err := os.Chmod(obj, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(obj, []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.callsOf(state{"p.go\x00Three": nil}, false); err == nil {
		t.Fatal("a corrupt object read as a file")
	}
	// ... and through the judge: it names the push unread.
	v, err := judge(work, "")
	if err == nil && len(v.unread) == 0 {
		t.Fatalf("a corrupt object let the push through: %+v", v)
	}
}
