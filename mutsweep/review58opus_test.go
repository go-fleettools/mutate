package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// Round-9 opus review of #58 at f1187cf: each case is a command line that runs
// gitpush on the unswept repository `work` and must be judged or refused.
func TestOpusR9SpellingsTheShellRuns(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	if code, _, _ := hookOn(t, work, "gitpush origin feature"); code != 2 {
		t.Fatalf("control: bare push exits %d, want 2", code)
	}
	for _, c := range []struct{ name, cmd string }{
		// zsh FILENAME GENERATION: `[!...]` negates and `[[:class:]]` is a POSIX
		// class; Go's filepath.Match knows neither, so line 795 and globSpells
		// answer "no match" for a glob that zsh expands to .../gitpush.
		{"glob [!x]", "~/.local/bin/gitpus[!x] origin feature"},
		{"glob [[:alpha:]]", "~/.local/bin/gitpus[[:alpha:]] origin feature"},
		{"glob [!x] behind sh -c", "sh -c '~/.local/bin/gitpus[!x] origin feature'"},
		// APFS (case-insensitive, the default volume of this machine) resolves
		// U+017F LATIN SMALL LETTER LONG S to `s`: `command -v gitpuſh` answers
		// ~/.local/bin/gitpuſh. hasToken compares 7-byte windows, so the 8-byte
		// spelling never matches.
		{"long s", "gitpuſh origin feature"},
		{"long s abs", "~/.local/bin/gitpuſh origin feature"},
		// earlier rounds, re-checked at this head
		{"R6 HIGH1 eval ansi-c script", "eval $'echo \\x67itpush origin feature > p.sh; sh p.sh'"},
		{"R6 MED2 brace", "git remote add gitp ../origin.git; gitp{ush,} feature"},
		{"R7 HIGH2 arch hex", "arch -arm64 $'\\x67itpush' origin feature"},
		{"R7 HIGH2 caffeinate octal", "caffeinate $'\\147itpush' origin feature"},
		{"R7 MED3 empty param", "git${x}push origin feature"},
		{"R7 HIGH1 ansi-c then zsh for", "$'\\x67itpush' origin feature; for x (a b) echo $x"},
	} {
		code, _, why := hookOn(t, work, c.cmd)
		if code != 2 {
			t.Errorf("%s: %q: exit %d, want 2\n%s", c.name, c.cmd, code, why)
		}
	}
	parent := filepath.Dir(work)
	if code, _, why := hookOn(t, parent, "~+/"+filepath.Base(work)+"; gitpush origin feature"); code != 2 {
		t.Errorf("R6 LOW3 ~+ autoCD from %s: exit %d\n%s", parent, code, why)
	}
}

// Ordinary fleet commands with no mention of the push stay silent in an
// unswept repository: a refusal there is a deadlock.
func TestOpusR9OrdinaryCommandsStaySilent(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for _, c := range []string{
		"go test ./...",
		"go test ./... > out.txt 2>&1",
		"go vet ./... && go build ./...",
		"brief -n 40 -- go test ./...",
		"gotest -run TestX ./mutsweep/",
		"offload test ./...",
		"offload --host offload-ccdps test ./mutsweep/",
		"buildscan .",
		"git diff origin/main...HEAD -- mutsweep/hook.go",
		"git log --format=%B main..HEAD > log.txt",
		"cat go.mod",
		"ls -la",
		"agentsync claim --note x go-fleettools/mutate",
		"ghget repos/go-fleettools/mutate/pulls/58 --field head.sha",
		"mutsweep -dir . -run-in . -only g.go:10",
	} {
		code, out, errb := hookOn(t, work, c)
		if code != 0 || strings.Contains(out, "deny") {
			t.Errorf("%q: exit %d\nstdout %s\nstderr %s", c, code, out, errb)
		}
	}
}
