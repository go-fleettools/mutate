package main

import (
	"strings"
	"testing"
)

// A nil scope says "whole files"; a real one names both ends and both counts.
func TestDiffScopeLine(t *testing.T) {
	func() {
		// Without the guard a nil scope dereferences: say so by assertion.
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("a nil scope must not panic, it says whole files: %v", r)
			}
		}()
		if got, want := (*diffScope)(nil).line("x"), "scope: whole files"; got != want {
			t.Errorf("nil scope = %q, want %q", got, want)
		}
	}()
	s := &diffScope{base: strings.Repeat("a", 40), head: strings.Repeat("b", 40), kept: 3, total: 7}
	want := "scope: diff aaaaaaaaaaaa..bbbbbbbbbbbb, 3 of 7 refusals in the swept files"
	if got := s.line("refusals"); got != want {
		t.Errorf("scope = %q, want %q", got, want)
	}
}

// isCommitID takes a full hex id of 40 (sha1) or 64 (sha256) digits and nothing
// else: a short id, an odd length, a negated or upper-case one are not bases.
func TestIsCommitID(t *testing.T) {
	h := strings.Repeat("a", 64)
	for s, want := range map[string]bool{
		h[:40]:                        true,
		h:                             true,
		h[:39]:                        false,
		h[:41]:                        false,
		h[:63]:                        false,
		"":                            false,
		"^" + h[:39]:                  false,
		strings.Repeat("A", 40):       false,
		strings.Repeat("g", 40):       false,
		strings.Repeat("0", 40):       true,
		strings.Repeat("9", 40):       true,
		strings.Repeat("f", 40):       true,
		"`" + strings.Repeat("a", 39): false,
		strings.Repeat("a", 39) + "/": false,
		strings.Repeat("a", 39) + ":": false,
	} {
		if got := isCommitID(s); got != want {
			t.Errorf("isCommitID(%q) = %v, want %v", s, got, want)
		}
	}
}
