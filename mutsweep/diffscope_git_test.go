package main

import (
	"errors"
	"strings"
	"testing"
)

// diffscope.go: where git cannot answer, -diff refuses and says so; it never
// reads a failed answer as "nothing changed".
func TestADiffGitCannotAnswerIsRefused(t *testing.T) {
	work := diffRepo(t)
	resolve := func() error { _, err := resolveDiff(work, "HEAD~1"); return err }
	apply := func() error {
		_, err := applyDiff(config{scope: &diffScope{root: work, base: "HEAD~1"}}, []guard{{file: "g.go", line: 1}})
		return err
	}
	cases := []struct {
		name string
		fail func(a []string) bool
		call func() error
	}{
		{"the prefix", func(a []string) bool { return a[0] == "rev-parse" && a[1] == "--show-prefix" }, resolve},
		{"HEAD", func(a []string) bool { return a[0] == "rev-parse" && a[len(a)-1] == "HEAD^{commit}" }, resolve},
		{"the status of a file", func(a []string) bool { return a[0] == "status" }, apply},
		{"the diff of a file", func(a []string) bool { return a[0] == "diff" }, apply},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withGit(t, func(args []string) ([]byte, error, bool) {
				if c.fail(args) {
					return nil, errors.New("git failed"), true
				}
				return nil, nil, false
			})
			if err := c.call(); err == nil || !strings.Contains(err.Error(), "git failed") {
				t.Errorf("git could not answer %s and the error was %v", c.name, err)
			}
		})
	}
}
