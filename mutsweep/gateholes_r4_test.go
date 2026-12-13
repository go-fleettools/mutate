package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Unit tests for the pieces of the push gate that round 4 of #72 found open:
// the raw listing (-z, every status, the mode), the condition span, and the
// removal side's type change.

func TestPushedFilesReadsRawZListing(t *testing.T) {
	list := ":000000 100644 0000000 1111111 A\x00é.go\x00" +
		":100644 100644 1111111 2222222 R090\x00old.go\x00new.go\x00" +
		":100644 100755 1111111 2222222 C075\x00src.go\x00dup.go\x00" +
		":100644 120000 1111111 2222222 T\x00link.go\x00" +
		":100644 100644 1111111 2222222 M\x00a_test.go\x00" +
		":100644 100644 1111111 2222222 M\x00testdata/x.go\x00" +
		":100644 100644 1111111 2222222 M\x00vendor/y.go\x00" +
		":100644 100644 1111111 2222222 M\x00notes.txt\x00"
	got, err := pushedFiles([]byte(list))
	if err != nil {
		t.Fatal(err)
	}
	want := []pushedFile{
		{path: "é.go", mode: "100644"},
		{path: "new.go", old: "old.go", mode: "100644"},
		{path: "dup.go", old: "src.go", mode: "100755"},
		{path: "link.go", mode: "120000"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
	if got, err := pushedFiles(nil); err != nil || len(got) != 0 {
		t.Errorf("an empty listing: %v, %v", got, err)
	}
}

func TestPushedFilesRefusesWhatItCannotRead(t *testing.T) {
	for name, list := range map[string]string{
		"not raw":      "a.go\x00",
		"no colon":     "100644 100644 1111111 2222222 M\x00a.go\x00",
		"cut short":    ":100644 100644 1111111 2222222 M",
		"empty name":   ":100644 100644 1111111 2222222 M\x00\x00a.go\x00",
		"empty old":    ":100644 100644 1111111 2222222 R100\x00\x00new.go\x00",
		"short":        ":100644 100644 1111111 M\x00a.go\x00",
		"no name":      ":100644 100644 1111111 2222222 M\x00",
		"rename 1 nam": ":100644 100644 1111111 2222222 R100\x00old.go\x00",
		"copy 1 name":  ":100644 100644 1111111 2222222 C100\x00old.go",
	} {
		func() {
			// A parser that no longer refuses may crash on the listing instead;
			// that is a failed assertion here, not a lost test binary.
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%s: panicked (%v) instead of refusing", name, r)
				}
			}()
			if got, err := pushedFiles([]byte(list)); err == nil {
				t.Errorf("%s: read as %v, want an error", name, got)
			}
		}()
	}
}

// A listing the gate cannot parse is a refusal, never "no pushed files".
func TestAListingTheGateCannotParseRefuses(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	withGit(t, func(args []string) ([]byte, error, bool) {
		if len(args) > 1 && args[0] == "diff" && args[1] == "--raw" {
			return []byte("g.go\x00"), nil, true
		}
		return nil, nil, false
	})
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 || !strings.Contains(why, "not a raw entry") {
		t.Errorf("exit %d, %q, %q: an unreadable listing was not refused", code, msg, why)
	}
}

// changedLines no longer serves the gate, but it still answers an error rather
// than an empty set when git fails.
func TestChangedLinesReportsAGitFailure(t *testing.T) {
	withGit(t, func(args []string) ([]byte, error, bool) {
		return nil, errors.New("git gone"), true
	})
	got, err := changedLines(t.TempDir(), "HEAD", "g.go")
	if err == nil || got != nil {
		t.Errorf("got %v, %v: a git failure was read as no change", got, err)
	}
}

func TestChangeSetJudgesTheWholeCondition(t *testing.T) {
	g := guard{line: 10, condEnd: 12, end: 15}
	for name, tc := range map[string]struct {
		hs   changeSet
		want bool
	}{
		"first line":       {changeSet{{10, 1}}, true},
		"second line":      {changeSet{{11, 1}}, true},
		"last line":        {changeSet{{12, 1}}, true},
		"body only":        {changeSet{{13, 2}}, false},
		"before":           {changeSet{{9, 1}}, false},
		"deleted inside":   {changeSet{{10, 0}}, true},
		"deleted inside 2": {changeSet{{11, 0}}, true},
		"deleted after":    {changeSet{{12, 0}}, false},
		"deleted before":   {changeSet{{9, 0}}, false},
		"span covering":    {changeSet{{8, 10}}, true},
		"none":             {nil, false},
	} {
		if got := tc.hs.touches(g); got != tc.want {
			t.Errorf("%s: touches = %v, want %v", name, got, tc.want)
		}
	}
	// A hand-built guard spans its own line.
	if !(changeSet{{5, 1}}).touches(guard{line: 5}) || (changeSet{{6, 1}}).touches(guard{line: 5}) {
		t.Error("a guard without a condEnd must span its own line alone")
	}
}

// The removal side reads a type change: a regular file replaced by a link is a
// file whose refusals are gone, and the gate must not leave it out of its list.
func TestRemovalSideSeesATypeChange(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	gitIn(t, work, "checkout", "-q", "-b", "retyped", "main")
	if err := os.WriteFile(filepath.Join(work, "plain.txt"), []byte("package g\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(work, "g.go")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("plain.txt", filepath.Join(work, "g.go")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", "g.go becomes a link to code without the refusal")
	_, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	v := verdictOf{root: work}
	judgeRemoved(&v, base, false)
	if len(v.removed)+len(v.broken)+len(v.failed)+len(v.unjudged) == 0 {
		t.Errorf("a type change was not read by the removal side: %+v", v)
	}
}

// A refusal keeps its condition's last line.
func TestGuardKnowsWhereItsConditionEnds(t *testing.T) {
	src := "package g\n\nfunc F(n int) error {\n\tif n < 0 ||\n\t\tn > 100 {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "g.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	gs, err := guardsIn(dir, "g.go", []byte(strings.Clone(src)), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 1 || gs[0].line != 4 || gs[0].condEnd != 5 {
		t.Fatalf("got %+v, want one guard at line 4 whose condition ends on line 5", gs)
	}
}
