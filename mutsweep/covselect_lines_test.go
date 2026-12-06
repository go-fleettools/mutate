package main

import "testing"

// Both sides of each guard that read one line of a profile or of go test -json.
func TestProfileLineGuards(t *testing.T) {
	f, b, err := profileLine("x/y.go:3.2,5.1 2 7")
	if err != nil || f != "x/y.go" || b != (block{3, 5, 7}) {
		t.Errorf("a block line read as %q %v %v", f, b, err)
	}
	if _, _, err := profileLine(":3.2,5.1 2 7"); err == nil {
		t.Error("a line with no file name was accepted")
	}
	if _, _, err := profileLine("nocolon"); err == nil {
		t.Error("a line with no colon was accepted")
	}
	if _, _, err := profileLine("x.go:3.2,5.1 2"); err == nil {
		t.Error("a line with too few fields was accepted")
	}
	if _, _, err := profileLine("x.go:a.b,c.d e f"); err == nil {
		t.Error("a line that is not numbers was accepted")
	}
}

func TestSkipEventGuards(t *testing.T) {
	for in, want := range map[string]string{
		`{"Action":"skip","Test":"TestA"}`: "TestA",
		`{"Action":"skip"}`:                "",
		`{"Action":"pass","Test":"TestA"}`: "",
		`not json`:                         "",
	} {
		if got := skipEvent([]byte(in)); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}
