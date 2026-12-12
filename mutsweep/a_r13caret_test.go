package main

import (
	"strings"
	"testing"
)

func TestR13CaretWordTakesTheDeleteOnlySkip(t *testing.T) {
	work, _ := removalRepoFor(t)
	realHostRules(t)
	gitIn(t, work, "config", "remote.^known.url", "/nonexistent")
	code, msg, _ := hookOn(t, work, "setopt extendedglob; gitpush ^known :x")
	if code == 0 && strings.Contains(msg, "delete-only") {
		t.Errorf("the hook let `gitpush ^known :x` through as delete-only")
	}
}
