package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Round 6. A reason the reader cannot follow is not a verdict about the
// directory the session stands in: a hidden push is REFUSED wherever the session
// starts (a clean clone, or a directory that is no work tree), and everyday work
// passes in a repository whose branch is not swept yet.
func TestAHiddenPushIsRefusedWhateverTheSessionDirectoryIs(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	root := filepath.Dir(work)
	clean := filepath.Join(root, "clean")
	gitIn(t, root, "clone", "-q", filepath.Join(root, "origin.git"), clean)
	plain := t.TempDir()
	wk := filepath.ToSlash(work)
	for _, cwd := range []string{work, clean, plain} {
		for _, c := range []struct{ name, cmd, reason string }{
			{"script written then run", "cd " + wk + " && cat > p.sh <<'EOF'\ngitpush origin feature\nEOF\nsh p.sh", "writes a file and runs something that is not an inert reader"},
			{"script cds itself", "cat > p.sh <<'EOF'\ncd " + wk + " && gitpush origin feature\nEOF\nsh p.sh", "writes a file and runs something that is not an inert reader"},
			{"CC runs it", "cd " + wk + ` && CC='sh -c "gitpush origin feature; exit 1" sh' go build ./cgo`, "the go command, which runs the programs"},
		} {
			code, _, why := hookOn(t, cwd, c.cmd)
			if code != 2 || !strings.Contains(why, c.reason) {
				t.Errorf("%s from %s: exit %d, want refused: %s\n%s", c.name, filepath.Base(cwd), code, c.reason, why)
			}
		}
	}
}

// The stated limit: a script run in the same call with the name nowhere in the
// text cannot be seen. The pre-push mode is what enforces it.
func TestAPushWhoseNameIsNowhereInTheTextIsTheStatedLimit(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	if code, _, why := hookOn(t, work, "p=gitp; ${p}ush origin feature"); code != 0 {
		t.Errorf("exit %d: the line names no push, so nothing is refused (the stated limit)\n%s", code, why)
	}
}

// Everyday commands pass in a repository whose branch is not swept yet, with or
// without a redirected output.
func TestEverydayWorkPassesInAnUnsweptRepo(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for _, cmd := range []string{
		"go test ./...",
		"go vet ./...",
		"go build ./...",
		"gotest -run TestX ./...",
		"MUTSWEEP_SKIP=1 go test ./...",
		"go test ./... > out.txt 2>&1",
		"make > build.log 2>&1",
		"mutsweep -sweep ./... > sweep.txt 2>&1",
		"go run ./cmd/x > out.txt",
		"git diff > change.patch && git apply --check change.patch",
	} {
		if code, _, why := hookOn(t, work, cmd); code != 0 {
			t.Errorf("%q: exit %d, want 0 (no push in it)\n%s", cmd, code, why)
		}
	}
}
