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
//	tip <commit id>      (every local branch tip, and HEAD, when the gate let a push by)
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
// beginning it first when it holds nothing.
func appendPushLog(common string, tips []string) error {
	_, serr := os.Stat(pushLogAt(common))
	f, err := os.OpenFile(pushLogAt(common), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	var b strings.Builder
	if serr != nil { // none yet (or none readable: a second start line is read as damage)
		fmt.Fprintf(&b, "since %d\n", time.Now().Unix())
	}
	for _, tip := range tips {
		fmt.Fprintf(&b, "tip %s\n", tip)
	}
	_, err = f.WriteString(b.String())
	return err
}

// readPushLog is the time the log was begun and the distinct tips in it. Anything
// that is not exactly what appendPushLog writes is an error.
func readPushLog(common string) (since int64, tips []string, err error) {
	b, err := os.ReadFile(pushLogAt(common))
	if err != nil {
		return 0, nil, err
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	first, ok := strings.CutPrefix(lines[0], "since ")
	if !ok {
		return 0, nil, fmt.Errorf("push log %s does not begin with its start time", pushLogAt(common))
	}
	if since, err = strconv.ParseInt(first, 10, 64); err != nil {
		return 0, nil, fmt.Errorf("push log %s: %w", pushLogAt(common), err)
	}
	seen := map[string]bool{}
	for _, l := range lines[1:] {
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

// recordPush logs the tips of the repository at dir: HEAD and every local branch,
// because the push may name any of them. More than what is pushed is the safe side.
func recordPush(dir string) error {
	common, err := commonDir(dir)
	if err != nil {
		return err
	}
	tips, err := gitOut(dir, "rev-parse", "HEAD", "--branches")
	if err != nil {
		return err
	}
	return appendPushLog(common, strings.Fields(string(tips)))
}
