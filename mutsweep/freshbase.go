package main

import (
	"errors"
	"fmt"
	"strings"
)

// The two answers of hookBaseOf that mean "there is no push here to judge", told
// apart from every other failure by errors.Is and never by the text of a message:
// the directory is not a git repository, or the remote the push would go to is
// not configured. Only the floor (a guess at a push) passes on them.
var (
	errNotRepo  = errors.New("not a git repository")
	errNoRemote = errors.New("no such remote")
)

// silentExit1 ends the text gitOut gives a git that exited with status 1 and said
// nothing on stderr: git's plain "no", which `git merge-base` answers for
// histories with nothing in common. Any other failure (a crash, a bad revision, a
// signal, an exit 1 that spoke) has another ending and keeps git's own error.
const silentExit1 = ": exit status 1: "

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
//   - HEAD and the tip share no history;
//   - HEAD and the tip have SEVERAL merge bases (a criss-cross history): git
//     prints one of them, and a guard main added that the branch deletes can be
//     absent from that base and from HEAD alike, so the deletion would not show.
//
// remote is the one the push goes to, as the command names it (a remote name or a
// URL); empty, it is the one git itself would push to. ⛔ The base is read from
// THAT remote, never from origin when the push goes elsewhere: a fork's default
// branch is not origin's.
func hookBaseOf(dir, remote string) (root, base string, err error) {
	top, err := gitOut(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", errNotRepo, err)
	}
	root = strings.TrimSpace(string(top))
	shallow, err := gitOut(root, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return root, "", err
	}
	if strings.TrimSpace(string(shallow)) != "false" {
		return root, "", fmt.Errorf("%s is a shallow clone: its merge base with the remote is the cut of the history, not the fork point, so what the push adds cannot be told (run `git fetch --unshallow`)", root)
	}
	if remote == "" {
		remote = defaultPushRemote(root)
	}
	tip, err := remoteDefaultTip(root, remote)
	if err != nil {
		return root, "", err
	}
	if _, err := gitOut(root, "cat-file", "-e", tip+"^{commit}"); err != nil {
		return root, "", fmt.Errorf("the default branch of %s is at %s, which this clone does not hold: run `git fetch %s` and push again", remote, shortOid(tip), remote)
	}
	out, err := gitOut(root, "merge-base", "--all", "HEAD", tip)
	if err != nil && !strings.HasSuffix(err.Error(), silentExit1) {
		return root, "", fmt.Errorf("HEAD has no merge base with the remote's default branch %s: %v", shortOid(tip), err)
	}
	// Real git answers unrelated histories with exit status 1 and no output; an
	// exit 0 with no output is the same answer, from a stub or a future git.
	bases := strings.Fields(string(out))
	if len(bases) == 0 {
		return root, "", fmt.Errorf("HEAD and the remote's default branch %s have no merge base (unrelated histories), so the base of the push cannot be told (rebase the branch onto the remote's default branch, and push again)", shortOid(tip))
	}
	if len(bases) != 1 {
		return root, "", fmt.Errorf("HEAD and the remote's default branch %s have %d merge bases (a criss-cross history), and git would silently pick one: a guard that main added and this branch deletes can be absent from the picked base and from HEAD alike, so the base of the push cannot be told (merge the remote's default branch into the branch, or rebase onto it, and push again)", shortOid(tip), len(bases))
	}
	return root, bases[0], nil
}

// defaultPushRemote is the remote a `gitpush` with no remote word pushes to, by
// git's own order: branch.<b>.pushRemote, remote.pushDefault, branch.<b>.remote,
// then origin. An unset key is a normal answer of `git config`, not a failure.
func defaultPushRemote(root string) string {
	keys := []string{"remote.pushDefault"}
	if b, err := gitOut(root, "symbolic-ref", "--short", "-q", "HEAD"); err == nil {
		name := strings.TrimSpace(string(b))
		keys = []string{"branch." + name + ".pushRemote", "remote.pushDefault", "branch." + name + ".remote"}
	}
	for _, k := range keys {
		if out, err := gitOut(root, "config", "--get", k); err == nil {
			if v := strings.TrimSpace(string(out)); v != "" {
				return v
			}
		}
	}
	return "origin"
}

// remoteDefaultTip is the commit the remote's HEAD (its default branch) is at,
// read from the remote itself. The timeouts keep a dead network from hanging the
// hook: a refusal that says so is better than a push that waits for ever.
func remoteDefaultTip(root, remote string) (string, error) {
	url, err := pushURLOf(root, remote)
	if err != nil {
		return "", fmt.Errorf("the remote's default branch cannot be read (%s: %w), so the base of the push cannot be told", remote, err)
	}
	out, err := gitOut(root, "-c", "http.lowSpeedLimit=1", "-c", "http.lowSpeedTime=20",
		"ls-remote", "--", url, "HEAD")
	if err != nil {
		return "", fmt.Errorf("the remote's default branch cannot be read (%s), so the base of the push cannot be told: %v", remote, err)
	}
	return parseTip(string(out))
}

// pushURLOf is the URL git pushes to for the configured remote name, asked of git
// (`git remote get-url --push`: remote.<name>.pushurl, else its url, with the
// insteadOf and pushInsteadOf rewrites applied), never read from the command text
// and never the FETCH url, which `ls-remote <name>` would read. A push goes to
// every push URL a remote has, so several are not one destination: refused. A word
// that is not a configured remote is a URL git rewrites by settings this gate does
// not follow: refused too.
func pushURLOf(root, remote string) (string, error) {
	out, err := gitOut(root, "remote", "get-url", "--push", "--all", "--", remote)
	if err != nil {
		return "", fmt.Errorf("%q is not a configured remote (name one of `git remote`, not a URL): %w: %v", remote, errNoRemote, err)
	}
	urls := strings.Fields(string(out))
	if len(urls) != 1 {
		return "", fmt.Errorf("%q has %d push URLs, and a push goes to each of them: the base of one destination cannot be told", remote, len(urls))
	}
	return urls[0], nil
}

// plainFlags are the gitpush options that take no value and do not change where
// the push goes: the only ones remoteOf reads past. Anything else is refused,
// because an option this gate does not model is one it may read WRONG.
var plainFlags = map[string]bool{
	"--set-upstream": true, "--force": true, "--dry-run": true, "--verbose": true,
	"--quiet": true, "--tags": true, "--follow-tags": true, "--no-verify": true,
	"--verify": true, "--atomic": true, "--no-atomic": true, "--delete": true,
	"--all": true, "--mirror": true, "--prune": true, "--porcelain": true,
	"--progress": true, "--no-progress": true, "--thin": true, "--no-thin": true,
	"--force-with-lease": true, "--force-if-includes": true, "--signed": true,
}

// attachedFlags are the options whose value is attached (`--opt=value`), so they
// consume no word of their own.
var attachedFlags = []string{"--force-with-lease=", "--recurse-submodules=", "--signed="}

// plainShorts are the short flags that may be bundled (`-fu`); -o, which takes the
// next word, is not among them.
const plainShorts = "ufnqvd"

// remoteOf is the remote a gitpush command line names: the first word that is not
// an option. Empty when the line names none (git's own default then). ⛔ The line
// is read only where it can be read the way git does: an option that takes a value
// as a separate word (-o, --push-option, --receive-pack, --exec, --recurse-submodules),
// a bundle holding such a letter, and `--` are all REFUSED, not modelled. `--repo=<r>`
// and `--repo <r>` name the repository and are read; a line that names both --repo
// and a positional remote is refused (git-push(1): the positional wins, and the gate
// does not follow a precedence it can refuse). A guess
// about which word is the remote lets a line point the gate at a decoy repository
// while git pushes elsewhere.
func remoteOf(f []string) (string, error) {
	remote, repo := "", ""
	for i := 1; i < len(f); i++ {
		w := f[i]
		switch {
		case strings.HasPrefix(w, "--repo="):
			repo = strings.TrimPrefix(w, "--repo=")
			if repo == "" {
				return "", fmt.Errorf("the gitpush option %q names no repository, so where the push goes cannot be told", w)
			}
		case w == "--repo":
			if i+1 >= len(f) {
				return "", fmt.Errorf("the gitpush option --repo has no value, so where the push goes cannot be told")
			}
			i++
			repo = f[i]
		case !strings.HasPrefix(w, "-") || w == "-":
			if remote == "" {
				remote = w
			}
		case plainFlags[w] || attachedOption(w) || plainBundle(w):
		default:
			return "", fmt.Errorf("the gitpush option %q is one the gate does not model, so where the push goes cannot be told: name the remote and use plain options (-u, -f, --force-with-lease, --no-verify, --tags, ...)", w)
		}
	}
	if repo != "" {
		if remote != "" {
			return "", fmt.Errorf("the gitpush line names both --repo %q and the remote %q: git lets the positional one win, and the gate refuses rather than follow a precedence it does not need", repo, remote)
		}
		return repo, nil
	}
	return remote, nil
}

func attachedOption(w string) bool {
	for _, p := range attachedFlags {
		if strings.HasPrefix(w, p) {
			return true
		}
	}
	return false
}

// plainBundle is `-` and at least one letter, all of them from plainShorts.
func plainBundle(w string) bool {
	if len(w) < 2 || strings.HasPrefix(w, "--") {
		return false
	}
	for _, c := range w[1:] {
		if !strings.ContainsRune(plainShorts, c) {
			return false
		}
	}
	return true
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

// shortOid is the first seven characters of an object name, for a message. It
// never slices past the end: a refusal that panics on a short or empty name is no
// refusal, and hides which guard fired.
func shortOid(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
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
