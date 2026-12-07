package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirOptionsMoveWhereAPushRuns(t *testing.T) {
	p := func(s string) string { return filepath.Clean(filepath.FromSlash(s)) }
	for _, tc := range []struct {
		cmd, dir string
		viaC     bool
	}{
		{"gitpush -C /x origin b", p("/x"), true},
		{"gitpush -C sub origin b", p("/a/sub"), true},
		{"cd /b && gitpush -C sub origin b", p("/b/sub"), true},
		{"gitpush -C /x -C y origin b", p("/x/y"), true},
		{"gitpush --dir /x origin b", p("/x"), true},
		{"gitpush --dir=/x --dir=z", p("/x/z"), true},
		{"brief -n 40 -- gitpush -C /x origin b", p("/x"), true},
		{"gitpush -C", "", true},
		{"gitpush -u origin b -C /x", "/a", false}, // after the operands it is gitpush's own argument
	} {
		got := pushesIn(tc.cmd, "/a")
		if len(got) != 1 || got[0].dir != tc.dir || got[0].viaC != tc.viaC {
			t.Errorf("%q: %+v, want dir %q viaC %v", tc.cmd, got, tc.dir, tc.viaC)
		}
	}
}

// -C is judged from the directory it names, whatever the cwd is; one that is not
// a work tree is refused as unreadable.
func TestGitpushDashCIsJudgedFromItsDirectory(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	parent, name := filepath.Dir(work), filepath.Base(work)
	work, parent = filepath.ToSlash(work), filepath.ToSlash(parent) // a shell reads `\U` as an escape
	run := func(cwd, cmd string) (int, string) {
		b, _ := json.Marshal(map[string]any{"tool_name": "Bash", "cwd": cwd,
			"tool_input": map[string]string{"command": cmd}})
		var out, errOut bytes.Buffer
		return hookMain(bytes.NewReader(b), &out, &errOut), errOut.String()
	}
	for _, tc := range []struct{ cwd, cmd string }{
		{"/", "gitpush -C " + work + " origin feature"},
		{parent, "gitpush -C " + name + " origin feature"},
		{"/", "cd " + parent + " && gitpush -C " + name + " origin feature"},
		{"/", "gitpush --dir " + work + " origin feature"},
		{"/", "brief -n 40 -- gitpush -C " + work + " origin feature"},
	} {
		if code, why := run(tc.cwd, tc.cmd); code != 2 || !strings.Contains(why, "g.go") {
			t.Errorf("%q from %q: exit %d\n%s", tc.cmd, tc.cwd, code, why)
		}
	}
	for _, cmd := range []string{
		"gitpush -C " + filepath.ToSlash(filepath.Join(parent, "nope")) + " origin feature",
		"gitpush -C " + filepath.ToSlash(t.TempDir()) + " origin feature", // exists, not a work tree
		"gitpush -C",
	} {
		if code, why := run(work, cmd); code != 2 || !strings.Contains(why, "a push the hook cannot read") {
			t.Errorf("%q: exit %d\n%s", cmd, code, why)
		}
	}
}
