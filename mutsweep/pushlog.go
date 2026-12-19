package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// beginSeq numbers the start-line files of this process.
var beginSeq atomic.Uint64

// The push log is the evidence that a commit was NEVER pushed. "Never pushed" is a
// claim about something that did not happen, and the absence of a remote-tracking
// ref is not evidence of it: a --single-branch clone, a push by URL, `branch -dr`
// and `fetch --prune` all leave a pushed commit with no ref (mutate#103, second
// review). So a dropped commit is a draft only when this log, which the gate
// writes, exists, was begun before the commit was made, and no tip it lets
// through reaches the commit. A log that is missing or cannot be read means
// published, so the refusal stands.
//
// The file is in the git common directory, append-only, one line each:
//
//	since <unix time the log was begun>
//	tip <commit id>      (what a push the gate let by names: HEAD, every local
//	                      branch, the source of each refspec; every ref for --all,
//	                      --mirror, --tags or a glob; every ref when none is named,
//	                      as git's configuration then decides what is sent)
//	blind <unix time>    (a push naming something the hook could not expand or
//	                      resolve, or a ref moved earlier in the same line:
//	                      everything made before it counts as published)
//
// The log is created atomically (beginPushLog), so it never exists without its
// `since` line.
//
// A `since` line may repeat (two sessions that both found no log began it): the
// latest counts. The gate is a PreToolUse hook that reads the command text, so
// "what was pushed" is the arguments of the `gitpush`, not a pre-push hook's stdin.
//
// ⚠ It sees only what passed through the gate: a push that did not (a plain `git
// push` in a terminal) is not in it. This is a guard against a mistake, not
// against someone who pushes around the hook.
func pushLogAt(common string) string { return filepath.Join(common, "mutsweep-pushes") }

// maxPushTips bounds how many distinct tips are read: more is UNREAD, which counts
// as published.
const maxPushTips = 2000

var tipID = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

// appendPushLog adds tips to the log of the repository with this common directory,
// beginning it first when it holds nothing. blind adds a `blind` line: a push whose
// commits could not be named.
func appendPushLog(common string, tips []string, blind bool) error {
	if _, err := os.Stat(pushLogAt(common)); err != nil {
		// none yet: begin it. The log is never seen without its start line.
		if err := beginPushLog(common); err != nil {
			return fmt.Errorf("begin the push log: %w", err)
		}
	}
	f, err := os.OpenFile(pushLogAt(common), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open the push log: %w", err)
	}
	defer f.Close()
	var b strings.Builder
	now := time.Now().Unix()
	if blind {
		fmt.Fprintf(&b, "blind %d\n", now)
	}
	for _, tip := range tips {
		fmt.Fprintf(&b, "tip %s\n", tip)
	}
	_, err = f.WriteString(b.String())
	return err
}

// beginPushLog creates the log holding its start line, atomically: the line is
// written to a file of its own, which is then LINKED to the log's name, so the log
// exists with its start line or not at all. A session that finds the name taken by
// another's link is done (the later start line of two is not needed: the log is
// begun). Creating the log empty and writing the line after left a window in which
// another session appended tips first, or a failed write left an empty log, and
// readPushLog then refused it for good (mutate#103, fourth review).
func beginPushLog(common string) error {
	// the name is this process's and this call's: no two sessions share one.
	tmp := filepath.Join(common, fmt.Sprintf("mutsweep-pushes-%d-%d.tmp", os.Getpid(), beginSeq.Add(1)))
	defer os.Remove(tmp)
	err := os.WriteFile(tmp, fmt.Appendf(nil, "since %d\n", time.Now().Unix()), 0o644)
	if err != nil {
		return err
	}
	err = os.Link(tmp, pushLogAt(common))
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	return err
}

// readPushLog is the time before which every commit counts as pushed, and the
// distinct tips in it. That time is the latest `since` or `blind` line: a log begun
// twice by two sessions at once is read as begun at the later, and a push whose
// commits could not be named makes everything made before it published. Anything
// that is not exactly what appendPushLog writes is an error.
func readPushLog(common string) (since int64, tips []string, err error) {
	b, err := os.ReadFile(pushLogAt(common))
	if err != nil {
		return 0, nil, err
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if !strings.HasPrefix(lines[0], "since ") {
		return 0, nil, fmt.Errorf("push log %s does not begin with its start time", pushLogAt(common))
	}
	seen := map[string]bool{}
	for _, l := range lines {
		if kind, n, ok := strings.Cut(l, " "); ok && (kind == "since" || kind == "blind") {
			at, err := strconv.ParseInt(n, 10, 64)
			if err != nil {
				return 0, nil, fmt.Errorf("push log %s: %w", pushLogAt(common), err)
			}
			since = max(since, at)
			continue
		}
		tip, ok := strings.CutPrefix(l, "tip ")
		if !ok || !tipID.MatchString(tip) {
			return 0, nil, fmt.Errorf("push log %s holds a line that is not a tip: %q", pushLogAt(common), l)
		}
		if !seen[tip] {
			seen[tip] = true
			tips = append(tips, tip)
		}
	}
	if len(tips) > maxPushTips {
		return 0, nil, fmt.Errorf("push log %s holds over %d tips", pushLogAt(common), maxPushTips)
	}
	return since, tips, nil
}

// optionsWithAValue are the `git push` options that take the next word as their
// value. A value taken for a refspec only fails to resolve, which is the safe side.
var optionsWithAValue = map[string]bool{"-o": true, "--push-option": true, "--receive-pack": true, "--exec": true, "--repo": true}

// redirection is a shell redirection word: an operator (`>`, `>>`, `<`, `2>&1`,
// `&>`, …) with its target glued on (`</dev/null`) or not (`>` then a file).
var redirection = regexp.MustCompile(`^[0-9]*(<<?|>>?|>&|<&|&>>?)(.*)$`)

// dropRedirections removes the redirections from the words of a command: they are
// the shell's, not arguments of the push (`gitpush origin feature </dev/null` names
// one branch). An operator alone takes the next word as its target.
func dropRedirections(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		m := redirection.FindStringSubmatch(args[i])
		switch {
		case m == nil:
			out = append(out, args[i])
		case m[2] == "":
			i++
		}
	}
	return out
}

// pushSrcs reads the arguments of a `gitpush`: the names of what it pushes (the
// source side of each refspec), whether it pushes every ref (--all, --mirror,
// --tags, a glob), and whether a word has shell syntax the hook cannot expand
// ($VAR, $(…), a backtick, a quote, a brace), so what it names is unknown.
func pushSrcs(args []string) (srcs []string, all, blind bool) {
	args = dropRedirections(args)
	remote := false
	for i := 0; i < len(args); i++ {
		w := args[i]
		switch {
		case strings.ContainsAny(w, "$`\"'(){};<>\\"):
			blind = true
		case w == "--all" || w == "--mirror" || w == "--tags":
			all = true
		case w == "--repo" || strings.HasPrefix(w, "--repo="):
			remote = true
			if w == "--repo" {
				i++
			}
		case optionsWithAValue[w]:
			i++
		case strings.HasPrefix(w, "-"):
		case !remote:
			remote = true
		case w == "tag" && i+1 < len(args):
			i++
			srcs = append(srcs, "refs/tags/"+args[i])
		default:
			src, _, _ := strings.Cut(strings.TrimPrefix(w, "+"), ":")
			switch {
			case src == "":
			case strings.Contains(src, "*"):
				all = true
			default:
				srcs = append(srcs, src)
			}
		}
	}
	return srcs, all, blind
}

// recordPush logs what the push the gate let through names: HEAD, every local
// branch (more than is pushed is the safe side), and the source of each refspec
// given — a tag, a commit id, a branch — resolved here, because the pushed commit
// is not always HEAD and a tag or a raw id leaves no branch and, from a
// single-branch clone or by URL, no tracking ref either. A word that cannot be
// resolved or read is logged as `blind`.
//
// A push that names no refspec sends what git's configuration says
// (`remote.<name>.push`, `remote.<name>.mirror`, `push.default`): the hook does not
// resolve that, so it logs every ref, which is the safe side. refsMoved is a git
// command earlier in the same line that moves refs (`git tag -f`, `git fetch`, …),
// run AFTER the hook read the refs: what a name points at is then unknown, so the
// push is logged as blind.
func recordPush(dir string, args []string, refsMoved bool) error {
	common, err := commonDir(dir)
	if err != nil {
		return err
	}
	srcs, all, blind := pushSrcs(args)
	blind = blind || refsMoved
	all = all || len(srcs) == 0
	revs := []string{"rev-parse", "HEAD", "--branches"}
	if all {
		revs = append(revs, "--all")
	}
	out, err := gitOut(dir, revs...)
	if err != nil {
		return err
	}
	tips := strings.Fields(string(out))
	for _, src := range srcs {
		if strings.HasPrefix(src, "-") {
			blind = true
			continue
		}
		id, err := gitOut(dir, "rev-parse", "--verify", "--quiet", src+"^{commit}")
		if err != nil {
			blind = true
			continue
		}
		tips = append(tips, strings.TrimSpace(string(id)))
	}
	return appendPushLog(common, tips, blind)
}
