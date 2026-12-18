package main

import (
	"strings"
	"testing"
)

// remoteOfNoPanic reads a line, and turns a panic into a FAILED ASSERTION naming
// the line: a missing bound must read as a wrong answer, not as a crash.
func remoteOfNoPanic(t *testing.T, line string) (got string, err error) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%q: remoteOf panicked: %v", line, r)
			got, err = "?", nil
		}
	}()
	return remoteOf(strings.Fields(line))
}

func TestPlainBundleNeedsALetterAndOnlyPlainOnes(t *testing.T) {
	for w, want := range map[string]bool{
		"-":    false, // no letter: the empty bundle must not count as plain
		"--":   false,
		"--u":  false,
		"-u":   true,
		"-fu":  true,
		"-uo":  false,
		"-o":   false,
		"-x":   false,
		"-ufx": false,
	} {
		if got := plainBundle(w); got != want {
			t.Errorf("plainBundle(%q) = %v, want %v", w, got, want)
		}
	}
}

func TestRemoteOfReadsOnlyTheFormsItResolves(t *testing.T) {
	for _, tc := range []struct {
		line, want, errHas string
	}{
		{"gitpush", "", ""},
		{"gitpush origin", "origin", ""},
		{"gitpush -u fork feature", "fork", ""},
		{"gitpush -fu fork feature", "fork", ""},
		{"gitpush --set-upstream --no-verify --dry-run fork x", "fork", ""},
		{"gitpush --force-with-lease fork feature", "fork", ""},
		{"gitpush --force-with-lease=feature:abc fork feature", "fork", ""},
		{"gitpush --recurse-submodules=check fork feature", "fork", ""},
		{"gitpush --follow-tags --tags --atomic fork", "fork", ""},
		{"gitpush -o ci.skip fork feature", "", "-o"},
		{"gitpush --push-option ci.skip fork x", "", "--push-option"},
		{"gitpush --receive-pack /bin/x fork x", "", "--receive-pack"},
		{"gitpush --exec /bin/x fork x", "", "--exec"},
		{"gitpush --repo=up", "up", ""},
		{"gitpush --repo up", "up", ""},
		{"gitpush -u --repo up", "up", ""},
		{"gitpush --repo=up x", "", "both --repo"},
		{"gitpush --repo up x", "", "both --repo"},
		{"gitpush x --repo up", "", "both --repo"},
		{"gitpush --repo=", "", "names no repository"},
		{"gitpush --repo", "", "has no value"},
		{"gitpush --repo up --repo=", "", "names no repository"},
		{"gitpush -uo up origin", "", "-uo"},
		{"gitpush --recurse-submodules check origin", "", "--recurse-submodules"},
		{"gitpush --", "", "--"},
	} {
		got, err := remoteOfNoPanic(t, tc.line)
		if tc.errHas == "" {
			if err != nil || got != tc.want {
				t.Errorf("%q: remote %q err %v, want %q", tc.line, got, err, tc.want)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.errHas) || got != "" {
			t.Errorf("%q: remote %q err %v, want a refusal naming %q", tc.line, got, err, tc.errHas)
		}
	}
}
