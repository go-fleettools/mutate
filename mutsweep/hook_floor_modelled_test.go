package main

import "testing"

// An empty segment names no command: it is modelled only if it is blank. A
// non-blank segment with no word (a lone empty-quote spelling) is not.
func TestModelledOfAnEmptySegment(t *testing.T) {
	for _, c := range []struct {
		seg  string
		f    []string
		want bool
	}{
		{"", nil, true},
		{"   ", nil, true},
		{" $'' ", nil, false},
		{"echo hi", []string{"echo", "hi"}, true},
		{"nosuchtool hi", []string{"nosuchtool", "hi"}, false},
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("modelled(%q, %q) panicked: %v", c.seg, c.f, r)
				}
			}()
			if got := modelled(c.seg, c.f); got != c.want {
				t.Errorf("modelled(%q, %q) = %v, want %v", c.seg, c.f, got, c.want)
			}
		}()
	}
}

// Each character class that makes a segment unmodelled is refused on its own,
// so that no one condition of the refusal can be dropped unseen.
func TestModelledRefusesEachUnreadableCharacter(t *testing.T) {
	for _, seg := range []string{
		"echo 'a", `echo "a`, "echo $X", "echo `x`", "echo (a", "echo a)", "echo {a", "echo a}",
	} {
		if modelled(seg, []string{"echo", "x"}) {
			t.Errorf("modelled(%q) = true, want false", seg)
		}
	}
	if !modelled("echo 'a' \"b\" $'' $\"\"", []string{"echo", "x"}) {
		t.Errorf("balanced quotes and the empty ANSI-C spellings must stay modelled")
	}
}
