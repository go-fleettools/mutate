package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Round 4: a wrapper is TRANSPARENT (what it runs is judged in turn), `time cd`
// is a cd, a plain push carries the same unknown directory as a floor push, and
// an operator inside quotes does not cut the line.
func TestTheFloorRefusesWhatARunnerWrapperHides(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	parent := filepath.Dir(work)
	name := filepath.Base(work)
	lines := []string{
		"brief -n 60 -- find " + name + " -maxdepth 1 -name .git -execdir gitpush origin x \\;",
		"timeout 60 make --directory=" + name + " gitpush origin x",
		"nice -n 5 brief -- find " + name + " -execdir gitpush origin x \\;",
		"time brief -- xargs gitpush origin x",
	}
	for _, line := range lines {
		for _, cwd := range []string{parent, work} {
			code, _, why := hookOn(t, cwd, line)
			if code != 2 || !strings.Contains(why, "cannot follow") {
				t.Errorf("%q from %s: exit %d, want a refusal naming a directory the hook cannot follow\n%s", line, cwd, code, why)
			}
		}
	}
}

func TestTimeCdIsACd(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	parent := filepath.Dir(work)
	name := filepath.Base(work)
	clean := t.TempDir()
	for _, line := range []string{
		"time cd " + name + " && brief -n 60 -- gitpush origin x",
		"time cd " + name + "; brief -n 60 -- gitpush origin x",
		"time -p cd " + name + " && brief -- gitpush origin x",
	} {
		code, _, why := hookOn(t, parent, line)
		if code != 2 || !strings.Contains(why, "refusal removed") {
			t.Errorf("%q from the parent: exit %d, want the removed refusal of %s\n%s", line, code, name, why)
		}
	}
	// Out of a repository into one, and the other way round: the cd is followed.
	if code, _, why := hookOn(t, work, "time cd "+clean+" && brief -- gitpush origin x"); code != 0 {
		t.Errorf("time cd out of the repository: exit %d\n%s", code, why)
	}
	// A wrapper that is NOT the shell's own keyword runs `cd` in a child: not modelled.
	for _, line := range []string{"brief -- cd " + name + " && brief -- gitpush origin x", "nice cd " + name + " && brief -- gitpush origin x"} {
		code, _, why := hookOn(t, parent, line)
		if code != 2 || !strings.Contains(why, "cannot follow") {
			t.Errorf("%q: exit %d, want a refusal naming a directory the hook cannot follow\n%s", line, code, why)
		}
	}
}

func TestAPlainPushAfterAnUnfollowableDirectoryIsRefused(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	parent := filepath.Dir(work)
	name := filepath.Base(work)
	clean := t.TempDir()
	lines := []string{
		"(cd " + name + " && gitpush origin x)",
		"pushd " + name + " && gitpush origin x",
		"brief -- sh -c 'cd " + name + " && gitpush origin x'",
		"sh -c \"cd " + name + "; gitpush origin x\"",
		"GIT_DIR=" + name + "/.git gitpush origin x",
	}
	for _, cwd := range []string{clean, parent} {
		for _, line := range lines {
			code, _, why := hookOn(t, cwd, line)
			if code != 2 || !strings.Contains(why, "cannot follow") {
				t.Errorf("%q from %s: exit %d, want a refusal naming a directory the hook cannot follow\n%s", line, cwd, code, why)
			}
		}
	}
	// What the reader does follow is still judged where it runs.
	if code, _, why := hookOn(t, parent, "cd "+name+" && gitpush origin x"); code != 2 || !strings.Contains(why, "refusal removed") {
		t.Errorf("a followed cd, plain push: exit %d\n%s", code, why)
	}
	// A segment that only SELECTS a directory for its own program leaves the shell where it was.
	if code, _, why := hookOn(t, work, "git -C "+clean+" status && gitpush origin x"); code != 2 || !strings.Contains(why, "refusal removed") {
		t.Errorf("git -C in an earlier segment, then a plain push in the repository: exit %d\n%s", code, why)
	}
}

// Each way a `cd` is lost, and the one way it is not (a directory that is not
// there yet), is told apart by the message: a lost place is "cannot follow", a
// missing one is judged there and git says so.
func TestEachWayACdIsLostOrMissing(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	parent := filepath.Dir(work)
	name := filepath.Base(work)
	for _, line := range []string{
		"FOO=1 cd " + name + " && gitpush origin x",
		"cd " + name + " extra && gitpush origin x",
		"cd && gitpush origin x",
		"cd $W && gitpush origin x",
		"FOO=1 cd " + name + " && brief -- gitpush origin x",
		"cd " + name + " extra && brief -- gitpush origin x",
		"brief --gitpush origin x",
		"time --gitpush origin x",
	} {
		code, _, why := hookOn(t, parent, line)
		if code != 2 || !strings.Contains(why, "cannot follow") {
			t.Errorf("%q: exit %d, want a refusal naming a directory the hook cannot follow\n%s", line, code, why)
		}
	}
	// Not there yet: a floor push is not judged anywhere, a plain push is judged there and git says so.
	code, _, why := hookOn(t, parent, "cd missing && brief -- gitpush origin x")
	if code != 2 || !strings.Contains(why, "cannot follow") {
		t.Errorf("floor push in a directory that is not there: exit %d\n%s", code, why)
	}
	code, _, why = hookOn(t, parent, "cd missing && gitpush origin x")
	if code != 2 || strings.Contains(why, "cannot follow") {
		t.Errorf("plain push in a directory that is not there: exit %d, want git's own error\n%s", code, why)
	}
	for _, seg := range []string{"brief --gitpush origin", "time", "nice -n 5"} {
		if modelled(seg, strings.Fields(seg)) {
			t.Errorf("%q has no program behind its wrapper: modelled", seg)
		}
	}
}

func TestSplitSegmentsKeepsQuotedOperators(t *testing.T) {
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"a && b; c | d || e\nf", []string{"a ", " b", " c ", " d ", " e", "f"}},
		{"sh -c 'cd W && gitpush o x'", []string{"sh -c 'cd W && gitpush o x'"}},
		{`sh -c "cd W; gitpush o x" && ls`, []string{`sh -c "cd W; gitpush o x" `, " ls"}},
		{`echo "a \" ; b" ; ls`, []string{`echo "a \" ; b" `, " ls"}},
		{`echo a\;b`, []string{`echo a\;b`}},
		{`echo 'a\' ; ls`, []string{`echo 'a\' `, " ls"}},
		{"sh -c 'cd W && gitpush", []string{"sh -c 'cd W && gitpush"}},
		{"a & b", []string{"a ", " b"}},
	} {
		got := splitSegments(tc.line)
		if strings.Join(got, "\x00") != strings.Join(tc.want, "\x00") || len(got) != len(tc.want) {
			t.Errorf("%q: got %q, want %q", tc.line, got, tc.want)
		}
	}
}

func TestUnwrapIsTransparent(t *testing.T) {
	for _, tc := range []struct {
		in       string
		want     string
		onlyTime bool
	}{
		{"brief -n 60 -- gitpush o x", "gitpush o x", false},
		{"time cd W", "cd W", true},
		{"time -p cd W", "cd W", true},
		{"nice -n 5 timeout 60 make", "make", false},
		{"timeout -k 5 60 find r", "find r", false},
		{"cd W", "cd W", true},
		{"brief", "", false},
		{"brief -C W gitpush", "W gitpush", false},
	} {
		eff, onlyTime := unwrap(strings.Fields(tc.in))
		if strings.Join(eff, " ") != tc.want || onlyTime != tc.onlyTime {
			t.Errorf("%q: got %q %v, want %q %v", tc.in, eff, onlyTime, tc.want, tc.onlyTime)
		}
	}
}

func TestTheFloorMessageNamesTheDirectoryItJudged(t *testing.T) {
	work := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	parent := filepath.Dir(work)
	_, _, why := hookOn(t, parent, "cd "+filepath.Base(work)+" && brief -- gitpush origin x")
	if !strings.Contains(why, "judged as a push, in "+work+".") || strings.Contains(why, "in "+parent+".") {
		t.Errorf("the floor message names the cwd, not the directory it judged:\n%s", why)
	}
}

// A line made only of runner wrappers leaves no program to model: it must be
// refused by value, never by an index panic.
func TestModelledAnswersFalseWhenOnlyWrappersRemain(t *testing.T) {
	for _, line := range []string{"time", "brief --", "nice -n 5", "timeout 60"} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("modelled(%q) panicked: %v", line, r)
				}
			}()
			if modelled(line, strings.Fields(line)) {
				t.Errorf("modelled(%q) = true, want false", line)
			}
		}()
	}
}

// `--` ends a wrapper's options: what follows it is the program, even when it
// looks like an option or a number.
func TestUnwrapStopsAtTheOptionTerminator(t *testing.T) {
	for _, c := range []struct {
		line     string
		want     string
		onlyTime bool
	}{
		{"brief -- -x gitpush", "-x gitpush", false},
		{"timeout -- 60 gitpush", "60 gitpush", false},
		{"time -- 5 cd W", "5 cd W", true},
		{"time cd W", "cd W", true},
		{"brief cd W", "cd W", false},
		{"time brief cd W", "cd W", false},
	} {
		eff, onlyTime := unwrap(strings.Fields(c.line))
		if got := strings.Join(eff, " "); got != c.want || onlyTime != c.onlyTime {
			t.Errorf("unwrap(%q) = %q, onlyTime %v; want %q, %v", c.line, got, onlyTime, c.want, c.onlyTime)
		}
	}
}
