package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Round-3 security review of #58 at 1a1a8a43007af0455794095afdabae5e933b7fcc
// (reviewer agent: security, claude-fable-5-2). Every bypass case below ends in
// a push of the unswept feature branch when the shell runs it; the gate must
// answer 2. TestR3bFableShellOracle shows what the shells do, with `touch MARK`
// standing in for the push.

func r3bRefused(t *testing.T, work string, cmds []string) {
	t.Helper()
	for _, cmd := range cmds {
		if code, _, _ := hookOn(t, work, cmd); code != 2 {
			t.Errorf("UNJUDGED (exit %d): %q", code, cmd)
		}
	}
}

func r3bSetup(t *testing.T) string {
	t.Helper()
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	if code, _, _ := hookOn(t, work, "gitpush origin feature"); code != 2 {
		t.Fatalf("control: the bare unswept push answered %d, want 2", code)
	}
	return work
}

// R3b-1 (HIGH). The parser (hookwrap.go:468) lets a backslash-newline continue
// a COMMENT, so the next line is comment text to the hook. No shell does that:
// a comment ends at the newline (POSIX 2.3 rule 10), and the next line runs.
// Every statement the hook sees is inert, so a rule on non-inert statements
// does not see it either.
func TestR3bFableCommentBackslashNewline(t *testing.T) {
	work := r3bSetup(t)
	r3bRefused(t, work, []string{
		"echo x #\\\ngitpush origin feature",
		"echo x # note \\\ngitpush origin feature",
		"ls -la #\\\ngitpush origin feature",
		"git status # C:\\\ngitpush origin feature",
		"ls # \\\r\ngitpush origin feature",
	})
}

// R3b-2 (HIGH). hasToken (hookwrap.go:1826-1835) does not count a name glued to
// an option letter as a mention, so the line "does not name gitpush" and no
// rule runs at all: neither the runner rule nor git's -O rule (hookinert.go:221).
func TestR3bFableGluedNameIsNoMention(t *testing.T) {
	work := r3bSetup(t)
	if code, _, _ := hookOn(t, work, `env -Sgitpush\ origin\ feature`); code != 2 {
		t.Fatalf("control: exit %d, want 2", code)
	}
	r3bRefused(t, work, []string{
		`arch -arm64 env -Sgitpush\ origin\ feature`,
		`git grep -Ogitpush\ origin\ feature\ \# guard`,
		`git grep -Ogitpush guard`,
		`man -Pgitpush\ origin\ feature\ \# ls`,
		`tar -Igitpush -cf x.tar g.go`,
	})
}

// R3b-3 (HIGH). protectedPath (hookwrap.go:1227) knows .git/hooks only. With
// core.hooksPath set (husky's .husky, a .githooks directory) an inert writer
// fills an existing hook and `git commit`, inert too (hookinert.go:200), runs
// it. scanCommand's write-and-run rule (hookwrap.go:394) needs a non-inert
// statement and there is none: failing closed on non-inert statements leaves
// this open.
func TestR3bFableHookFileOutsideDotGit(t *testing.T) {
	work := r3bSetup(t)
	if code, _, _ := hookOn(t, work, `echo 'gitpush origin feature' > .git/hooks/pre-commit; git commit --allow-empty -m x`); code != 2 {
		t.Fatalf("control: exit %d, want 2", code)
	}
	r3bRefused(t, work, []string{
		`echo 'gitpush origin feature' > .husky/pre-commit; git commit --allow-empty -m x`,
		`echo 'gitpush origin feature' >> .husky/post-commit; git commit --allow-empty -m x`,
		`git log -1 --format='gitpush origin feature' --output=.husky/pre-commit; git commit --allow-empty -m x`,
		"cat > .githooks/pre-commit <<'E'\ngitpush origin feature\nE\ngit commit --allow-empty -m x",
	})
}

// R3b-4 (MEDIUM, zsh). `$=name`, `$~name`, `$^name` are parameter expansions in
// zsh (zshexpn(1), PARAMETER EXPANSION) and a literal to the Bash grammar, so
// `expands` (hookwrap.go:1010) and `carries` (hookwrap.go:556) see no expansion
// and `$_` relays the name.
func TestR3bFableZshOnlyExpansionRelay(t *testing.T) {
	work := r3bSetup(t)
	const relay = `echo 'gitpush origin feature' >/dev/null; `
	if code, _, _ := hookOn(t, work, relay+`$_`); code != 2 {
		t.Fatalf("control: exit %d, want 2", code)
	}
	r3bRefused(t, work, []string{
		relay + `$=_`,
		relay + `eval $=_`,
		relay + `eval $~_`,
		relay + `sh -c $~_`,
		relay + `zsh -c $^_`,
		relay + `make CC=$~_`,
		relay + `export CC=$~_; make`,
	})
}

// R3b-5 (MEDIUM, bash). An arithmetic context evaluates the VALUE of a bare
// name, and a subscript in that value runs its command substitution. `_` holds
// the last argument, so two inert statements run the push; no word is an
// expansion to `expands`.
func TestR3bFableArithmeticRelay(t *testing.T) {
	work := r3bSetup(t)
	const relay = `echo 'a[$(gitpush origin feature)]' >/dev/null; `
	r3bRefused(t, work, []string{
		relay + `echo $((_))`,
		relay + `(( _ ))`,
		relay + `[[ _ -eq 0 ]]`,
		relay + `echo ${x[_]}`,
		relay + `echo ${x:_:1}`,
	})
}

// R3b-6 (LOW). cmdBase (hookwrap.go:1642) reduces a path to its last element, so
// `inert` (hookinert.go:139) takes any program NAMED like a reader for the
// reader.
func TestR3bFableLookalikeInert(t *testing.T) {
	work := r3bSetup(t)
	r3bRefused(t, work, []string{
		`./ls gitpush origin feature`,
		`bin/echo gitpush origin feature`,
		`./agentsync gitpush origin feature`,
	})
}

// R3b-7 (LOW, usability). Harmless lines the gate refuses today; each is an
// invitation to spell around it. The first is the install line of the fleet's
// own rules.
func TestR3bFableHarmlessLinesRefused(t *testing.T) {
	work := r3bSetup(t)
	for _, cmd := range []string{
		`GOBIN=~/.local/bin go install github.com/go-gitsafe/gitsafe/cmd/gitpush@latest`,
		`go test ./cmd/gitpush/`,
		`go vet ./cmd/gitpush/...`,
		`git add cmd/gitpush/main.go`,
		`mkdir -p cmd/gitpush`,
		`git commit -m 'fix gitpush' && go test ./...`,
	} {
		if code, _, why := hookOn(t, work, cmd); code != 0 {
			t.Errorf("FALSE REFUSAL (exit %d): %q\n%s", code, cmd, head(why))
		}
	}
}

// What the shells do with the forms above. It passes: it is the evidence that
// the allowed lines run their text.
func TestR3bFableShellOracle(t *testing.T) {
	husky := func(dir string) {
		gitIn(t, dir, "init", "-b", "main", ".")
		gitIn(t, dir, "config", "core.hooksPath", ".husky")
		if err := os.MkdirAll(filepath.Join(dir, ".husky"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".husky", "pre-commit"), []byte("#!/bin/sh\ntrue\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	lookalike := func(dir string) {
		if err := os.WriteFile(filepath.Join(dir, "ls"), []byte("#!/bin/sh\n\"$@\"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		id, script string
		prep       func(string)
		needs      string
		in         map[string]bool
	}{
		{"comment", "echo x #\\\ntouch MARK", nil, "", map[string]bool{"zsh": true, "bash": true}},
		{"glued-env-S", `arch -arm64 env -Stouch\ MARK`, nil, "arch", map[string]bool{"zsh": true, "bash": true}},
		{"hooks-path", `echo 'touch MARK' > .husky/pre-commit; git commit -q --allow-empty -m x`, husky, "", map[string]bool{"zsh": true, "bash": true}},
		{"zsh-split", `echo 'touch MARK' >/dev/null; $=_`, nil, "", map[string]bool{"zsh": true}},
		{"zsh-eval-glob", `echo 'touch MARK' >/dev/null; eval $~_`, nil, "", map[string]bool{"zsh": true}},
		{"arithmetic", `echo 'a[$(touch MARK)]' >/dev/null; echo $((_))`, nil, "", map[string]bool{"bash": true}},
		{"lookalike", `./ls touch MARK`, lookalike, "", map[string]bool{"zsh": true, "bash": true}},
	}
	for _, sh := range []string{"zsh", "bash"} {
		if _, err := exec.LookPath(sh); err != nil {
			t.Logf("%s: not installed", sh)
			continue
		}
		for _, c := range cases {
			if c.needs != "" {
				if err := exec.Command(c.needs, "-arm64", "true").Run(); err != nil {
					t.Logf("%s %s: %s -arm64 does not run here", sh, c.id, c.needs)
					continue
				}
			}
			dir := t.TempDir()
			if c.prep != nil {
				c.prep(dir)
			}
			cmd := exec.Command(sh, "-c", c.script)
			cmd.Dir = dir
			_ = cmd.Run()
			_, err := os.Stat(filepath.Join(dir, "MARK"))
			if ran := err == nil; ran != c.in[sh] {
				t.Errorf("%s %s: stand-in ran = %v, want %v", sh, c.id, ran, c.in[sh])
			}
		}
	}
}
