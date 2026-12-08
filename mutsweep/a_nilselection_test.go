package main

import (
	"testing"
	"time"
)

// No selection is the old behaviour: the answer is the full command's, reached
// without reading a selection that is not there. A panic is reported as a
// failed assertion, so it is the guard that is held and not luck.
//
// This file sorts first on purpose: a mutant of that guard makes other tests
// panic and the first panic ends the binary, so a test that runs after them
// never gets to assert (see panic.go, "the verdict depends on which tests ran").
func TestNoSelectionAnswersLikeTheFullCommand(t *testing.T) {
	cfg := config{dir: t.TempDir(), timeout: time.Second, mutate: "absent"}
	g := guard{dir: "d", file: "out.go", line: 3}
	defer func() {
		if recover() != nil {
			t.Errorf("a nil selection was read instead of running the full command")
		}
	}()
	got, want := mutant(cfg, nil, g, nil), one(cfg, g, nil)
	if got.verdict != want.verdict || got.note != want.note {
		t.Errorf("nil selection: %+v, the full command: %+v", got, want)
	}
}
