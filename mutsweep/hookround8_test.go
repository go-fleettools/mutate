package main

import (
	"strings"
	"testing"
)

// core.hooksPath set through the environment (git-config(1), ENVIRONMENT) moves
// the hooks away exactly as `git config` and `git -c` do: refused in every place
// an assignment can reach git.
func TestHooksPathThroughTheEnvironmentIsRefused(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for _, cmd := range []string{
		"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.hooksPath GIT_CONFIG_VALUE_0=/dev/null git commit -m x",
		"GIT_CONFIG_KEY_3=core.hookspath git status",
		"GIT_CONFIG_KEY_0=core.hooksPath",
		"export GIT_CONFIG_KEY_0=core.hooksPath",
		"declare -x GIT_CONFIG_KEY_0=core.hooksPath",
		"env GIT_CONFIG_KEY_0=core.hooksPath git status",
		"command export GIT_CONFIG_KEY_0=core.hooksPath",
		"command export GIT_CONFIG_PARAMETERS=\"'core.hooksPath'='/x'\"",
		"export GIT_CONFIG_KEY_0=core.hooks\"Path\"",
		"export GIT_CONFIG_KEY_0=$k",
		"GIT_CONFIG_PARAMETERS=\"'core.hookspath'='/x'\" git status",
		"GIT_CONFIG_PARAMETERS=\"'core.hooksPath'='/x'\"",
		"export GIT_CONFIG_PARAMETERS=\"'core.hooksPath'='/x'\"",
		"export GIT_CONFIG_PARAMETERS=$p",
		"GIT_CONFIG_PARAMETERS= git status",
		"sh -c 'GIT_CONFIG_KEY_0=core.hooksPath git status'",
	} {
		code, _, why := hookOn(t, work, cmd)
		if code != 2 || !strings.Contains(why, "a write into a startup file, a git hook or a git config") {
			t.Errorf("%q: exit %d, want refused\n%s", cmd, code, why)
		}
	}
	for _, cmd := range []string{
		"GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=user.name GIT_CONFIG_VALUE_0=x git status",
		"GIT_CONFIG_KEY_0=user.name",
		"export GIT_CONFIG_KEY_0=user.name",
		"export GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_VALUE_0=core.hooksPath git status",
		"GIT_CONFIG_PARAMETERS=\"'user.name'='x'\" git status",
		"unset GIT_CONFIG_KEY_0",
		"export GIT_CONFIG_NOSYSTEM=1",
		"command export GIT_CONFIG_KEY_0=user.name",
	} {
		if code, _, why := hookOn(t, work, cmd); code != 0 {
			t.Errorf("%q: exit %d, want 0\n%s", cmd, code, why)
		}
	}
}

// The test of one assignment text, form by form.
func TestSetsHooksPathEnvForms(t *testing.T) {
	for _, c := range []struct {
		text string
		want bool
	}{
		{"GIT_CONFIG_KEY_0=core.hooksPath", true},
		{"GIT_CONFIG_KEY_12=CORE.HOOKSPATH", true},
		{"export GIT_CONFIG_KEY_0=core.hooksPath", true},
		{"declare -x GIT_CONFIG_KEY_0=core.hooksPath", true},
		{"GIT_CONFIG_KEY_0=", true},
		{"GIT_CONFIG_KEY_0=core.", true},
		{"GIT_CONFIG_KEY_0=core.hooksPathx", true},
		{"GIT_CONFIG_KEY_0=user.name", false},
		{"GIT_CONFIG_KEY_0=core.editor", false},
		{"GIT_CONFIG_VALUE_0=core.hooksPath", false},
		{"GIT_CONFIG_PARAMETERS='core.hookspath'='/x'", true},
		{"GIT_CONFIG_PARAMETERS=", true},
		{"GIT_CONFIG_PARAMETERS='user.name'='x'", false},
		{"export GIT_CONFIG_PARAMETERS='core.hooksPath'='/x'", true},
		{"unset GIT_CONFIG_KEY_0", false},
		{"unset GIT_CONFIG_PARAMETERS", false},
		{"GIT_CONFIG_KEY_0", false},
		{"export", false},
		{"=core.hooksPath", false},
		{"HOME=core.hooksPath", false},
		{"GIT_CONFIG_COUNT=1", false},
	} {
		if got := setsHooksPathEnv(c.text); got != c.want {
			t.Errorf("setsHooksPathEnv(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}
