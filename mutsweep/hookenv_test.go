package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// GIT_*, HOME= and XDG_CONFIG_HOME= redirect git's config, hooks and remotes,
// which the gate does not read: a push that carries one, by ANY spelling, is
// refused as unreadable. The same word after `export`/`declare -x`/`env` used to
// go unseen.
func TestGitEnvIsSeenInEveryForm(t *testing.T) {
	for cmd, want := range map[string]string{
		"GIT_DIR=/x gitpush origin b":                 "GIT_DIR=/x",
		"HOME=/x gitpush origin b":                    "HOME=/x",
		"XDG_CONFIG_HOME=/x gitpush origin b":         "XDG_CONFIG_HOME=/x",
		"env GIT_DIR=/x gitpush origin b":             "GIT_DIR=/x",
		"env -i HOME=/x gitpush origin b":             "unset PATH HOME=/x",
		"brief -n 9 -- env GIT_SSH_COMMAND=x gitpush": "GIT_SSH_COMMAND=x",
		"export GIT_DIR=/x; gitpush origin b":         "GIT_DIR=/x",
		"export -n A=1 GIT_DIR=/x && gitpush":         "GIT_DIR=/x",
		"declare -x HOME=/x; gitpush":                 "HOME=/x",
		"typeset -x XDG_CONFIG_HOME=/x; gitpush":      "XDG_CONFIG_HOME=/x",
		"readonly GIT_DIR=/x; gitpush":                "GIT_DIR=/x",
		"GIT_DIR=/x; gitpush":                         "GIT_DIR=/x",
		"export A=1; GIT_DIR=/x gitpush":              "GIT_DIR=/x",
		"export GIT_DIR=/x; cd /r && gitpush":         "GIT_DIR=/x",
	} {
		got := pushesIn(cmd, "/a")
		if len(got) != 1 || got[0].gitEnv != want {
			t.Errorf("%q: %+v, want gitEnv %q", cmd, got, want)
		}
	}
	// Not git's environment, or not set for the push: nothing to refuse.
	for _, cmd := range []string{
		"FOO=1 gitpush", "HOMEX=1 gitpush", "export FOO=1; gitpush", "declare -x A=1; gitpush",
		"GIT_DIR=/x ls; gitpush", "echo GIT_DIR=/x; gitpush", "env FOO=1 gitpush",
	} {
		if got := pushesIn(cmd, "/a"); len(got) != 1 || got[0].gitEnv != "" {
			t.Errorf("%q: %+v, want no gitEnv", cmd, got)
		}
	}
}

func TestAPushWithGitEnvIsRefusedByTheHook(t *testing.T) {
	for _, cmd := range []string{
		"GIT_DIR=/x gitpush origin b",
		"env HOME=/x gitpush origin b",
		"export GIT_DIR=/x; gitpush origin b",
		"declare -x XDG_CONFIG_HOME=/x && gitpush origin b",
		"MUTSWEEP_SKIP=1 GIT_DIR=/x gitpush origin b", // the waiver does not reach it
	} {
		b, _ := json.Marshal(map[string]any{"tool_name": "Bash", "cwd": "/",
			"tool_input": map[string]string{"command": cmd}})
		var out, errOut bytes.Buffer
		code := hookMain(bytes.NewReader(b), &out, &errOut)
		if code != 2 || !strings.Contains(errOut.String(), "a push the hook cannot read") || !strings.Contains(errOut.String(), "git reads these") {
			t.Errorf("%q: exit %d\n%s", cmd, code, errOut.String())
		}
	}
}
