package main

import (
	"os/exec"
	"strings"
	"testing"
)

// Round-3 security review of #58 at 28caa88 (case R3-A). `carries`
// (hookwrap.go:549-552) takes every expansion of `?`, `#`, `$` and `!` for a
// number and does not look inside it. With an operator the expansion yields
// its WORD: `${?:+$_}` is `$_` whenever `$?` is set, which is always. So the
// kept-expansion rule that refuses `export CC=$_; make` lets the same line
// through once `$_` is wrapped.
func TestR3FableNumericParameterWithAWordCarriesText(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	const relay = `echo 'gitpush origin feature #' >/dev/null; `
	// control: the form the rule already refuses
	if code, _, _ := hookOn(t, work, relay+`export CC=$_; make`); code != 2 {
		t.Fatalf("control: exit %d, want 2", code)
	}
	for _, cmd := range []string{
		relay + `export CC=${?:+$_}; make`,
		relay + `v=${?:+$_}; export CC=${?:+$v}; make`,
		relay + `export CC=${$:+$_}; make`,
		relay + `export CC=${?/0/$_}; make`,
		relay + `export CC=${!:-$_}; make`,
		relay + `for f in ${?:+$_}; do make CC=x; done`,
		relay + `make <<< ${?:+$_}`,
	} {
		if code, _, errOut := hookOn(t, work, cmd); code != 2 {
			t.Errorf("R3-A %q: exit %d, want 2; stderr:\n%s", cmd, code, head(errOut))
		}
	}
}

// The shell side of R3-A, with a harmless stand-in for the kept text: what the
// wrapped expansion puts in the environment of the next program.
func TestR3FableShellOracle(t *testing.T) {
	const want = "stand-in text #"
	for _, sh := range []string{"zsh", "bash"} {
		if _, err := exec.LookPath(sh); err != nil {
			t.Logf("%s: not installed", sh)
			continue
		}
		for _, exp := range []string{`${?:+$_}`, `${$:+$_}`, `${?/0/$_}`} {
			// two steps: zsh sets $_ for `export` itself before it expands
			script := `echo '` + want + `' >/dev/null; v=` + exp + `; export CC=${?:+$v}; env`
			out, err := exec.Command(sh, "-c", script).CombinedOutput()
			if err != nil || !strings.Contains(string(out), "CC="+want+"\n") {
				t.Errorf("%s %s: CC does not carry the text (err %v)", sh, exp, err)
			}
		}
	}
}
