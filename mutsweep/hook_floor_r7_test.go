package main

import (
	"strings"
	"testing"
	"unicode"
)

// Round 7: the reader and lexable must share ONE separator definition. A shell
// splits on space and tab only; `cd\r<dir>` is a command named `cd\r<dir>`.

func TestAUnicodeOrControlBlankIsNotASeparator(t *testing.T) {
	dirty := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	clean := newPushRepo(t)
	// Followed wrongly, the line is judged in the clean repository and passes
	// although the shell, which never ran the cd, pushes from the dirty one.
	for _, sep := range []string{"\r", "\v", "\f", "\u0085", "\u00a0", "\u2003", "\x1c"} {
		line := "cd" + sep + clean + "; brief -- gitpush origin x"
		code, _, why := hookOn(t, dirty, line)
		if code != 2 || !strings.Contains(why, "cannot follow") {
			t.Errorf("%q from the removed-guard repository: exit %d, want a refusal naming a directory the hook cannot follow\n%s", line, code, why)
		}
	}
}

func TestABlankAroundTheCdTargetIsNotASeparator(t *testing.T) {
	dirty := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	clean := newPushRepo(t)
	for _, sep := range []string{"\r", "\v", "\f", "\u0085"} {
		for _, line := range []string{
			"cd " + clean + sep + "; gitpush origin x",
			"cd" + sep + " " + clean + "; gitpush origin x",
		} {
			code, _, why := hookOn(t, dirty, line)
			if code != 2 || !strings.Contains(why, "cannot follow") {
				t.Errorf("%q: exit %d, want a refusal naming a directory the hook cannot follow\n%s", line, code, why)
			}
		}
	}
}

func TestTimeOptionsAreNotSkipped(t *testing.T) {
	dirty := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	clean := newPushRepo(t)
	// zsh runs `-p` as a command; `time -- cd C` leaves the shell in place.
	for _, line := range []string{
		"time -p cd " + clean + "; gitpush origin x",
		"time -- cd " + clean + "; gitpush origin x",
		"time -p -- cd " + clean + "; gitpush origin x",
	} {
		code, _, why := hookOn(t, dirty, line)
		if code != 2 || !strings.Contains(why, "cannot follow") {
			t.Errorf("%q: exit %d, want a refusal naming a directory the hook cannot follow\n%s", line, code, why)
		}
	}
	// A bare `time cd W` is still followed: from the clean repository the
	// removed guard of the target is judged.
	code, _, why := hookOn(t, clean, "time cd "+dirty+"; gitpush origin x")
	if code != 2 || !strings.Contains(why, "refusal removed") {
		t.Errorf("time cd: exit %d, want the removed refusal\n%s", code, why)
	}
}

func TestAnEscapedBackslashBeforeANewlineIsNotAContinuation(t *testing.T) {
	dirty := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	clean := newPushRepo(t)
	// The shell runs `cd D` on its own line; the reader must follow it.
	line := "echo x\\\\\ncd " + dirty + "\ngitpush origin x"
	code, _, why := hookOn(t, clean, line)
	if code != 2 || !strings.Contains(why, "refusal removed") {
		t.Errorf("%q from the clean repository: exit %d, want the removed refusal\n%s", line, code, why)
	}
	for _, c := range []struct{ in, want string }{
		{"a\\\nb", "ab"},
		{"a\\\\\nb", "a\\\\\nb"},
		{"a\\\\\\\nb", "a\\\\b"},
		{"'a\\\nb'", "'a\\\nb'"},
		{"\"a\\\nb\"", "\"ab\""},
		{"a\\'\\\nb", "a\\'b"},
		{"a\\", "a\\"},
	} {
		if got := joinContinuations(c.in); got != c.want {
			t.Errorf("joinContinuations(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestTheReaderWordSplitAndLexableAgree(t *testing.T) {
	for r := rune(0); r < 0x3000; r++ {
		line := "cd" + string(r) + "X"
		blank := r == ' ' || r == '\t' || r == '\n'
		if got := len(words(line)); blank && got != 2 || !blank && got != 1 {
			t.Errorf("words(%q) gave %d words", line, got)
		}
		// Whatever the shell does not split on, the reader must not split on
		// either, or lexable must refuse the line.
		if unicode.IsSpace(r) && !blank && lexable(line) {
			t.Errorf("lexable(%q) accepts a Unicode or control blank the shell does not split on", line)
		}
	}
	for _, c := range []struct {
		line string
		want bool
	}{
		{"echo caf\u00e9", false},
		{"echo 'caf\u00e9'", true},
		{"echo a\x00b", false},
		{"echo 'a\rb'", false},
		{"echo a\x7fb", false},
		{"echo a\tb\nc", true},
	} {
		if got := lexable(c.line); got != c.want {
			t.Errorf("lexable(%q) = %v, want %v", c.line, got, c.want)
		}
	}
}
