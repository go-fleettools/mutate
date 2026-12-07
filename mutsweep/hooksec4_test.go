package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"mvdan.cc/sh/v3/syntax"
)

// The fixes for the security review of b4f1ebf, each guard asserted on both
// sides: a directory change is believed once the file system confirms it, a git
// command leaves HEAD alone only when it is a known reader, a path is read as
// git names it, and a push is judged only when what it sends is HEAD.

// s4words is every word of a one-command line, the command included.
func s4words(t *testing.T, line string) []*syntax.Word {
	t.Helper()
	f, err := syntax.NewParser().Parse(strings.NewReader(line+"\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	return f.Stmts[0].Cmd.(*syntax.CallExpr).Args
}

// s4clean is a push repository and a clone of it with main checked out and
// nothing to send: a push from the clone is judged and passes.
func s4clean(t *testing.T) (work, clean string) {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work = newPushRepo(t)
	root, err := filepath.EvalSymlinks(filepath.Dir(work))
	if err != nil {
		t.Fatal(err)
	}
	work, clean = filepath.Join(root, "work"), filepath.Join(root, "clean")
	gitIn(t, root, "clone", "-q", filepath.Join(root, "origin.git"), clean)
	return work, clean
}

func TestPushFormReadsOnlyThePushOfOneRef(t *testing.T) {
	type form struct{ ref, why string }
	cases := map[string]form{
		"gitpush":                       {},
		"gitpush origin":                {},
		"gitpush origin x":              {ref: "x"},
		"gitpush -u origin x":           {ref: "x"},
		"gitpush origin -u x":           {ref: "x"},
		"gitpush origin HEAD":           {ref: "HEAD"},
		"gitpush origin x:y":            {ref: "x:y"}, // no branch has that name: refused where the ref is compared
		"gitpush --tags":                {why: "the option --tags"},
		"gitpush origin --delete x":     {why: "the option --delete"},
		"gitpush --force-with-lease=x":  {why: "the option --force-with-lease=x"},
		"gitpush -uf origin x":          {why: "the option -uf"},
		"gitpush origin a b":            {why: "more than one ref"},
		"gitpush origin $x":             {why: "an argument that is not plain text"},
		"gitpush -$x origin":            {why: "an argument that is not plain text"},
		"gitpush origin x --mirror":     {why: "the option --mirror"},
		"gitpush origin a b --no-such":  {why: "the option --no-such"},
		"gitpush --push-option o":       {why: "the option --push-option"},
		"gitpush --repo origin":         {why: "the option --repo"},
		"gitpush -o ci.skip origin":     {why: "the option -o"},
		"gitpush origin refs/tags/v1 x": {why: "more than one ref"},
	}
	for f := range pushFlags {
		cases["gitpush "+f+" origin x"] = form{ref: "x"}
	}
	if len(pushFlags) != 12 {
		t.Errorf("%d push options are read, the test knows 12: %v", len(pushFlags), pushFlags)
	}
	for line, want := range cases {
		ref, why := pushForm(s4words(t, line)[1:])
		if (form{ref, why}) != want {
			t.Errorf("pushForm(%q) = %q, %q, want %q, %q", line, ref, why, want.ref, want.why)
		}
	}
}

func TestARefIsReadOnlyWhenItIsHeadOrTheBranchCheckedOut(t *testing.T) {
	work, _ := s4clean(t)
	for ref, read := range map[string]bool{"": true, "HEAD": true, "feature": true, "main": false, "featur": false, "refs/heads/feature": false} {
		if got := refUnread(work, ref); (got == "") != read {
			t.Errorf("on feature, refUnread(%q) = %q, read want %v", ref, got, read)
		}
	}
	if got := refUnread(work, "main"); got != "the ref main, which is not the branch checked out" {
		t.Errorf("the reason is %q", got)
	}
	gitIn(t, work, "checkout", "-q", "--detach")
	for ref, read := range map[string]bool{"": true, "HEAD": true, "feature": false} {
		if got := refUnread(work, ref); (got == "") != read {
			t.Errorf("detached, refUnread(%q) = %q, read want %v", ref, got, read)
		}
	}
}

// The fleet's everyday forms pass when there is nothing unswept to send, and a
// push of anything but HEAD is refused as unread, never judged by HEAD.
func TestThePushOfHeadIsJudgedAndAnyOtherIsRefused(t *testing.T) {
	work, clean := s4clean(t)
	for _, cmd := range []string{
		"gitpush",
		"gitpush origin",
		"gitpush origin main",
		"gitpush -u origin main",
		"gitpush --set-upstream origin main",
		"gitpush origin HEAD",
		"gitpush -u origin HEAD",
	} {
		if code, _, why := hookOn(t, clean, cmd); code != 0 {
			t.Errorf("%q with nothing unswept: exit %d, want 0\n%s", cmd, code, why)
		}
	}
	for cmd, want := range map[string]string{
		"gitpush origin feature":        "the ref feature, which is not the branch checked out",
		"gitpush -u origin feature":     "the ref feature, which is not the branch checked out",
		"gitpush origin main:feature":   "the ref main:feature",
		"gitpush --tags origin":         "the option --tags",
		"gitpush origin --delete main":  "the option --delete",
		"gitpush origin main feature":   "more than one ref",
		"gitpush origin $B":             "an argument that is not plain text",
		"gitpush -C . origin feature":   "the ref feature",
		"gitpush --dir=. --tags origin": "the option --tags",
	} {
		code, _, why := hookOn(t, clean, cmd)
		if code != 2 || !strings.Contains(why, want) || !strings.Contains(why, "the gate judges HEAD") {
			t.Errorf("%q: exit %d, want refused with %q\n%s", cmd, code, want, why)
		}
	}
	// the branch is read where the push runs: feature is the one checked out in work
	if code, _, why := hookOn(t, work, "gitpush origin main"); code != 2 || !strings.Contains(why, "the ref main") {
		t.Errorf("a push of main from feature: exit %d, want refused as unread\n%s", code, why)
	}
	if code, _, why := hookOn(t, work, "gitpush -u origin feature"); code != 2 || strings.Contains(why, "the gate judges HEAD") || !strings.Contains(why, "g.go:10") {
		t.Errorf("the branch checked out, unswept: exit %d, want judged and refused on g.go:10\n%s", code, why)
	}
	// the waiver passes an unread form, and says so
	code, msg, why := hookOn(t, clean, skipEnv+"=1 gitpush --tags origin")
	if all := msg + why; code != 0 || !strings.Contains(all, "NOT JUDGED, WAIVED by "+skipEnv+"=1: gitpush with the option --tags") {
		t.Errorf("a waived unread form: exit %d, want 0 and said\n%s", code, all)
	}
}

func TestGitLeavesHeadOnlyWhenItIsAKnownReader(t *testing.T) {
	const any = "*"
	for line, want := range map[string]string{
		"git":                                     "",
		"git status":                              "",
		"git log -1":                              "",
		"git add -A":                              "",
		"git -C d status":                         "",
		"git -C a -C b diff":                      "",
		"git -C d":                                "",
		"git -C":                                  "git -C",
		"git fetch":                               "",
		"git fetch origin main":                   "",
		"git fetch -q -v -p -t --all origin":      "",
		"git fetch --quiet --verbose --prune":     "",
		"git fetch --tags":                        "",
		"git fetch -u . a:b":                      "git fetch",
		"git fetch -qu . a:b":                     "git fetch",
		"git fetch --update-head-ok . a:b":        "git fetch",
		"git fetch --upd . a:b":                   "git fetch",
		"git fetch $x":                            "git fetch",
		"git -C d fetch -u . a:b":                 "git fetch",
		"git commit -m x":                         "git commit",
		"git update-ref refs/heads/main HEAD~1":   "git update-ref",
		"git stash":                               "git stash",
		"git branch -f main HEAD~1":               "git branch",
		"git --no-pager log":                      "git --no-pager",
		"git --git-dir x status":                  "git --git-dir",
		"git -c alias.k=commit k":                 any,
		"git $x":                                  any,
		"git -C d $x":                             any,
		"git -C d -C":                             any,
		"git symbolic-ref HEAD refs/heads/x":      any,
		"git -C d symbolic-ref HEAD refs/heads/x": any,
	} {
		got := gitMoves(s4words(t, line))
		if got != want && !(want == any && got != "") {
			t.Errorf("gitMoves(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestAHeadMoveInFrontOfAPushIsKeptWhateverFollows(t *testing.T) {
	dir := t.TempDir()
	for line, want := range map[string]string{
		"git status; gitpush":                               "",
		"git fetch -q origin; gitpush":                      "",
		"git update-ref refs/heads/main HEAD~1 && gitpush":  "git update-ref",
		"git commit -m x; git stash; gitpush":               "git commit",
		"git stash; git status; gitpush":                    "git stash", // a reader after it does not clear it
		"git fetch -u . a:b; git log; gitpush":              "git fetch",
		"gitpush; git stash":                                "",
		"(git stash); gitpush":                              "git stash",
		"git status; { git stash; }; git status && gitpush": "git stash",
	} {
		p, u := scanCommand(line, dir)
		if len(u) != 0 || len(p) != 1 || p[0].moved != want {
			t.Errorf("%q: pushes %+v, unread %q, want moved %q", line, p, u, want)
		}
	}
	// a move made by a command that runs another is kept too
	for _, line := range []string{"sh -c 'git stash'; gitpush", "env -S 'git stash' ; gitpush", "eval 'git stash'; gitpush"} {
		p, u := scanCommand(line, dir)
		if len(u) == 0 && (len(p) != 1 || p[0].moved == "") {
			t.Errorf("%q: read, and the move inside is lost: %+v", line, p)
		}
	}
}

func TestADirectoryChangeIsProvenByTheFileSystem(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.ToSlash(dir)
	for _, d := range []string{"sub", "other/deep"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cases := map[hop]bool{
		{dir + "/sub", dir + "/sub"}:                true,
		{dir + "/sub/../other", dir + "/other"}:     true,
		{dir + "/sub/", dir + "/sub"}:               true,
		{dir + "/nope/..", dir}:                     false, // the shell's cd fails: no such directory on the way
		{dir + "/nope", dir + "/nope"}:              false,
		{dir + "/sub", dir + "/other"}:              false, // not where the walk went
		{dir + "/sub", dir + "/nope"}:               false,
		{dir + "/file/..", dir}:                     false,
		{"", ""}:                                    false,
		{dir + "/sub/../nope/../sub", dir + "/sub"}: false,
	}
	if err := os.Symlink(filepath.Join(dir, "other", "deep"), filepath.Join(dir, "link")); err == nil {
		cases[hop{dir + "/link/..", dir}] = false // the system lands in other/, beside the link's target
		cases[hop{dir + "/link/..", dir + "/other"}] = true
		cases[hop{dir + "/link", dir + "/other/deep"}] = true
	}
	for h, want := range cases {
		if got := proven(h); got != want {
			t.Errorf("proven(%q -> %q) = %v, want %v", h.raw, h.to, got, want)
		}
	}
	// On a system that cleans a path as text before it looks, only the walk
	// along the prefixes sees that nope/ is missing.
	defer func(f func(string) (os.FileInfo, error)) { statDir = f }(statDir)
	statDir = func(p string) (os.FileInfo, error) { return os.Stat(filepath.Clean(p)) }
	if proven(hop{dir + "/nope/..", dir}) {
		t.Error("a cd through a missing directory is proven where the path is cleaned before the look")
	}
	if !proven(hop{dir + "/sub/../other", dir + "/other"}) {
		t.Error("a cd that exists is not proven where the path is cleaned before the look")
	}

	if got := unproven(nil); got != "" {
		t.Errorf("unproven(nil) = %q", got)
	}
	ok, bad, worse := hop{dir + "/sub", dir + "/sub"}, hop{dir + "/nope", dir + "/nope"}, hop{dir + "/gone", dir + "/gone"}
	if got := unproven([]hop{ok, ok}); got != "" {
		t.Errorf("two proven hops: %q", got)
	}
	if got := unproven([]hop{ok, bad, worse}); got != bad.raw {
		t.Errorf("unproven = %q, want the first one, %q", got, bad.raw)
	}
}

func TestTheWalkRecordsEachDirectoryChangeAsWritten(t *testing.T) {
	if got := rawDir("", "sub"); got != "sub" {
		t.Errorf(`rawDir("", "sub") = %q`, got)
	}
	if got := resolveDir("", "sub"); got != "sub" {
		t.Errorf(`resolveDir("", "sub") = %q`, got)
	}
	if got := rawDir("/a", "b/../c"); got != "/a/b/../c" {
		t.Errorf("rawDir keeps the path as written: %q", got)
	}
	if got := resolveDir("/a", "b/../c"); got != filepath.Clean("/a/c") {
		t.Errorf("resolveDir cleans it: %q", got)
	}
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	for line, want := range map[string][]hop{
		"ls":                     nil,
		"cd sub":                 {{dir + "/sub", sub}},
		"cd sub/../sub":          {{dir + "/sub/../sub", sub}},
		"cd sub; cd ..":          {{dir + "/sub", sub}, {sub + "/..", dir}},
		"eval 'cd sub'":          {{dir + "/sub", sub}},
		"cd sub; (cd /x; ls)":    {{dir + "/sub", sub}},
		"cd -P sub":              nil,
		"pushd sub":              {{dir + "/sub", sub}},
		"cd sub; cd " + dir:      {{dir + "/sub", sub}, {dir, dir}},
		"cd sub; { cd ..; ls; }": {{dir + "/sub", sub}, {sub + "/..", dir}},
	} {
		_, c := r4walk(t, line, dir)
		if !reflect.DeepEqual(c.hops, want) {
			t.Errorf("%q: hops %q, want %q", line, c.hops, want)
		}
	}
	if _, c := r4walk(t, "eval 'cd sub'", dir); c.dir != sub || c.unknown {
		t.Errorf("eval 'cd sub' left the walk in %q (unknown %v)", c.dir, c.unknown)
	}

	// the bound: maxHops changes are followed, one more is not
	_, c := r4walk(t, strings.Repeat("cd .; ", maxHops), dir)
	if c.unknown || len(c.hops) != maxHops {
		t.Errorf("%d directory changes: unknown %v, %d hops", maxHops, c.unknown, len(c.hops))
	}
	_, c = r4walk(t, strings.Repeat("cd .; ", maxHops+1), dir)
	if !c.unknown || len(c.hops) != maxHops {
		t.Errorf("%d directory changes: unknown %v, %d hops", maxHops+1, c.unknown, len(c.hops))
	}
}

func TestAPushCarriesItsOwnRoute(t *testing.T) {
	dir := t.TempDir()
	last := func(p push) string {
		if len(p.route.hops) == 0 {
			return ""
		}
		return p.route.hops[len(p.route.hops)-1].raw
	}
	// a scope's directory changes do not write into the hops of another push
	p, u := scanCommand("cd x; cd y; cd z; (cd a && gitpush); cd b; gitpush", dir)
	if len(u) != 0 || len(p) != 2 {
		t.Fatalf("pushes %+v, unread %q", p, u)
	}
	if a, b := last(p[0]), last(p[1]); !strings.HasSuffix(a, "/x/y/z/a") || !strings.HasSuffix(b, "/x/y/z/b") || len(p[0].route.hops) != 4 || len(p[1].route.hops) != 4 {
		t.Errorf("the two pushes end in %q and %q", a, b)
	}
	// -C is a directory change of the push alone
	p, u = scanCommand("cd sub && gitpush -C ../o/../other -u origin x; gitpush origin y", dir)
	if len(u) != 0 || len(p) != 2 {
		t.Fatalf("pushes %+v, unread %q", p, u)
	}
	sub := filepath.Join(dir, "sub")
	want := []hop{{dir + "/sub", sub}, {sub + "/../o/../other", filepath.Join(dir, "other")}}
	if !reflect.DeepEqual(p[0].route.hops, want) || p[0].route.ref != "x" || p[0].route.args != "" || !p[0].viaC {
		t.Errorf("the -C push: %+v, route %+v, want hops %q", p[0], *p[0].route, want)
	}
	if !reflect.DeepEqual(p[1].route.hops, want[:1]) || p[1].route.ref != "y" || p[1].viaC {
		t.Errorf("the push after it: %+v, route %+v", p[1], *p[1].route)
	}
	for line, want := range map[string]route{
		"gitpush":                              {},
		"gitpush --dir=d origin y":             {hops: []hop{{dir + "/d", filepath.Join(dir, "d")}}, ref: "y"},
		"gitpush -C a --dir b":                 {hops: []hop{{dir + "/a/b", filepath.Join(dir, "a", "b")}}},
		"gitpush --tags":                       {args: "the option --tags"},
		"gitpush -C d --tags":                  {hops: []hop{{dir + "/d", filepath.Join(dir, "d")}}, args: "the option --tags"},
		"brief -n 4 -- gitpush -u origin HEAD": {ref: "HEAD"},
	} {
		p, u := scanCommand(line, dir)
		if len(u) != 0 || len(p) != 1 || !reflect.DeepEqual(*p[0].route, want) {
			t.Errorf("%q: pushes %+v, unread %q, want route %+v", line, p, u, want)
			if len(p) == 1 {
				t.Logf("route %+v", *p[0].route)
			}
		}
	}
}

// End to end: a push is judged where the text points only when the shell gets
// there too.
func TestAPushAfterAnUnconfirmedDirectoryChangeIsRefused(t *testing.T) {
	work, clean := s4clean(t)
	const refusal = "that the file system does not confirm"
	for _, cmd := range []string{"cd ../clean && gitpush", "cd ../work/../clean; gitpush origin main", "gitpush -C ../clean", "cd .. && gitpush -C clean"} {
		if code, _, why := hookOn(t, work, cmd); code != 0 {
			t.Errorf("%q into the clean clone: exit %d, want 0\n%s", cmd, code, why)
		}
	}
	for _, cmd := range []string{
		"cd ../nope/../clean; gitpush",       // the cd fails, the shell stays in the unswept tree
		"cd ../nope/../clean || gitpush",     // and here the push runs only when it failed
		"gitpush -C ../nope/../clean",        // git -C fails likewise
		"cd ../clean/nope/.. ; gitpush -C .", // the first of two
	} {
		code, _, why := hookOn(t, work, cmd)
		if code != 2 || !strings.Contains(why, refusal) || !strings.Contains(why, "nope") {
			t.Errorf("%q: exit %d, want refused as unconfirmed\n%s", cmd, code, why)
		}
	}
	// a link: the text says the parent of the link, the system the parent of its target
	if err := os.MkdirAll(filepath.Join(work, "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(work, "deep"), filepath.Join(clean, "l")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if code, _, why := hookOn(t, clean, "cd l/.. && gitpush"); code != 2 || !strings.Contains(why, refusal) {
		t.Errorf("a cd through a link into the unswept tree: exit %d, want refused\n%s", code, why)
	}
	if code, _, why := hookOn(t, work, "cd ../clean/l/.. && gitpush"); code != 2 || !strings.Contains(why, refusal) {
		t.Errorf("the same link from the other side: exit %d, want refused\n%s", code, why)
	}
	// a cd that may not have run leaves the walk where it cannot be wrong
	if _, c := r4walk(t, "cd deep && cd ..", work); !c.unknown && c.dir != work {
		t.Errorf("after `cd deep && cd ..` the walk is in %q, known", c.dir)
	}
}

func TestTheFileListIsReadAsGitNamesIt(t *testing.T) {
	got := judgedFiles([]byte("a.go\x00p\"k/b.go\x00 c.go\x00t\tab/d.go\x00a_test.go\x00vendor/x.go\x00é.go\x00"))
	want := []string{"a.go", "p\"k/b.go", " c.go", "t\tab/d.go", "é.go"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("judgedFiles = %q, want %q", got, want)
	}
	if got := judgedFiles(nil); got != nil {
		t.Errorf("judgedFiles(nil) = %q", got)
	}
}
