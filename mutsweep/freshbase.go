package main

import (
	"fmt"
	"strings"
)

// hookBaseOf is the repository's root and the merge base of HEAD with the commit
// the remote's default branch is at NOW, read from the remote and not from the
// local origin/HEAD.
//
// ⛔ The local ref is a memory of the last fetch. A branch rebuilt on a newer main
// (objects fetched, the tracking ref not moved, or moved back) has a merge base
// with the memory that is OLDER than its true base, and the diff against it
// charges the commits main already holds to the push: a finding that is not the
// push's (garm-provider-openstack#33, whose base was older than the #31 it sat on).
//
// The base is never guessed. Everything that keeps it from being established is
// an error, so the push is refused (UNREAD, not a pass):
//   - the remote cannot be read (unreachable, no origin, no HEAD);
//   - the remote's tip is not in this clone (a fetch is missing): merge-base
//     against a commit git does not hold answers nothing;
//   - the repository is shallow: its merge base is the cut, not the fork point;
//   - HEAD and the tip share no history.
func hookBaseOf(dir string) (root, base string, err error) {
	top, err := gitOut(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", "", err
	}
	root = strings.TrimSpace(string(top))
	shallow, err := gitOut(root, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return root, "", err
	}
	if strings.TrimSpace(string(shallow)) != "false" {
		return root, "", fmt.Errorf("%s is a shallow clone: its merge base with the remote is the cut of the history, not the fork point, so what the push adds cannot be told (run `git fetch --unshallow`)", root)
	}
	tip, err := remoteDefaultTip(root)
	if err != nil {
		return root, "", err
	}
	if _, err := gitOut(root, "cat-file", "-e", tip+"^{commit}"); err != nil {
		return root, "", fmt.Errorf("the remote's default branch is at %s, which this clone does not hold: run `git fetch origin` and push again", tip[:7])
	}
	out, err := gitOut(root, "merge-base", "HEAD", tip)
	if err != nil {
		return root, "", fmt.Errorf("HEAD has no merge base with the remote's default branch %s: %v", tip[:7], err)
	}
	return root, strings.TrimSpace(string(out)), nil
}

// remoteDefaultTip is the commit origin's HEAD (its default branch) is at, read
// from the remote itself. The timeouts keep a dead network from hanging the hook:
// a refusal that says so is better than a push that waits for ever.
func remoteDefaultTip(root string) (string, error) {
	out, err := gitOut(root, "-c", "http.lowSpeedLimit=1", "-c", "http.lowSpeedTime=20",
		"ls-remote", "origin", "HEAD")
	if err != nil {
		return "", fmt.Errorf("the remote's default branch cannot be read, so the base of the push cannot be told: %v", err)
	}
	return parseTip(string(out))
}

// parseTip reads the `git ls-remote origin HEAD` answer: one `<oid>\tHEAD` line.
// Anything else (no line: an empty remote or a HEAD on an unborn branch; an oid
// that is not hexadecimal) is an error, never a guess.
func parseTip(out string) (string, error) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[1] == "HEAD" {
			if !isOid(f[0]) {
				return "", fmt.Errorf("the remote's HEAD is %q, which is not a commit id", f[0])
			}
			return f[0], nil
		}
	}
	return "", fmt.Errorf("the remote has no HEAD to compare with (an empty remote, or a HEAD on a branch it does not hold)")
}

// isOid is a full-length SHA-1 or SHA-256 object name in lower-case hexadecimal.
func isOid(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
