package main

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/go-fleettools/mutate/internal/exitset"
)

// R63A-1: the output mutate cuts itself (exitset.Capped, main.go:120) must read
// as cut, or a panic in the dropped middle reads "caught".
func TestR63A1OutputCutByMutateReadsAsCut(t *testing.T) {
	c := &exitset.Capped{Head: 1 << 20, Tail: 1 << 20}
	var line = strings.Repeat("x", 99) + "\n"
	for i := 0; i < 30000; i++ {
		fmt.Fprint(c, line)
	}
	out := c.Bytes()
	if len(out) > 3<<20 || len(out) < 2<<20 {
		t.Fatalf("fixture: %d bytes", len(out))
	}
	if !wasCut(out) {
		t.Error("REPRODUCED R63A-1: output cut by mutate is not read as cut")
	}
	whole := "--- FAIL: TestA (0.00s)\n    a_test.go:3: boom\nFAIL\n"
	c = &exitset.Capped{Head: 64, Tail: 64}
	fmt.Fprint(c, whole+strings.Repeat("y", 4096)+"\n"+whole)
	if v, _ := classify(c.Bytes(), false); v != caughtByPanic {
		t.Errorf("classify of a cut-by-mutate output = %q, want %q", v, caughtByPanic)
	}
}

// R63A-2: the two halves of the omission line must be on ONE line.
func TestR63A2HalvesOnDifferentLinesAreNotACut(t *testing.T) {
	if wasCut("a\n[x\ny 12 bytes left out]\nb") {
		t.Error("REPRODUCED R63A-2: wasCut true for halves on different lines")
	}
	if wasCut("a\n[... 5\n bytes of output dropped ...] b") {
		t.Error("REPRODUCED R63A-2: exitset marker halves on different lines")
	}
}

// R63A-3: trim keeps its bound after the escapes are written.
func TestR63A3TrimKeepsItsBoundOfEscapedText(t *testing.T) {
	for _, n := range []int{1, 2, 5, 80} {
		got := trim(strings.Repeat("\x1b", 80), n)
		if c := utf8.RuneCountInString(got); c > n {
			t.Errorf("REPRODUCED R63A-3: trim(80 ESC, %d) is %d runes: %q", n, c, got)
		}
	}
}
