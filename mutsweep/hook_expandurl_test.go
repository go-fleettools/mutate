package main

import (
	"path/filepath"
	"testing"
)

// TestAnURLGitCannotExpandStaysItself holds expandURL's fallback: when git
// cannot answer (here: the directory it would run in does not exist), the URL
// is read as written, never as an empty address.
func TestAnURLGitCannotExpandStaysItself(t *testing.T) {
	root := filepath.Join(t.TempDir(), "absent")
	const u = "https://example.invalid/owner/repo.git"
	if got := expandURL(root, u); got != u {
		t.Fatalf("expandURL(%q, %q) = %q, want the URL itself", root, u, got)
	}
}
