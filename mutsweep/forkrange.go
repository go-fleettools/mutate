package main

// What a push ADDS, as opposed to how far HEAD is from one named branch.
//
// The first version of the hook judged HEAD against the merge-base with
// origin/HEAD, origin/main or origin/master. On a fork that is the fork's own
// default branch, and a branch cut from the UPSTREAM project's development
// branch is hundreds of commits away from it: every line upstream wrote was
// demanded to be swept (usbarmory/tamago#157: three commits pushed, three
// upstream files demanded).
//
// The range is now the commits a push would add -- those reachable from HEAD
// that no remote-tracking ref of a NETWORK remote already holds -- and the base
// is where they hang off the rest of the history:
//
//	git rev-list --boundary HEAD --not [--exclude=<remote>/<dest>] --remotes=<remote>...
//
// (git-rev-list(1): --not reverses what follows, --remotes=<name> pretends
// every refs/remotes/<name>/ ref is on the command line, --exclude removes the
// refs matching its glob from the NEXT --remotes, --boundary also prints, with
// a leading `-`, the excluded commits the listed ones sit on). The base is the
// boundary commit that no other boundary commit is an ancestor of
// (git-merge-base(1) --independent): with a merge of main into the branch that
// is main's tip, not the old fork point, so main's own lines are not asked for.
//
// The range NARROWS the verdict only when every step of this is certain.
// Otherwise the old rule applies (the merge base with the remote's default branch, as before this range), said:
//   - the destination is not "a configured network remote plus a branch" after
//     the words of the command are read the way a shell would (a URL, a
//     redirection, `-C`, `--repo`, `$var`, a quoted word that is not plain, a
//     remote whose fetch refspec does not fill refs/remotes/<name>/*, `--all`,
//     `--mirror`, a refspec that is not a branch, a detached HEAD);
//   - HEAD's commits are ALL on another remote ref: that ref says they were
//     fetched, not that anyone judged them, so it cannot excuse them;
//   - the commits hang off several independent places of the remote history;
//   - there is a root commit, or more commits than maxRangeCommits.
//
// A remote whose URL is a local path (`git remote add self .`) never vouches
// for anything, and is never a destination that narrows: it is this disk.
//
// The destination is excluded because it is the ref this push overwrites: an
// amended or force-replaced branch is judged from where it left its fork point,
// not from the push before.
//
// ⚠ KNOWN LIMITS, accepted:
//   - A merge of an UNFETCHED upstream still counts the lines it merged: those
//     commits are on no remote ref this clone knows. Fetch first.
//   - A remote-tracking ref is trusted: a stale or hand-made one under a network
//     remote that holds HEAD's commits makes them "already pushed". The old rule
//     had the same weakness (a forged refs/remotes/origin/main silenced it): it
//     is a limit of reading refs, not of this range.
//   - A branch stacked on a pushed branch is judged on its own commits only for
//     coverage. The commits underneath were pushed, which does NOT mean they were
//     judged: a push made with plain git or under the gate's waiver was at most
//     shown. (Partial vouching narrows: g.go,h.go becomes h.go.)
//   - Whatever a refusal the commits DELETE needs is read (judgeRemoved) exactly
//     as v0.21.3 read it: against the merge base of HEAD with origin/HEAD,
//     origin/main or origin/master, run FIRST, with no remote name, refspec,
//     pushurl, voucher or deadline able to change it; with none the push is
//     refused. A vouching server narrows only which added lines are judged for
//     COVERAGE. Retargeting origin itself, or `remote set-head origin`, moves
//     that base as it did in v0.21.3: a stated limit, not fixed here.
//   - At most maxVouchRemotes (20) remotes are asked, at most maxVouchConcurrent
//     (8) at once, within vouchBudget; children die with the deadline. A remote
//     with remote.<n>.proxy or .vcs set, or any http.proxy, is not asked. A proxy
//     set only through the environment is a stated limit (coverage only).
//   - ANY other remote the pusher configures, a second PUBLIC fork they own
//     included, can narrow the COVERAGE range once it advertises the commits
//     (never removals). The hook names that remote and tip, or says "no voucher",
//     on every path. Only an https:// fetch URL (after insteadOf) vouches, with
//     no userinfo, port, query, fragment or escape, on a DNS name of two labels or
//     more ending in letters, outside the private and wildcard-DNS suffixes
//     (realPublicHost; no public-suffix list is consulted). An IP literal in any
//     spelling, a bare hostname, ssh://, git://, http://, file:// and the scp form
//     never vouch, so an intranet upstream never does.
//   - Every push contacts every such remote once (git ls-remote, the user's own
//     transports), within lsRemoteTimeout, shorter than the hook's budget: a remote
//     that does not answer in time simply does not vouch, which judges MORE.
//   - An ssh host alias (git@gh-work:o/r) is not the same address as github.com,
//     and GHE/GitLab path case is kept: two addresses, the safe direction.
//   - Naming the voucher probes at most maxVouchProbe (20) advertised tips, in
//     parallel; the name is a message, the range does not depend on it.
//   - GIT_* assignments before the command (also via export) can carry a push
//     refspec the hook never reads: they make the push "cannot be read".
//   - On the normal path (a merge base exists) the refspec source is not read:
//     `gitpush origin feature` from main is judged on HEAD (pre-existing).
//   - A remote named like another's prefix and sub-path (origin/self at a local
//     URL) matches --remotes=origin: forgery class, not closed.

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// maxRangeCommits bounds the listing: a history with more unpushed commits
// than this is judged by the old rule, said, instead of read whole.
var maxRangeCommits = 10000 // a variable so a test can lower it

// isNetworkURL says whether a remote URL leaves this disk: https, http, ssh, git
// or the scp form user@host:path. A path, `.` or file:// does not. It is a
// variable so the tests, whose remotes are bare repositories in a temporary
// directory, can call an absolute path a network remote.
var isNetworkURL = realNetworkURL

func realNetworkURL(u string) bool {
	for _, p := range []string{"https://", "http://", "ssh://", "git://"} {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	at, colon, slash := strings.Index(u, "@"), strings.Index(u, ":"), strings.Index(u, "/")
	return at > 0 && colon > at+1 && (slash < 0 || slash > colon)
}

// publicHost says whether a remote URL's host is somewhere other than this
// machine or its local network, the only kind of server that may vouch. It is a
// variable so the tests, whose servers are on 127.0.0.1, can say otherwise.
var publicHost = realPublicHost

// notVouchingSuffixes are names that resolve to a machine on a private network,
// or to whatever address the name spells (wildcard DNS), so a "public" host under
// them can be anywhere.
var notVouchingSuffixes = []string{
	"localhost", "local", "lan", "internal", "home.arpa", "localdomain", "docker",
	"intranet", "corp", "home", "test", "example", "invalid",
	"nip.io", "sslip.io", "xip.io", "traefik.me", "localtest.me", "lvh.me",
}

// realPublicHost says whether a remote's fetch URL may vouch for commits. It is
// strict, and it only ever NARROWS coverage (never removals): an https:// URL, no
// userinfo, port, query, fragment or escape, whose host is a DNS name of two or
// more labels ending in letters. No IP literal in any spelling, no single label,
// no private or wildcard-DNS suffix. ssh://, git://, http://, file:// and the scp
// form never vouch. DNS is not consulted, and no public-suffix list is: a public
// name the pusher controls can vouch, an intranet name never does.
func realPublicHost(u string) bool {
	rest, ok := strings.CutPrefix(u, "https://")
	if !ok || strings.ContainsAny(u, "#?%\\ @[]") {
		return false
	}
	// Userinfo (@), port (:), IPv6 ([ ]), query, fragment and escapes are all
	// refused above or by dnsLabel below (a label has no ':'), so the authority
	// IS the host; a second parser's view of it could only disagree, never add.
	auth, _, _ := strings.Cut(rest, "/")
	h := strings.TrimSuffix(strings.ToLower(auth), ".")
	if len(h) > 253 {
		return false
	}
	labels := strings.Split(h, ".")
	if len(labels) < 2 {
		return false
	}
	for _, l := range labels {
		if !dnsLabel(l) || embedsAddress(l) {
			return false
		}
	}
	for _, c := range labels[len(labels)-1] {
		if c < 'a' || c > 'z' {
			return false
		}
	}
	for _, s := range notVouchingSuffixes {
		if h == s || strings.HasSuffix(h, "."+s) {
			return false
		}
	}
	return true
}

// dnsLabel is a label of letters, digits and hyphens, 1 to 63 long, not starting
// or ending with a hyphen.
func dnsLabel(l string) bool {
	if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
		return false
	}
	for _, c := range l {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// embedsAddress says whether a label spells an address, as wildcard-DNS names do
// (10-0-0-1): digits and hyphens only, with three hyphens or more.
func embedsAddress(l string) bool {
	return strings.Count(l, "-") >= 3 && strings.Trim(l, "0123456789-") == ""
}

// remoteNetwork reads every `remote.<name>.url` in ONE call: configured remote
// names, and whether all their URLs are network URLs.
func remoteNetwork(root string) map[string]bool {
	out, _ := gitOut(root, "config", "--get-regexp", `^remote\..*\.url$`) // no remote: exit 1, no output, an empty map
	nets := map[string]bool{}
	for _, l := range strings.Split(string(out), "\n") {
		key, _, ok := strings.Cut(l, " ")
		if !ok {
			continue
		}
		nets[strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".url")] = false
	}
	// The URLs are read AFTER url.<base>.insteadOf, as forkPoint reads them
	// (git-config(1)): an https spelling a rewrite points back at this disk is a
	// disk. A remote whose URLs git cannot say stays false: not a network remote.
	for name := range nets {
		out, err := gitOut(root, "remote", "get-url", "--all", "--end-of-options", name)
		if err != nil {
			continue
		}
		nets[name] = allNetwork(string(out))
	}
	return nets
}

// allNetwork says whether every URL of a get-url listing is a network URL, and
// there is at least one.
func allNetwork(listing string) bool {
	n := 0
	for _, u := range strings.Split(listing, "\n") {
		if u = strings.TrimSpace(u); u != "" {
			if !isNetworkURL(u) {
				return false
			}
			n++
		}
	}
	return n > 0
}

// expandURL is u after url.<base>.insteadOf (git-config(1)), as git itself reads
// it (git-ls-remote(1) --get-url); u itself when git cannot say.
func expandURL(root, u string) string {
	out, _ := gitOut(root, "ls-remote", "--get-url", "--end-of-options", u) // on error: no output, so u
	if s := strings.TrimSpace(string(out)); s != "" {
		return s
	}
	return u
}

// pushExpandURL is u as a PUSH to it reads it: after url.<base>.pushInsteadOf,
// the longest matching prefix winning (git-config(1): pushInsteadOf is used for
// pushes INSTEAD of insteadOf), else u itself. ok is false when the
// configuration cannot be read whole: the destination then has no known address.
func pushExpandURL(root, u string) (string, bool) {
	out, err := gitOut(root, "config", "--list", "-z")
	if err != nil {
		return u, false
	}
	best, base := 0, ""
	for _, ent := range strings.Split(string(out), "\x00") {
		key, val, _ := strings.Cut(ent, "\n")
		lk := strings.ToLower(key)
		if !strings.HasPrefix(lk, "url.") || !strings.HasSuffix(lk, ".pushinsteadof") {
			continue
		}
		if len(val) > best && strings.HasPrefix(u, val) {
			best, base = len(val), key[len("url."):len(key)-len(".pushinsteadof")]
		}
	}
	return base + u[best:], true // no match: base "" and best 0, which is u itself
}

// shellFields splits a command line the way a shell does: on space, tab and
// newline ONLY. strings.Fields also splits on U+00A0, U+2003, U+3000, U+0085, VT,
// FF and CR, which a shell keeps inside one word, so a line read with it is not
// the line git receives. Every reader of a gitpush line uses this one.
func shellFields(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' })
}

// oddSpace is a rune a shell does not split on but that is whitespace or a
// control character: a word holding one is not read, it is judged.
func oddSpace(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsControl(r)
}

// redirOperator is a redirection operator alone (the target is the next word);
// redirComplete is one whose target is in the word: a descriptor duplication or a
// plain file name holding no character a shell expands (so never `<->`).
//
// Both are WHITELISTS: a word is literal only when every byte is one a shell
// leaves alone in every mode (zsh extendedglob `^` and `#`, `<->`, `=cmd`, `~`,
// brace and bracket expansion all hide behind a blacklist that forgot them).
var (
	redirOperator = regexp.MustCompile(`^(>>?|<|<>|>\||[<>]&)$`)
	redirComplete = regexp.MustCompile(`^([<>]&([0-9]+|-)|(>>?|<|>\|)[A-Za-z0-9._/+@-]+)$`)
	literalWord   = regexp.MustCompile(`^[A-Za-z0-9._/:+@-][A-Za-z0-9._/:+@=-]*$`)
	literalTarget = regexp.MustCompile(`^[A-Za-z0-9._/+@-]+$`)
)

// pushWords reads the words of a gitpush command line the way a shell would,
// as far as that is safe: redirections are dropped, a word wrapped in one pair
// of quotes is unwrapped, and a word still holding anything a shell would
// expand or interpret is a reason to stop, because its value is not its text.
func pushWords(args string) (words []string, bad string) {
	f := shellFields(args)
	for i := 0; i < len(f); i++ {
		w := f[i]
		if strings.IndexFunc(w, oddSpace) >= 0 {
			return nil, fmt.Sprintf("the word %q holds whitespace or a control character a shell does not split on", f[i])
		}
		if len(gitAssignment(w)) > 0 && isAssignment(w) {
			return nil, fmt.Sprintf("the command sets %s, which git reads (a push refspec, an insteadOf) and this gate does not", strings.SplitN(w, "=", 2)[0])
		}
		if op := strings.TrimLeft(w, "0123456789"); strings.HasPrefix(op, "<") || strings.HasPrefix(op, ">") {
			switch {
			case redirOperator.MatchString(op):
				if i+1 >= len(f) || !literalTarget.MatchString(f[i+1]) {
					return nil, fmt.Sprintf("the redirection %s has no plain file name after it", f[i])
				}
				i++ // `> file`, `< file`: the next word is the target
			case redirComplete.MatchString(op):
			default:
				// `<->` and `<1-9>` are zsh numeric globs, not redirections: the
				// shell would hand git file names this gate never read.
				return nil, fmt.Sprintf("the word %s starts with < or > but is no plain redirection, a shell may expand it", f[i])
			}
			continue
		}
		if len(w) >= 2 && (w[0] == '"' || w[0] == '\'') && w[len(w)-1] == w[0] {
			w = w[1 : len(w)-1]
		}
		// `=` is kept only inside a flag (`--force-with-lease=ref`): zsh MAGIC_EQUAL_SUBST
		// expands `=cmd` and `~` after `=` or `:` in any assignment-looking word.
		if w != "" && (!literalWord.MatchString(w) || (!strings.HasPrefix(w, "-") && strings.Contains(w, "=")) || strings.Contains(w, ":=")) {
			return nil, fmt.Sprintf("the word %s is not plain text, a shell may expand it", f[i])
		}
		words = append(words, w)
	}
	return words, ""
}

// safeFlags are the exact option spellings that change neither what is pushed
// nor where, and take no value.
var safeFlags = map[string]bool{
	"-f": true, "--force": true, "-u": true, "--set-upstream": true,
	"-q": true, "--quiet": true, "-v": true, "--verbose": true,
	"--no-verify": true, "--follow-tags": true, "--atomic": true,
	"-n": true, "--dry-run": true, "--force-with-lease": true,
	"--force-if-includes": true, "--no-thin": true, "--thin": true,
	"--progress": true, "--porcelain": true,
}

func safeFlag(w string) bool {
	return safeFlags[w] || strings.HasPrefix(w, "--force-with-lease=") || strings.HasPrefix(w, "--push-option=")
}

// pushPositionals are the words of a gitpush command line that are not options:
// the remote, then the refspecs. A reason instead when the line cannot be read
// or pushes more than one branch.
func pushPositionals(args string) (pos []string, bad string) {
	f, bad := pushWords(args)
	if bad != "" {
		return nil, bad
	}
	for i := 0; i < len(f); i++ {
		switch {
		case f[i] == "--all" || f[i] == "--branches" || f[i] == "--mirror":
			return nil, "`" + f[i] + "` pushes more than one branch"
		case f[i] == "-C" || f[i] == "-c" || f[i] == "--repo" || strings.HasPrefix(f[i], "--repo="):
			return nil, "`" + f[i] + "` changes the repository or the remote this push goes to"
		case f[i] == "-o" || f[i] == "--push-option":
			i++ // the option's value
		case strings.HasPrefix(f[i], "-"):
			// git accepts any unambiguous abbreviation of a long option and bundles
			// short ones (`-fo -o x`), so no list of spellings to refuse can be
			// complete: only these exact, known-harmless spellings are read.
			if !safeFlag(f[i]) {
				return nil, "`" + f[i] + "` is not an option this gate knows to leave the refspecs alone (git reads abbreviations and bundles)"
			}
		default:
			pos = append(pos, f[i])
		}
	}
	return pos, ""
}

// deletesOnly reports whether the gitpush arguments delete remote refs and send
// nothing else, so that there is no commit to judge. Two exact spellings, read
// the way safeFlags are (no abbreviation such as `--del`, no bundle such as
// `-df`): `--delete`/`-d` with an explicit remote and at least one plain
// refspec, or an explicit remote and EVERY refspec of the form `:dst` (empty
// source). A line with any other option (`--all`, `--mirror`, `--tags`, `-C`, an
// unknown flag), a word a shell may expand, or a remote that has a configured
// push refspec or mirror is NOT one: it is judged as before.
//
// Deleting remote refs can only WIDEN a later push's range, never narrow it:
// the range is "commits of HEAD that are on no remote ref" (forkrange.go), and
// git removes the remote-tracking ref of a branch it deletes, so fewer commits
// are held by a remote ref afterwards, hence more are judged.
func deletesOnly(root, args string) bool {
	// A word a shell may expand (or an assignment git reads) returns NO words, so
	// no positional is left and the length test below refuses: that test is the
	// guard, held by TestDeletesOnlyReadsItsWordsDirectly.
	f, _ := pushWords(args)
	del := false
	var pos []string
	for i := 0; i < len(f); i++ {
		switch {
		case f[i] == "--delete" || f[i] == "-d":
			del = true
		case f[i] == "-o" || f[i] == "--push-option":
			i++ // the option's value
		case strings.HasPrefix(f[i], "-"):
			if !safeFlag(f[i]) {
				return false
			}
		default:
			pos = append(pos, f[i])
		}
	}
	if len(pos) < 2 || strings.HasPrefix(pos[0], ":") {
		return false
	}
	for _, spec := range pos[1:] {
		// git splits a refspec at its LAST colon and reads ":/text" as a revision, so
		// outside --delete a deletion is a colon at index 0 then a plain branch name
		// (which holds no colon, so exactly one).
		if spec == "" || del && strings.Contains(spec, ":") ||
			!del && (!strings.HasPrefix(spec, ":") || !isBranchName(root, spec[1:])) {
			return false
		}
	}
	out, err := gitOut(root, "config", "--list", "-z") // an error is read in the return below
	configured := false                                // pos[0] names a remote with a url
	for _, kv := range strings.Split(string(out), "\x00") {
		k, _, _ := strings.Cut(kv, "\n")
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "remote.") && (strings.HasSuffix(lk, ".push") || strings.HasSuffix(lk, ".mirror")) {
			return false
		}
		if len(k) > len("remote.")+len(".url") && strings.EqualFold(k[:len("remote.")], "remote.") &&
			strings.EqualFold(k[len(k)-len(".url"):], ".url") && k[len("remote."):len(k)-len(".url")] == pos[0] {
			configured = true
		}
	}
	return err == nil && configured // a list git could not give whole is not read
}

// destinations names the remote-tracking refs (without refs/remotes/) that a
// push with these gitpush arguments would overwrite. When it cannot, it returns
// no refs and the reason: judge then uses the old base and says why.
func destinations(root, args string) (dests []string, bad string) {
	pos, bad := pushPositionals(args)
	if bad != "" {
		return nil, bad
	}
	branch := ""
	if out, err := gitOut(root, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
		branch = strings.TrimSpace(string(out))
	}
	remote := ""
	if len(pos) > 0 {
		remote, pos = pos[0], pos[1:]
	}
	if remote == "" {
		remote = pushRemote(root, branch)
	}
	net, configured := remoteNetwork(root)[remote]
	switch {
	case !configured || !isBranchName(root, remote):
		return nil, fmt.Sprintf("%q is not a configured remote name", remote)
	case !net:
		return nil, fmt.Sprintf("remote %q is not at a network URL, so it cannot vouch for anything", remote)
	case !fetchesIntoTracking(root, remote):
		return nil, fmt.Sprintf("remote %q does not fetch into refs/remotes/%s/*", remote, remote)
	}
	if len(pos) == 0 && pushConfigured(root, remote) {
		return nil, fmt.Sprintf("remote %q has a push refspec or mirror configured, so what a bare push sends is not known", remote)
	}
	for _, spec := range pos {
		spec = strings.TrimPrefix(spec, "+")
		src, dst, hasDst := strings.Cut(spec, ":")
		if !hasDst {
			dst = spec
		}
		// The range is HEAD's: a refspec that sends another ref is not described by it.
		if src = strings.TrimPrefix(src, "refs/heads/"); src != "HEAD" && (branch == "" || src != branch) {
			return nil, fmt.Sprintf("refspec %q sends %q, not HEAD", spec, src)
		}
		if dst == "HEAD" && branch != "" {
			dst = branch
		}
		dst = strings.TrimPrefix(dst, "refs/heads/")
		if !isBranchName(root, dst) || dst == "HEAD" {
			return nil, fmt.Sprintf("refspec %q does not name a branch", spec)
		}
		dests = append(dests, remote+"/"+dst)
	}
	switch {
	case len(dests) > 0:
		return dests, ""
	case branch == "":
		return nil, "HEAD is detached and no refspec names the destination"
	}
	if t, err := gitOut(root, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{push}"); err == nil {
		if r := strings.TrimSpace(string(t)); strings.HasPrefix(r, remote+"/") {
			return []string{r}, ""
		}
	}
	return []string{remote + "/" + branch}, ""
}

// pushConfigured says whether remote.<remote>.push is set, or remote.<remote>.mirror
// is true: a push with no refspec then sends what that says, not HEAD to its
// namesake. An unreadable answer is no answer: git config exits 1 for no value.
func pushConfigured(root, remote string) bool {
	if out, err := gitOut(root, "config", "--get-all", "remote."+remote+".push"); err == nil && strings.TrimSpace(string(out)) != "" {
		return true
	}
	out, err := gitOut(root, "config", "--bool", "--get", "remote."+remote+".mirror")
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// fetchesIntoTracking reports whether remote's fetch refspec is the usual
// refs/heads/* -> refs/remotes/<remote>/*, which is what makes
// <remote>/<branch> the ref a push to <branch> overwrites.
func fetchesIntoTracking(root, remote string) bool {
	out, _ := gitOut(root, "config", "--get-all", "remote."+remote+".fetch") // none: no output, false
	want := "refs/heads/*:refs/remotes/" + remote + "/*"
	for _, l := range strings.Fields(string(out)) {
		if strings.TrimPrefix(l, "+") == want {
			return true
		}
	}
	return false
}

// isBranchName reports whether name is a branch name git accepts. "@" alone, a
// reflog-style "@{" and a heads/, tags/ or remotes/ prefix are refused: they
// name something else.
func isBranchName(root, name string) bool {
	if name == "@" || strings.Contains(name, "@{") || strings.HasPrefix(name, "refs/") || strings.HasPrefix(name, "-") {
		return false
	}
	for _, p := range []string{"heads/", "tags/", "remotes/"} {
		if strings.HasPrefix(name, p) {
			return false
		}
	}
	_, err := gitOut(root, "check-ref-format", "refs/heads/"+name)
	return err == nil
}

// pushRemote is the remote a bare `gitpush` sends branch to.
func pushRemote(root, branch string) string {
	keys := []string{"remote.pushDefault"}
	if branch != "" {
		keys = []string{"branch." + branch + ".pushRemote", "remote.pushDefault", "branch." + branch + ".remote"}
	}
	for _, k := range keys {
		if out, err := gitOut(root, "config", "--get", k); err == nil {
			if r := strings.TrimSpace(string(out)); r != "" {
				return r
			}
		}
	}
	return "origin"
}

// rangeOf is what pushRange concluded.
type rangeOf struct {
	base string // the commit the push is judged against
	why  string // said when base differs from the old one
	ok   bool   // false: use the old base
	said string // why the old base is used, when the user must be told
}

// pushRange takes the range described at the top of this file. Cases where it
// cannot (a root commit, an unborn HEAD) fall back in silence, as before; the
// others say why.
func pushRange(root string, dests []string, bad string) rangeOf {
	if bad != "" {
		return rangeOf{said: bad}
	}
	args := []string{"rev-list", "--boundary", fmt.Sprintf("--max-count=%d", maxRangeCommits), "HEAD", "--not"}
	nets := 0
	for name, net := range remoteNetwork(root) {
		if !net || !isBranchName(root, name) { // a name that is also a glob would widen the match
			continue
		}
		nets++
		for _, d := range dests {
			args = append(args, "--exclude="+d) // git refuses * ? [ and \ in a ref name: d is its own glob
		}
		args = append(args, "--remotes="+name)
	}
	if nets == 0 {
		return rangeOf{said: "no remote is at a network URL to tell what was already pushed"}
	}
	return readRange(root, args, "a remote ref other than "+strings.Join(dests, ", "))
}

// maxVouchTips bounds the tips one forkPoint call passes to git.
var maxVouchTips = 5000

// maxVouchRemotes bounds the remotes asked to vouch; maxVouchConcurrent the
// ls-remote calls running at once; vouchBudget the time all of them share, so
// the rest of hookBudget stays free. Variables so a test can lower them.
var (
	maxVouchRemotes    = 20
	maxVouchConcurrent = 8
	vouchBudget        = 6 * time.Second
)

// vouchDeadline is the end of the vouching phase of the forkPoint running now;
// zero outside it.
var vouchDeadline time.Time

// vouchBlocked reads the configuration once and returns a test that is true for
// a remote that must not vouch: remote.<n>.proxy or remote.<n>.vcs is set, or a
// proxy is set for every URL (http.proxy) or for one (http.<url>.proxy), name
// resolution is pinned (http.curloptResolve) or certificate checks are not a
// true boolean (http.sslVerify). When the configuration cannot be read whole
// (an error, or a listing over maxGitOut, which the pusher can make) EVERY
// remote is blocked: vouching narrows coverage, so a doubt withholds it.
func vouchBlocked(root string) func(string) bool {
	out, err := gitOut(root, "config", "--list", "-z")
	if err != nil {
		return func(string) bool { return true }
	}
	global := false
	perRemote := map[string]bool{}
	for _, ent := range strings.Split(string(out), "\x00") {
		key, val, hasVal := strings.Cut(ent, "\n") // `-z`: a key with no "=" has no value at all
		key = strings.ToLower(key)
		switch {
		case strings.HasPrefix(key, "remote."):
			rest := key[len("remote."):]
			if i := strings.LastIndex(rest, "."); i > 0 {
				if v := rest[i+1:]; (v == "proxy" || v == "vcs") && val != "" {
					perRemote[rest[:i]] = true
				}
			}
		case key == "http.proxy" && val != "":
			global = true
		case strings.HasPrefix(key, "http.") && strings.HasSuffix(key, ".curloptresolve") && val != "":
			global = true // name resolution pinned to another address
		case strings.HasPrefix(key, "http.") && strings.HasSuffix(key, ".sslverify") && !gitBoolTrue(val, hasVal):
			global = true // certificate checks off, or a value git would not read as a boolean
		case strings.HasPrefix(key, "http.") && strings.HasSuffix(key, ".proxy") && val != "":
			global = true
		}
	}
	return func(name string) bool { return global || perRemote[strings.ToLower(name)] }
}

// gitBoolTrue says whether git reads a configuration value as true, following
// git_parse_maybe_bool and git_parse_int of git's parse.c: a key with no value
// is true; an empty value is false; true/yes/on and false/no/off in any case;
// else an integer as strtoimax(value, &end, 0) reads it, with an optional k, m
// or g (any case) after it, in the range of an int, true when not zero. Anything
// else git refuses ("bad boolean config value"): it is NOT true here, so the
// caller blocks (a reading that is not certain is not a vouching).
func gitBoolTrue(v string, hasValue bool) bool {
	if !hasValue {
		return true
	}
	switch strings.ToLower(v) {
	case "":
		return false
	case "true", "yes", "on":
		return true
	case "false", "no", "off":
		return false
	}
	s := strings.TrimLeft(v, " \t\n\v\f\r") // strtoimax skips leading space
	factor := int64(1)
	if n := len(s); n > 1 {
		switch s[n-1] {
		case 'k', 'K':
			factor, s = 1<<10, s[:n-1]
		case 'm', 'M':
			factor, s = 1<<20, s[:n-1]
		case 'g', 'G':
			factor, s = 1<<30, s[:n-1]
		}
	}
	digits := strings.TrimLeft(s, "+-")
	// Go's base 0 also reads "_" and the 0b and 0o prefixes, which strtoimax does
	// not: such a value is refused, as git refuses it, and an odd sign count too.
	if len(s)-len(digits) > 1 || strings.Contains(s, "_") ||
		len(digits) > 1 && digits[0] == '0' && strings.ContainsRune("bBoO", rune(digits[1])) {
		return false
	}
	n, err := strconv.ParseInt(s, 0, 64)
	if err != nil || n > math.MaxInt32/factor || n < math.MinInt32/factor {
		return false
	}
	return n != 0
}

// lsRemoteTimeout bounds the one network call forkPoint makes per remote. It is
// well inside hookBudget (20 s) so that a remote that does not answer leaves the
// fallback time to run: it does not vouch, which judges more, never less.
var lsRemoteTimeout = 8 * time.Second

// lsRemote lists the commits a remote's SERVER advertises right now, heads and
// tags only. It is a variable so a test can say what a server advertises.
var lsRemote = func(root, remote string) ([]string, error) {
	limit := lsRemoteTimeout
	if !vouchDeadline.IsZero() {
		limit = min(limit, max(time.Until(vouchDeadline), time.Millisecond))
	}
	ctx, cancel := boundCtx(limit)
	defer cancel()
	// --end-of-options: a remote named --refs or -q is a name, not an option.
	cmd := exec.CommandContext(ctx, "git", "-C", root, "ls-remote", "--heads", "--tags", "--end-of-options", remote)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	cmd.WaitDelay = time.Second
	out := &capWriter{max: lsRemoteMax}
	cmd.Stdout = out
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%w (%v)", errDeadline, ctx.Err())
	}
	if out.over {
		return nil, fmt.Errorf("more than %d bytes of output", lsRemoteMax)
	}
	if err != nil {
		return nil, err
	}
	return parseTips(out.buf.Bytes())
}

// lsRemoteMax bounds the bytes read from one `git ls-remote`.
var lsRemoteMax = 8 << 20

// capWriter keeps what is written to it and refuses what passes max, which
// stops the process that writes.
type capWriter struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (w *capWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.max {
		w.over = true
		return 0, errors.New("output over the bound")
	}
	return w.buf.Write(p)
}

// parseTips reads the object names of an ls-remote listing. A name that is not
// 40 or 64 lower-case hex digits, or a line that is not "<name><TAB><ref>", is
// refused: the names reach git's command line.
func parseTips(out []byte) ([]string, error) {
	var tips []string
	for _, l := range strings.Split(string(out), "\n") {
		if l == "" {
			continue
		}
		sha, ref, ok := strings.Cut(l, "\t")
		if !ok || !isObjectName(sha) {
			return nil, fmt.Errorf("unreadable line %.60q", l)
		}
		if !strings.HasSuffix(ref, "^{}") {
			tips = append(tips, sha)
		}
	}
	return tips, nil
}

func isObjectName(s string) bool {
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

// normalURL makes two spellings of one repository address equal: scheme and host
// in lower case, no user, no trailing slash, no .git.
func normalURL(u string) string {
	s, _ := canonURL(u)
	return s
}

// canonURL is normalURL and whether the address could be read with certainty.
// ok is false for what it cannot tell: a port that is not a number, a malformed
// percent-escape, no host, or an scp-form host with no dot (an ssh_config alias,
// which names a machine only ssh_config knows). A caller that compares addresses
// to keep a server from vouching for itself must not vouch with an address that
// is not ok, and must not vouch FOR a destination that is not.
//
// One address, one spelling: the userinfo is cut inside the authority only (an
// "@" in the path is the path's), a port is its number (":0443" is ":443", a
// default port says nothing), the path is percent-decoded and "." and ".."
// segments are resolved, as a server resolves them.
func canonURL(u string) (string, bool) {
	u = strings.TrimSpace(u)
	var host, path string
	ok := true
	if s, rest, found := strings.Cut(u, "://"); found && s != "" {
		auth := rest
		if i := strings.Index(rest, "/"); i >= 0 {
			auth, path = rest[:i], rest[i:]
		}
		if at := strings.LastIndex(auth, "@"); at >= 0 {
			auth = auth[at+1:]
		}
		host = auth
		if c := strings.LastIndex(auth, ":"); c >= 0 && !strings.HasSuffix(auth, "]") {
			host = auth[:c]
			port, err := strconv.Atoi(auth[c+1:])
			if err != nil || port < 0 || port > 65535 || strings.ContainsAny(auth[c+1:], "+-") {
				ok = false
			}
			host = strings.TrimSuffix(host, ".") // github.com.:8443 is github.com:8443
			if p := strconv.Itoa(port); !defaultPort[p] {
				host += ":" + p
			}
		}
	} else if i := strings.IndexAny(u, "/:"); i >= 0 && u[i] == ':' { // host:path, the scp spelling
		host, path = u[:i], u[i+1:]
		if at := strings.LastIndex(host, "@"); at >= 0 {
			host = host[at+1:]
		}
		ok = strings.Contains(strings.TrimSuffix(host, "."), ".")
	} else { // a local path
		return trimDotGit(strings.TrimRight(filepath.ToSlash(filepath.Clean(u)), "/")), true
	}
	// A trailing dot is the same host (realPublicHost drops it too).
	host = strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(host), "."), "www.")
	if host == "ssh.github.com" { // GitHub's ssh over port 443 is github.com
		host = "github.com"
	}
	if host == "" {
		ok = false
	}
	dec, err := url.PathUnescape(path)
	if err != nil {
		dec, ok = path, false
	}
	var segs []string
	for _, s := range strings.Split(dec, "/") {
		switch s {
		case "", ".":
		case "..":
			if len(segs) > 0 {
				segs = segs[:len(segs)-1]
			}
		default:
			segs = append(segs, s)
		}
	}
	path = trimDotGit(strings.Join(segs, "/"))
	if host == "github.com" { // owner and repository are case-blind there
		path = strings.ToLower(path)
	}
	return host + "/" + path, ok
}

// trimDotGit drops one trailing .git, in any case. The case of a path on other
// hosts (GHE, GitLab) is kept: whether it is blind is the host's setting. Taking
// two spellings for one address only WITHHOLDS a voucher (the safe direction);
// keeping them two is the unsafe one, since a destination spelled in another case
// could vouch for itself. They stay two on those hosts (a stated limit).
func trimDotGit(p string) string {
	if n := len(p) - 4; n >= 0 && strings.EqualFold(p[n:], ".git") {
		return p[:n]
	}
	return p
}

// defaultPort is a port that says nothing: the scheme implies it.
var defaultPort = map[string]bool{"22": true, "80": true, "443": true, "9418": true}

// remoteIdentity is every address a remote is reached by, fetch and push, after
// insteadOf and pushInsteadOf, normalised: two names with one address are one remote.
// network says every address the remote is FETCHED from, after insteadOf, is a
// network URL: a remote rewritten to a local path or file:// is a disk. ok is
// false when git could not say: such a remote has no identity, and an empty one
// must never read as "equal to nothing".
func remoteIdentity(root, name string) (ids map[string]bool, network, ok bool) {
	ids, network = map[string]bool{}, true
	for _, flag := range []string{"", "--push"} {
		args := []string{"remote", "get-url", "--all"}
		if flag != "" {
			args = append(args, flag)
		}
		out, err := gitOut(root, append(args, "--end-of-options", name)...)
		if err != nil {
			return nil, false, false
		}
		for _, u := range strings.Split(string(out), "\n") {
			if u = strings.TrimSpace(u); u != "" {
				id, canon := canonURL(u)
				if !canon { // an address that cannot be told apart is no identity
					return nil, false, false
				}
				ids[id] = true
				network = network && (flag != "" || (isNetworkURL(u) && publicHost(u)))
			}
		}
	}
	return ids, network, true
}

// forkPoint is the range of a branch with no merge base with the default branch,
// read for the coverage of ADDED lines only. What vouches is what ANOTHER repository's server
// advertises right now (git ls-remote), never a remote-tracking ref (the pusher
// writes those) and never the repository the push goes to, under any name: a
// remote whose normalised address, fetch or push, equals one of the destination's
// is the destination. The range is HEAD's commits that no advertised tip holds,
// so its fork point is an ancestor of a tip a server shows. With none, it is not
// ok and the refusal stands.
func forkPoint(root, remote string) rangeOf {
	nets := remoteNetwork(root)
	// A URL given instead of a name is its own address, spelled as given, as
	// url.<base>.insteadOf rewrites it for a fetch and as url.<base>.pushInsteadOf
	// rewrites it for the push, which it takes over (git-config(1)). Every
	// spelling must be one this gate can read, or no server vouches.
	dest := map[string]bool{}
	if _, configured := nets[remote]; !configured {
		pushed, readable := pushExpandURL(root, remote)
		// The spelling as given is read only when it is itself an address: an
		// alias such as gh:me/fork is rewritten, and what counts is what it becomes.
		if id, canon := canonURL(remote); canon {
			dest[id] = true
		}
		for _, sp := range []string{expandURL(root, remote), pushed} {
			if readable && sp == remote && sp != expandURL(root, remote) {
				continue // no pushInsteadOf rule matched: the fetch spelling above is the one
			}
			id, canon := canonURL(sp)
			if !canon || !readable {
				return rangeOf{said: fmt.Sprintf("the address of the destination %s cannot be read with certainty, so no other remote can be told from it", remote)}
			}
			dest[id] = true
		}
	}
	if _, configured := nets[remote]; configured {
		ids, _, ok := remoteIdentity(root, remote)
		if !ok {
			return rangeOf{said: fmt.Sprintf("the address of the destination %s cannot be read, so no other remote can be told from it", remote)}
		}
		dest = ids
	}
	said := "no other repository (by address, not by name) is a remote of this clone"
	var names []string
	for name, net := range nets {
		if !net || name == remote || !isBranchName(root, name) {
			continue
		}
		ids, network, ok := remoteIdentity(root, name)
		if !ok || !network { // unreadable, or a disk behind insteadOf: not another server
			continue
		}
		same := false
		for id := range ids {
			same = same || dest[id]
		}
		if !same {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	// Vouching only narrows the coverage of ADDED lines: a remote reached through
	// a proxy or an external helper is not asked, because what answers there is
	// not what the address says.
	if blocked := vouchBlocked(root); blocked != nil {
		kept := names[:0]
		for _, n := range names {
			if !blocked(n) {
				kept = append(kept, n)
			}
		}
		names = kept
	}
	if len(names) > maxVouchRemotes {
		said = fmt.Sprintf("%d remotes could vouch, only the first %d (by name) are asked", len(names), maxVouchRemotes)
		names = names[:maxVouchRemotes]
	}
	// One sub-deadline for all of them, at most maxVouchConcurrent at once, each a
	// child killed with its context: none outlives the hook, and a killed hook lets
	// the push through.
	vouchDeadline = time.Now().Add(vouchBudget)
	defer func() { vouchDeadline = time.Time{} }()
	type listing struct {
		tips []string
		err  error
	}
	got := make([]listing, len(names))
	var wg sync.WaitGroup
	sem := make(chan struct{}, maxVouchConcurrent)
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			got[i].tips, got[i].err = lsRemote(root, name)
		}()
	}
	wg.Wait()
	var tips, owner, slow []string
	for i, name := range names {
		if err := got[i].err; err != nil {
			if errors.Is(err, errDeadline) {
				slow = append(slow, name)
			}
			said = fmt.Sprintf("git ls-remote %s failed: %v", name, err)
			continue
		}
		for _, tip := range got[i].tips {
			tips, owner = append(tips, tip), append(owner, name)
		}
		said = "no other remote advertises a commit this clone holds"
	}
	// A remote that did not answer in time does not vouch: the others still do, or
	// the old base stands, which judges more. Only the whole deadline refuses.
	if len(slow) > 0 && len(tips) == 0 {
		said = fmt.Sprintf("deadline: git ls-remote %s did not answer in time (the whole judgement has %v)", strings.Join(slow, ", "), hookBudget)
	}
	if len(tips) == 0 || len(tips) > maxVouchTips {
		return rangeOf{said: said}
	}
	// --ignore-missing: a tip whose object is not here vouches for nothing.
	args := append([]string{"rev-list", "--boundary", "--ignore-missing", fmt.Sprintf("--max-count=%d", maxRangeCommits), "HEAD", "--not"}, tips...)
	rg := readRange(root, args, "a server-advertised tip")
	if !rg.ok && rg.said == "" {
		rg.said = said
	}
	if rg.ok {
		rg.why += "; vouched by " + voucher(root, rg.base, tips, owner)
	}
	return rg
}

// maxVouchProbe bounds the advertised tips voucher tests: at most this many git
// processes, run at once.
var maxVouchProbe = 20

// voucher names the remote and the advertised tip that hold base, for the
// message: the first tip (lowest index, so the answer does not depend on timing)
// that has it as an ancestor (git-merge-base(1) --is-ancestor). A tip whose
// object is not here, or past the bound, is no name.
func voucher(root, base string, tips, owner []string) string {
	n := min(len(tips), max(maxVouchProbe, 0))
	holds := make([]bool, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := gitOut(root, "merge-base", "--is-ancestor", base, tips[i])
			holds[i] = err == nil
		}()
	}
	wg.Wait()
	for i, ok := range holds {
		if ok {
			return "remote " + owner[i] + ", tip " + tips[i][:10]
		}
	}
	return "remote " + owner[0] + " (or another that answered)"
}

// destRemote is the remote the gitpush arguments send to.
func destRemote(root, args string) string {
	if pos, _ := pushPositionals(args); len(pos) > 0 {
		return pos[0]
	}
	branch := ""
	if out, err := gitOut(root, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
		branch = strings.TrimSpace(string(out))
	}
	return pushRemote(root, branch)
}

// readRange runs the rev-list of a range and reads the base the commits hang off.
// held names what holds the commits that are left out, for the message.
func readRange(root string, args []string, held string) rangeOf {
	out, err := gitOut(root, args...)
	if err != nil {
		return rangeOf{}
	}
	var commits int
	var boundary []string
	for _, l := range strings.Fields(string(out)) {
		if strings.HasPrefix(l, "-") {
			boundary = append(boundary, l[1:])
		} else {
			commits++
		}
	}
	switch {
	case commits == 0:
		return rangeOf{said: "every commit of HEAD is on " + held + ", which says it was fetched, not that it was judged"}
	case commits >= maxRangeCommits:
		return rangeOf{said: fmt.Sprintf("%d or more commits are not on any remote ref", maxRangeCommits)}
	case len(boundary) == 0:
		return rangeOf{} // a root commit: nothing to hang the range on
	}
	// An error leaves tops empty: no one base, the same answer as several.
	tops, _ := gitOut(root, append([]string{"merge-base", "--independent"}, boundary...)...)
	if t := strings.Fields(string(tops)); len(t) != 1 {
		return rangeOf{said: fmt.Sprintf("the %d commit(s) hang off %d unrelated points of the remote history", commits, len(t))}
	}
	base := strings.TrimSpace(string(tops))
	short := base
	if len(short) > 10 {
		short = short[:10]
	}
	return rangeOf{ok: true, base: base, why: fmt.Sprintf("judging the %d commit(s) of HEAD that no %s holds, against %s",
		commits, strings.TrimPrefix(held, "a "), short)}
}
