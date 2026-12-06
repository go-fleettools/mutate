package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestDeletesOnlyNeedsAConfiguredRemote(t *testing.T) {
	work, _ := removalRepoFor(t)
	gitIn(t, work, "remote", "add", "known", filepath.Join(t.TempDir(), "x.git"))
	if !deletesOnly(work, "known :x") {
		t.Fatal("a deletion on a configured remote must stay delete-only")
	}
	if deletesOnly(work, "nosuch :x") {
		t.Error("a first word that is not a configured remote must be judged")
	}
	if deletesOnly(work, "known x :y") || deletesOnly(work, "known :x") {
		t.Error("non-shell whitespace must be judged")
	}
	// Nothing else in these lines makes them a push: the whitespace alone must.
	gitIn(t, work, "remote", "add", "k r", filepath.Join(t.TempDir(), "y.git"))
	for _, line := range []string{"known --delete a b", "known --delete a\vb", "k r --delete a", "known --delete a\u0001b"} {
		if deletesOnly(work, line) {
			t.Errorf("%q holds a character a shell does not split on and must be judged", line)
		}
	}
	if !deletesOnly(work, "known --delete a b") {
		t.Error("an ordinary multi-branch deletion must stay delete-only")
	}
	if deletesOnly(work, "known :x \"\"") || deletesOnly(work, "-d known x \"\"") {
		t.Error("an empty word must be judged")
	}
}

func TestShellFieldsSplitsOnSpaceTabNewlineOnly(t *testing.T) {
	got := shellFields("a\tb\nc  d e　f\vg")
	want := []string{"a", "b", "c", "d e　f\vg"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("shellFields = %q, want %q", got, want)
	}
	for _, r := range []rune{' ', ' ', '　', '\v', '\f', '\r', '\u0085', 0x01} {
		if !oddSpace(r) {
			t.Errorf("oddSpace(%U) = false", r)
		}
	}
	for _, r := range []rune{'a', '-', ':'} {
		if oddSpace(r) {
			t.Errorf("oddSpace(%q) = true", r)
		}
	}
}
