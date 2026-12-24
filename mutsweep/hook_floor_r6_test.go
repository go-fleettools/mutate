package main

import (
	"strings"
	"testing"
)

// Round 6: the reader follows a cd only on a line whose every token it lexes
// (lexable). A comment or a here-document makes it read text the shell never
// runs; the shell stays in the repository of the hook's cwd.

func TestALineItDoesNotLexIsNeverFollowed(t *testing.T) {
	dirty := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	clean := newPushRepo(t)
	for _, line := range []string{
		"true # ; cd " + clean + "\ngitpush origin x",
		"cat <<true\ncd " + clean + "\ntrue\ngitpush origin x",
		"cat <<'true'\ncd " + clean + "\ntrue\ngitpush origin x",
		"cat <<-true\ncd " + clean + "\ntrue\ngitpush origin x",
		"cat <<'x'\ncd " + clean + "\nx\ngitpush origin x",
		"cat <<< word; cd " + clean + "\ngitpush origin x",
		"true # '\ncd " + clean + "\ngitpush origin x",
		"case x in x) cd " + clean + ";; esac; gitpush origin x",
		"if false; then cd " + clean + "; fi; gitpush origin x",
		"for i in 1; do cd " + clean + "; done; gitpush origin x",
		"cd " + clean + " # moved\ngitpush origin x",
		"cd " + clean + " && brief -- gitpush origin x # now",
		"echo $(true); cd " + clean + " && gitpush origin x",
		"cd " + clean + " && gitpush origin x \"unterminated",
	} {
		code, _, why := hookOn(t, dirty, line)
		if code != 2 || !strings.Contains(why, "cannot follow") {
			t.Errorf("%q from the removed-guard repository: exit %d, want a refusal naming a directory the hook cannot follow\n%s", line, code, why)
		}
	}
}

func TestALineItLexesIsStillFollowed(t *testing.T) {
	dirty := removalRepo(t, map[string]string{"g.go": totalGuarded}, map[string]string{"g.go": totalUnguarded})
	clean := newPushRepo(t)
	// From the clean repository, the followed cd makes the removed guard the
	// one judged. Not followed, the line would pass.
	for _, line := range []string{
		"cd " + dirty + " && brief -- gitpush origin x",
		"cd " + dirty + "; gitpush origin x 2>&1",
		"cd '" + dirty + "' && gitpush origin x",
		"echo 'a # b ; <<d'; cd " + dirty + " && gitpush origin x",
		"echo a#b; cd " + dirty + "\ngitpush origin x",
	} {
		code, _, why := hookOn(t, clean, line)
		if code != 2 || !strings.Contains(why, "refusal removed") {
			t.Errorf("%q from the clean repository: exit %d, want the removed refusal of the followed directory\n%s", line, code, why)
		}
	}
}

func TestLexableIsTheWhitelist(t *testing.T) {
	for _, c := range []struct {
		line string
		want bool
	}{
		{"gitpush origin x", true},
		{"cd W && brief -- gitpush o x 2>&1; ls | cat & wait", true},
		{"echo 'a # (b) $(c) <<d `e`'", true},
		{`echo "a # b" 'c'`, true},
		{`echo a\#b a#b $''`, true},
		{"echo $HOME ${E}", true},
		{"echo a;b", true},
		{"a\nb", true},
		{"cat < f > g", true},
		{"true # c", false},
		{"true;#c", false},
		{"true &#c", false},
		{"echo >#f", false},
		{"cat <<x", false},
		{"cat <<<x", false},
		{"cat <(x)", false},
		{"cat >(x)", false},
		{"echo $(x)", false},
		{`echo "$(x)"`, false},
		{"echo `x`", false},
		{"echo \"`x`\"", false},
		{"(cd W)", false},
		{"{ cd W; }", false},
		{"{\ncd W\n}", false},
		{"case x in x) a;; esac", false},
		{"a;;b", false},
		{"echo $'x'", false},
		{`echo $"x"`, false},
		{"echo 'open", false},
		{`echo "open`, false},
		{`echo "a\"b`, false},
		{"echo a\\", true},
	} {
		if got := lexable(c.line); got != c.want {
			t.Errorf("lexable(%q) = %v, want %v", c.line, got, c.want)
		}
	}
}
