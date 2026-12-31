package main

import (
	"strings"
	"testing"
)

func TestWasCutNeedsTheWholeOmissionLine(t *testing.T) {
	for _, c := range []struct {
		in   string
		want bool
	}{
		{"a\n[12 bytes left out]\nb", true},
		{"a\n[12 bytes left out]", false},
		{"a [12 bytes left out]\nb", false},
		{"a\n12 bytes left out]\nb", false},
		{"a\n[12 bytes\nb", false},
		{"", false},
	} {
		if got := wasCut(c.in); got != c.want {
			t.Errorf("wasCut(%q) = %v, want %v", c.in, got, c.want)
		}
		if got := wasCut([]byte(c.in)); got != c.want {
			t.Errorf("wasCut([]byte(%q)) = %v, want %v", c.in, got, c.want)
		}
	}
}

// A red suite whose middle was dropped may have lost its panic: never "caught".
func TestClassifyOfACutOutputIsPanicNotCaught(t *testing.T) {
	cut := "--- FAIL: TestA (0.00s)\n    a_test.go:3: boom\nFAIL\n[1000 bytes left out]\nFAIL\n"
	whole := strings.Replace(cut, "[1000 bytes left out]\n", "", 1)
	if v, _ := classify([]byte(whole), false); v != caught {
		t.Fatalf("fixture: whole output reads %q", v)
	}
	cut = strings.Replace(cut, "FAIL\n[1000", "FAIL\n\n[1000", 1)
	for _, js := range []bool{false, true} {
		if v, _ := classify([]byte(cut), js); v != caughtByPanic {
			t.Errorf("classify(cut, json=%v) = %q, want %q", js, v, caughtByPanic)
		}
	}
}

func TestParseListRefusesATruncatedList(t *testing.T) {
	got, err := parseList("TestB\nTestA\n# marker\n")
	if err != nil || len(got) != 2 || got[0] != "TestA" {
		t.Fatalf("parseList = %v, %v", got, err)
	}
	if _, err := parseList("TestA\n[9 bytes left out]\nTestB\n"); err == nil {
		t.Error("a truncated list was accepted")
	}
}

func TestVisibleEscapesFormatCharactersAndRawBytes(t *testing.T) {
	for in, want := range map[string]string{
		"a b":       "a b",
		"é":         "é",
		"x‮y":       "x\\u202ey",
		"x y":       "x\\u2028y",
		"x⁦‏":       "x\\u2066\\u200f",
		"x\x9b2K":   "x\\x9b2K",
		"x\xffy":    "x\\xffy",
		"x\x1b[2Ky": "x\\x1b[2Ky",
		"x\u0085y":  "x\\x85y",
	} {
		if got := visible(in); got != want {
			t.Errorf("visible(%q) = %q, want %q", in, got, want)
		}
	}
}

// A clean string is returned as it is: the fast path allocates nothing.
func TestVisibleLeavesACleanStringAlone(t *testing.T) {
	s := "a clean line, with é and ⛔"
	if got := testing.AllocsPerRun(100, func() { _ = visible(s) }); got != 0 {
		t.Errorf("visible of a clean string allocates %v times", got)
	}
	if got := testing.AllocsPerRun(100, func() { _ = visible("x\x1b") }); got == 0 {
		t.Error("visible of an unclean string allocates nothing")
	}
}

func TestLastOfShowsControlBytesAsEscapes(t *testing.T) {
	short := lastOf([]byte("ok\nline\x1b[2K‮\n"))
	if short != "ok\nline\\x1b[2K\\u202e" {
		t.Errorf("short: %q", short)
	}
	long := lastOf([]byte(strings.Repeat("x", 700) + "\nend\x9b\n"))
	if !strings.HasSuffix(long, "\nend\\x9b") || !strings.HasPrefix(long, "…") {
		t.Errorf("long: %q", long)
	}
}

func TestCappedBufferKeepsWhatItIsToldTo(t *testing.T) {
	w := cappedBuffer{keep: 100}
	for i := 0; i < 50; i++ {
		w.Write([]byte(strings.Repeat("y", 49) + "\n"))
	}
	got := string(w.Bytes())
	if len(got) > 2*100+40 || !wasCut(got) {
		t.Errorf("kept %d bytes, cut=%v", len(got), wasCut(got))
	}
	if !strings.HasPrefix(got, strings.Repeat("y", 49)+"\n") {
		t.Error("the head is gone")
	}
	var d cappedBuffer
	d.dropped = 1 << 40
	if !wasCut(d.Bytes()) {
		t.Error("a large omission count is not said")
	}
}
