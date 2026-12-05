package exitset

import "testing"

func TestParse(t *testing.T) {
	s, err := Parse("", DefaultUnread)
	if err != nil || !s[64] || !s[78] || s[63] || s[79] || len(s) != 15 {
		t.Fatalf("default: %v %v", s, err)
	}
	s, err = Parse(" 1, 71-77 ,99", "1")
	if err != nil || len(s) != 9 || !s[1] || !s[71] || !s[77] || !s[99] {
		t.Fatalf("list: %v %v", s, err)
	}
	for _, bad := range []string{"0", "256", "x", "5-3", "1,,2", "-4", "1-", "1-2-3"} {
		if _, err := Parse(bad, "1"); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestOverlap(t *testing.T) {
	a, _ := Parse("1,5", "")
	b, _ := Parse("5-7", "")
	if got := Overlap(a, b); got != 5 {
		t.Errorf("Overlap = %d, want 5", got)
	}
	c, _ := Parse("9", "")
	if got := Overlap(a, c); got != 0 {
		t.Errorf("Overlap = %d, want 0", got)
	}
}

func TestClassify(t *testing.T) {
	caught, _ := Parse("", DefaultCaught)
	unread, _ := Parse("", DefaultUnread)
	for code, want := range map[int]Kind{
		1: Failed, 2: Unread, 72: Unread, 99: Unread, 137: Unread, 255: Unread, -1: Unread, 0: Unread,
	} {
		if got := Classify(code, caught, unread); got != want {
			t.Errorf("Classify(%d) = %v, want %v", code, got, want)
		}
	}
	// The unread set wins over the caught set.
	both, _ := Parse("1,72", "")
	if Classify(72, both, unread) != Unread {
		t.Error("an unread status counted as caught")
	}
}
