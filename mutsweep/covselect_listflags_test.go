package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// `go list -m` must resolve modules as the tests do: it takes the command's
// -mod and -tags, in both spellings, and nothing else.
func TestListFlagsAreTheOnesThatDecideTheModules(t *testing.T) {
	for _, tt := range []struct {
		cmd  []string
		want []string
	}{
		{[]string{"go", "test", "./..."}, []string{}},
		{[]string{"go", "test", "-mod=vendor", "-tags", "a,b", "./..."}, []string{"-mod=vendor", "-tags", "a,b"}},
		{[]string{"go", "test", "-count", "1", "-mod", "mod", "-v", "./..."}, []string{"-mod", "mod"}},
		{[]string{"go", "test", "-count", "-mod", "-tags=x", "./..."}, []string{"-tags=x"}}, // -mod is the VALUE of -count
		{[]string{"go", "test", "-count=1", "-v", "./..."}, []string{}},
	} {
		g, why := parseGoTest(tt.cmd)
		if why != "" {
			t.Fatalf("%v: %s", tt.cmd, why)
		}
		if got := g.listFlags(); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%v: %v, want %v", tt.cmd, got, tt.want)
		}
	}
	// A trailing flag with no word after it is not indexed past the end.
	if got := (testCmd{flags: []string{"-mod"}}).listFlags(); !reflect.DeepEqual(got, []string{"-mod"}) {
		t.Errorf("a lone -mod: %v", got)
	}
}

// The module listing is asked with those flags.
func TestCollectCoverageListsModulesWithTheCommandsFlags(t *testing.T) {
	dir := t.TempDir()
	f := &tool{mod: modJSON(dir), list: "TestA\n",
		profile: map[string]string{"TestA": "mode: set\nx/x.go:3.1,5.2 1 1\n"}}
	f.install(t)
	collectCoverage(config{dir: dir, timeout: time.Minute}, []string{"go", "test", "-mod=vendor", "-tags", "a", "./..."}, nil, &discard{})
	for _, a := range f.asked {
		if a[1] == "list" && containsArg(a, "-m") {
			if !reflect.DeepEqual(a, []string{"go", "list", "-mod=vendor", "-tags", "a", "-m", "-json"}) {
				t.Errorf("go list -m was asked %v", a)
			}
			return
		}
	}
	t.Error("go list -m was never asked")
}

// GOFLAGS -run narrows the tests the selection may name to the ones it selects.
func TestGOFLAGSRunNarrowsTheCollectedTests(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f := &tool{mod: modJSON(dir), list: "TestA\nTestB\n", goflags: "-count=1 -run=^TestB$",
		profile: map[string]string{"TestB": "mode: set\nx/x.go:3.1,5.2 1 1\n"}}
	f.install(t)
	sel, why := collectCoverage(config{dir: dir, timeout: time.Minute}, []string{"go", "test", "./..."},
		[]guard{{dir: dir, file: "x.go", line: 4}}, &discard{})
	if sel == nil {
		t.Fatalf("unavailable: %s", why)
	}
	if _, ts := sel.pick(guard{dir: dir, file: "x.go", line: 4}); !reflect.DeepEqual(ts, []string{"TestB"}) {
		t.Errorf("tests %v, want only TestB", ts)
	}
}

func TestGOFLAGSRun(t *testing.T) {
	for _, tt := range []struct {
		env, match, nomatch, why string
	}{
		{"", "", "", ""},
		{"-mod=mod -count=1", "", "", ""},
		{"-run=^TestA$", "TestA", "TestB", ""},
		{"-run=A -run=B", "TestB", "TestA", ""}, // the last wins
		{"-run ^TestA$", "TestA", "TestB", ""},
		{"-run=^Test[/]A$", "Test/A", "TestB", ""}, // a / in a class is no subtest
		{"-run=^(a/b)$", "a/b", "TestB", ""},       // nor one in a group
		{`-run=^Test\/A$`, "Test/A", "TestB", ""},  // nor an escaped one
		{"-run=^TestA$/x", "", "", "selects subtests"},
		{"-run=(", "", "", "not a regular expression"},
		{"-run", "", "", "has no value"},
		{`-run="^A$"`, "", "", "quoted"},
		{"-tags=run", "", "", ""},
		{"-test.run=^TestA$", "TestA", "TestB", ""},
		{"-test.run ^TestA$", "TestA", "TestB", ""},
		{"-run=A -test.run=B", "TestB", "TestA", ""}, // either spelling, the last wins
		{"-test.run=A -run=B", "TestB", "TestA", ""},
		{"-test.run=^TestA$/x", "", "", "selects subtests"},
		{"-test.run", "", "", "has no value"},
		{"-test.skip=A -test.count=1", "", "", ""}, // other test flags select nothing here
		{"-xtest.run=A", "", "", ""},
	} {
		re, why := goflagsRun(tt.env)
		if tt.why != "" {
			if re != nil || !strings.Contains(why, tt.why) {
				t.Errorf("%q: %v %q, want a refusal with %q", tt.env, re, why, tt.why)
			}
			continue
		}
		if why != "" {
			t.Errorf("%q: refused: %s", tt.env, why)
			continue
		}
		if tt.match == "" {
			if re != nil {
				t.Errorf("%q: selects %v, want nothing", tt.env, re)
			}
			continue
		}
		if re == nil || !re.MatchString(tt.match) || re.MatchString(tt.nomatch) {
			t.Errorf("%q: %v must match %q and not %q", tt.env, re, tt.match, tt.nomatch)
		}
	}
}

// A trailing -run must be refused, never read past the end of the words: the
// check recovers, so a lost bound is an assertion and not a panic.
func TestGOFLAGSRunWithoutValueDoesNotIndexPastTheEnd(t *testing.T) {
	for _, env := range []string{"-run", "-test.run", "-count=1 -run"} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("%q: goflagsRun panicked: %v", env, r)
				}
			}()
			if re, why := goflagsRun(env); re != nil || !strings.Contains(why, "has no value") {
				t.Errorf("%q: %v %q, want a refusal with \"has no value\"", env, re, why)
			}
		}()
	}
}

// discard is an io.Writer that keeps nothing.
type discard struct{}

func (*discard) Write(b []byte) (int, error) { return len(b), nil }
