package main

import (
	"strings"
	"testing"
)

// Adversarial review of the first wrapper fix (835eb19, found by a peer session):
// every way a Bash command line can run gitpush without gitpush being its first
// word. Each must be SEEN as a push, or REFUSED as unreadable -- never allowed.
func TestPushesInSeesEveryWayToRunAGitpush(t *testing.T) {
	for _, cmd := range []string{
		"sudo gitpush origin x",
		"sudo -u bob gitpush origin x",
		"doas gitpush origin x",
		"xargs gitpush",
		"echo x | xargs -n 1 gitpush origin",
		"stdbuf -oL gitpush origin x",
		"stdbuf -o L gitpush origin x",
		"setsid gitpush origin x",
		"ionice -c 3 gitpush origin x",
		"caffeinate -t 5 gitpush origin x",
		"builtin exec gitpush origin x",
		"env -u FOO gitpush origin x",
		"env -C /r gitpush origin x",
		"time -p gitpush origin x",
		"exec -a g gitpush origin x",
		"command -p gitpush origin x",
		"false || gitpush origin x",
		"true && gitpush origin x",
		"true; gitpush origin x",
		"sleep 1 & gitpush origin x",
		"true\ngitpush origin x",
		"true |& gitpush origin x",
		"echo $(gitpush origin x)",
		`echo "$(gitpush origin x)"`,
		"echo `gitpush origin x`",
		"echo \"`gitpush origin x`\"",
		"cat <(gitpush origin x)",
		"tee >(gitpush origin x)",
		"x=$(gitpush origin x)",
		"echo $(echo $(gitpush origin x))",
		`"gitpush" origin x`,
		`'gitpush' origin x`,
		`\gitpush origin x`,
		`git""push origin x`,
		`"$HOME/.local/bin/gitpush" origin x`,
		"~/.local/bin/gitpush origin x",
		"$HOME/.local/bin/gitpush origin x",
		"/Users/me/.local/bin/gitpush origin x",
		"sh -c 'gitpush origin x'",
		"zsh -c 'gitpush origin x'",
		"/bin/bash -c 'gitpush origin x'",
		"bash -lc 'gitpush origin x'",
		"bash --norc -c 'gitpush origin x'",
		"bash -o pipefail -c 'gitpush origin x'",
		"bash -c \"true; gitpush origin x\"",
		"bash -c 'bash -c \"gitpush origin x\"'",
		"sudo bash -c 'gitpush origin x'",
		"xargs sh -c 'gitpush origin x'",
		"eval gitpush origin x",
		`eval "gitpush origin x"`,
		"brief \\\n  -n 5 -- gitpush origin x",
		"gitpush \\\n origin x",
		"gitpush origin x 2>&1",
		"gitpush origin x &",
		"2>&1 gitpush origin x",
		">/dev/null gitpush origin x",
		"> /dev/null gitpush origin x",
		"</dev/null gitpush origin x",
		"gitpush origin x # done",
		"case $b in x) gitpush origin x ;; esac",
		"f() { gitpush origin x; }; f",
		"while true; do gitpush origin x; done",
		"until gitpush origin x; do sleep 1; done",
		"if ! gitpush origin x; then echo no; fi",
		"( ( gitpush origin x ) )",
	} {
		// a push, or an unread refusal: either way the gate does not allow it blind
		if got := pushesIn(cmd, "/a"); len(got) == 0 {
			t.Errorf("%q: nothing seen: the gate would ALLOW it", cmd)
		}
	}
}

// The ones above that are real pushes are pushes, not merely refusals.
func TestPushesInReadsTheCommonWrappersExactly(t *testing.T) {
	for _, cmd := range []string{
		"sudo gitpush origin x", "xargs gitpush", "stdbuf -oL gitpush origin x",
		"sudo -u bob gitpush origin x", "env -u FOO gitpush origin x",
		"command -p gitpush origin x", "time -p gitpush origin x", "exec -a g gitpush x",
		"true |& gitpush origin x", "sleep 1 & gitpush origin x", "echo $(gitpush x)",
		`echo "$(gitpush x)"`, "echo `gitpush x`", "cat <(gitpush x)", `"gitpush" x`,
		`\gitpush x`, `git""push x`, "~/.local/bin/gitpush x", "/bin/bash -lc 'gitpush x'",
		"bash -o pipefail -c 'gitpush x'", "eval gitpush x", "gitpush x 2>&1",
		"2>&1 gitpush x", "> /dev/null gitpush x", "gitpush \\\n x", "gitpush x # c",
		"case $b in x) gitpush x ;; esac", "f() { gitpush x; }",
	} {
		got := pushesIn(cmd, "/a")
		if len(got) != 1 || got[0].unread != "" {
			t.Errorf("%q: %+v, want one plain push", cmd, got)
		}
	}
}

// What cannot be followed is refused, not allowed.
func TestPushesInRefusesWhatItCannotRead(t *testing.T) {
	deep := "gitpush x"
	for i := 0; i < maxReadDepth+2; i++ {
		deep = "sh -c '" + strings.ReplaceAll(deep, "'", `'\''`) + "'"
	}
	for _, cmd := range []string{
		"$P origin x",
		"${P} origin x",
		"$(which gitpush) origin x",
		"$HOME/bin/$P origin x",
		"find . -exec gitpush {} \\;",
		"watch gitpush origin x",
		"ssh host gitpush origin x",
		"unknownwrapper -n 1 gitpush origin x",
		"echo 'unterminated gitpush",
		`echo "unterminated gitpush`,
		"echo $(gitpush x",
		"echo `gitpush x",
		"echo <(gitpush x",
		deep,
	} {
		got := pushesIn(cmd, "/a")
		refused := false
		for _, p := range got {
			if p.unread != "" && !p.skip {
				refused = true
			}
		}
		if !refused {
			t.Errorf("%q: %+v, want an unread refusal", cmd, got)
		}
	}
}

// Words that merely mention the program are not pushes: the reading is not a
// search for the word, and a quoted ; or && does not cut a command.
func TestPushesInIgnoresMentionsOfGitpush(t *testing.T) {
	for _, cmd := range []string{
		`priorart --repo go-fleettools/mutate "wrapped gitpush"`,
		`git commit -m "fix gitpush; and more"`,
		`git commit -m 'gitpush && x'`,
		"echo gitpush",
		`echo "a; gitpush"`,
		`echo 'a | gitpush'`,
		"command -v gitpush",
		"command -pv gitpush",
		"type gitpush",
		"which gitpush",
		"ls ~/.local/bin/gitpush",
		"go build ./cmd/gitpush",
		"grep -n gitpush README.md",
		"# gitpush origin x",
		"true # gitpush origin x",
		"cat <<EOF > /dev/null",
		"bash script.sh gitpush",
		"bash -c",
		"brief",
		"brief -n 20",
		"brief -n 20 gitpush origin x",
		"bash --norc script.sh",
		"echo 2>&1 gitpush",
		"echo a > out gitpush",
		"echo $((1+2))",
		"echo ''",
		`echo "\$(gitpush)"`,
	} {
		for _, p := range pushesIn(cmd, "/a") {
			t.Errorf("%q: %+v, want none", cmd, p)
		}
	}
}

// The waiver, the directory and the HEAD move survive every wrapper.
func TestAWrappedPushKeepsWhatItCarries(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		want push
	}{
		{"MUTSWEEP_SKIP=1 bash -c 'gitpush x'", push{dir: "/a", skip: true}},
		{"MUTSWEEP_SKIP=1 xargs gitpush", push{dir: "/a", skip: true}},
		{"MUTSWEEP_SKIP=1 eval gitpush x", push{dir: "/a", skip: true}},
		{"cd /r && sudo gitpush x", push{dir: "/r"}},
		{"cd /r && bash -c 'cd /s && gitpush x'", push{dir: "/s"}},
		{"cd /r && echo $(cd /s) && gitpush x", push{dir: "/r"}},
		{"cd /r && bash -c 'cd /s'; gitpush x", push{dir: "/r"}},
		{"git commit -qm x && echo $(gitpush x)", push{dir: "/a", moved: "git commit"}},
		{"git commit -qm x; sudo gitpush x", push{dir: "/a", moved: "git commit"}},
		{"git -C /r reset -q; git commit -q; gitpush x", push{dir: "/a", moved: "git reset"}},
	} {
		got := pushesIn(tc.cmd, "/a")
		if len(got) != 1 || got[0] != tc.want {
			t.Errorf("%q: %+v, want [%+v]", tc.cmd, got, tc.want)
		}
	}
	// the waiver passes what could not be read, in public
	got := pushesIn("MUTSWEEP_SKIP=1 $P x", "/a")
	if len(got) != 1 || !got[0].skip || got[0].unread == "" {
		t.Errorf("waived unreadable: %+v", got)
	}
}

// End to end with the real gate: each refusal a bare push earns, and the unread one.
func TestAnUnreadablePushIsRefusedAndWaivable(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for _, cmd := range []string{"sudo gitpush", "xargs gitpush", `eval "gitpush"`, "echo $(gitpush)", "cat <(gitpush)"} {
		code, _, why := hookOn(t, work, cmd)
		if code != 2 || !strings.Contains(why, "never swept as committed") {
			t.Errorf("%q: exit %d, want the refusal a bare push earns:\n%s", cmd, code, why)
		}
	}
	for _, cmd := range []string{"$P origin x", "watch gitpush", "echo 'gitpush"} {
		code, _, why := hookOn(t, work, cmd)
		if code != 2 || !strings.Contains(why, "names gitpush in a form the gate cannot read") {
			t.Errorf("%q: exit %d, want the unreadable refusal:\n%s", cmd, code, why)
		}
	}
	code, out, _ := hookOn(t, work, "MUTSWEEP_SKIP=1 $P origin x")
	if code != 0 || !strings.Contains(out, "could not read") {
		t.Errorf("waived unreadable: exit %d, stdout %q, want an allow that says so", code, out)
	}
}

// The tokenizer's own corners, so none is only exercised by luck.
func TestSplitShell(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string // segments joined by "|", words by " ", subs in []
	}{
		{"a b", "a,b"},
		{"a  \t b", "a,b"},
		{`a "b c" 'd e'`, "a,b c,d e"},
		{`a\ b`, "a b"},
		{"a \\\nb", "a,b"},
		{"a \\", "a"},
		{`"a\"b" "c\\d"`, `a"b,c\d`},
		{"a;b|c&d\ne", "a|b|c|d|e"},
		{"a&&b||c", "a|b|c"},
		{"a>&2 b", "a>&2,b"},
		{"a &>f", "a,&>f"},
		{"a <&0", "a,<&0"},
		{"(a)", "a"},
		{"a #c\nb", "a|b"},
		{"a#b", "a#b"},
		{"$(a b) c", "$(),c[a b]"},
		{`"$(a)"`, "$()[a]"},
		{"`a` c", "$(),c[a]"},
		{"\"`a`\"", "$()[a]"},
		{"<(a)", "$()[a]"},
		{"$(a $(b))", "$()[a $(b)]"},
		{`$(a ")" 'x)' \) )`, `$()[a ")" 'x)' \) ]`},
		{`$(a "\")" b)`, `$()[a "\")" b]`},
		{"`a\\`b` c", "$(),c[a\\`b]"},
		{"$(a", "!"},
		{"`a", "!"},
		{`"$(a`, "!"},
		{"\"`a", "!"},
		{`"a`, "!"},
		{`'a`, "!"},
		{`$(a ')`, "!"},
	} {
		var parts []string
		for _, s := range splitShell(tc.in) {
			if s.bad {
				parts = append(parts, "!")
				continue
			}
			p := strings.Join(s.words, ",")
			if len(s.subs) > 0 {
				p += "[" + strings.Join(s.subs, "][") + "]"
			}
			parts = append(parts, p)
		}
		if got := strings.Join(parts, "|"); got != tc.want {
			t.Errorf("splitShell(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestShellScriptCorners(t *testing.T) {
	for _, tc := range []struct {
		f    []string
		want string
		ok   bool
	}{
		{[]string{"bash", "-c", "x"}, "x", true},
		{[]string{"bash", "-ec", "x"}, "x", true},
		{[]string{"bash", "-c"}, "", false},
		{[]string{"bash", "-o", "pipefail", "-c", "x"}, "x", true},
		{[]string{"bash", "+o", "history", "-c", "x"}, "x", true},
		{[]string{"bash", "-O", "extglob", "-c", "x"}, "x", true},
		{[]string{"bash", "--norc", "-c", "x"}, "x", true},
		{[]string{"bash", "--rcfile", "-c"}, "", false},
		{[]string{"bash", "script.sh", "-c", "x"}, "", false},
		{[]string{"bash"}, "", false},
	} {
		got := shellScript(tc.f)
		if (got != nil) != tc.ok || (tc.ok && *got != tc.want) {
			t.Errorf("shellScript(%q) = %v, want %q (%v)", tc.f, got, tc.want, tc.ok)
		}
	}
}

func TestRedirectWords(t *testing.T) {
	for w, want := range map[string][2]bool{
		">f": {true, false}, ">": {true, true}, "2>&1": {true, false}, "2>": {true, true},
		"&>f": {true, false}, "<in": {true, false}, ">>": {true, true}, "f": {false, false},
		"2": {false, false}, "&": {false, true},
	} {
		if got := isRedirect(w); got != want[0] {
			t.Errorf("isRedirect(%q) = %v", w, got)
		}
		if w != "f" && w != "2" && bareRedirect(w) != want[1] {
			t.Errorf("bareRedirect(%q) = %v", w, !want[1])
		}
	}
	// a bare redirection at the end of a segment has no target to skip
	if got := pushesIn("gitpush x >", "/a"); len(got) != 1 {
		t.Errorf("%+v", got)
	}
	if got := pushesIn(">", "/a"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}
