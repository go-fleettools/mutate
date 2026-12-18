package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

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
//	                      --mirror, --tags or a glob)
//	blind <unix time>    (a push naming something the hook could not expand or
//	                      resolve: everything made before it counts as published)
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
	_, serr := os.Stat(pushLogAt(common))
	f, err := os.OpenFile(pushLogAt(common), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	var b strings.Builder
	now := time.Now().Unix()
	if serr != nil { // none yet. Two sessions that both find none each write a start line: read as the later
		fmt.Fprintf(&b, "since %d\n", now)
	}
	if blind {
		fmt.Fprintf(&b, "blind %d\n", now)
	}
	for _, tip := range tips {
		fmt.Fprintf(&b, "tip %s\n", tip)
	}
	_, err = f.WriteString(b.String())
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

// pushSrcs reads the arguments of a `gitpush`: the names of what it pushes (the
// source side of each refspec), whether it pushes every ref (--all, --mirror,
// --tags, a glob), and whether a word has shell syntax the hook cannot expand
// ($VAR, $(…), a backtick, a quote, a brace), so what it names is unknown.
func pushSrcs(args []string) (srcs []string, all, blind bool) {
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
func recordPush(dir string, args []string) error {
	common, err := commonDir(dir)
	if err != nil {
		return err
	}
	srcs, all, blind := pushSrcs(args)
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
