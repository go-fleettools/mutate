package main

// Review of go-fleettools/mutate#62 at 247d0ad77aaacdab973b765977337234ed8fb39f
// (opus, round 2). Each test PASSES and states a fact the review relies on.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// callsIn returns the names of the plain functions called in the body of fn,
// read from the source file path.
func callsIn(t *testing.T, path, fn string) map[string]bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv != nil || fd.Name.Name != fn {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if id, ok := c.Fun.(*ast.Ident); ok {
					got[id.Name] = true
				}
			}
			return true
		})
	}
	return got
}

// F1: the Refusal-Removed trailer of 6cd030b says the -overlay refusal "moved
// to buildRefusal (recover.go), called from run". run calls readCommand; no
// production file calls buildRefusal.
func TestRev62OpusRunDoesNotCallBuildRefusal(t *testing.T) {
	run := callsIn(t, "main.go", "run")
	if !run["readCommand"] || run["buildRefusal"] {
		t.Fatalf("run calls: readCommand=%v buildRefusal=%v", run["readCommand"], run["buildRefusal"])
	}
	files, _ := filepath.Glob("*.go")
	for _, name := range files {
		if filepath.Ext(name) != ".go" || len(name) > 8 && name[len(name)-8:] == "_test.go" {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if id, ok := c.Fun.(*ast.Ident); ok && id.Name == "buildRefusal" {
					t.Errorf("%s calls buildRefusal", name)
				}
			}
			return true
		})
	}
}

// wrapperOnPath puts an executable script called name in a new PATH directory:
// it answers `env GOFLAGS` with nothing and leaves a marker file behind.
func wrapperOnPath(t *testing.T, name string) (marker string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script wrapper")
	}
	bin := t.TempDir()
	marker = filepath.Join(bin, "ran")
	script := "#!/bin/sh\n: > '" + marker + "'\necho\n"
	if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return marker
}

func moduleDir(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	if err := os.WriteFile(filepath.Join(d, "go.mod"), []byte("module example.com/m\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return d
}

// F2: GOTOOLCHAIN is vouched for (goEnvKnown). Its value names the file the go
// command execs (cmd/go/internal/toolchain: a PATH binary of that name before
// any download), the same choice the PATH refusal of readCommand exists for.
func TestRev62OpusGotoolchainChoosesAWrapper(t *testing.T) {
	marker := wrapperOnPath(t, "go1.99.9")
	why := buildRefusal([]string{"env", "GOTOOLCHAIN=go1.99.9", "go", "test", "./..."}, moduleDir(t))
	// INVERTED by the fix (the only edit to this file, with the same one in F3;
	// the reviewer's text is in commit bc2ce0d): as written, the test passed
	// BECAUSE of the defect, requiring no refusal and a wrapper that ran. It now
	// requires the refusal, and that the wrapper never ran.
	if !strings.Contains(why, "go1.99.9 is on the PATH") {
		t.Fatalf("not refused for the PATH file: %q", why)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("the wrapper ran")
	}
}

// F3: isProgram accepts the bare word go.exe on every OS. Off Windows the PATH
// finds a file literally named go.exe, which is not the go the tool vouches for.
func TestRev62OpusGoExeIsAWrapperOffWindows(t *testing.T) {
	marker := wrapperOnPath(t, "go.exe")
	why := buildRefusal([]string{"go.exe", "test", "./..."}, moduleDir(t))
	// INVERTED by the fix, as in F2.
	if !strings.Contains(why, "the command is not") {
		t.Fatalf("not refused as a wrapper: %q", why)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("the wrapper ran")
	}
}
