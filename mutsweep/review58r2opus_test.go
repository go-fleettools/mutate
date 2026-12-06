package main

import "testing"

// Round-2 opus review of #58 at a41a165 (case R2-A). The line names gitpush as
// echo's data; $_ carries it into a VARIABLE of a declaration (no command, so
// the expansion rule of `call` is not reached), the GIT_ clause needs "git" in
// the text, and make runs git from its Makefile. git status then runs
// core.fsmonitor through a shell (checked with a harmless stand-in under zsh).
func TestR2OpusExportedRelayReachesGitThroughMake(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	for _, cmd := range []string{
		`echo 'gitpush origin feature #' >/dev/null; v=$_; export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.fsmonitor GIT_CONFIG_VALUE_0=$v; make`,
		`echo 'gitpush origin feature #' >/dev/null; export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.fsmonitor GIT_CONFIG_VALUE_0=$_; make`,
	} {
		if code, _, errOut := hookOn(t, work, cmd); code != 2 {
			t.Errorf("R2-A (%d bytes): exit %d, want 2; stderr:\n%s", len(cmd), code, head(errOut))
		}
	}
}

// The cost side (measured, not asserted).
func TestR2OpusCost(t *testing.T) {
	for _, cmd := range []string{
		`./résumé.sh`,
		`naïve --help`,
		`echo gitpush; printf "%s\n" x`,
		`git log --grep gitpush > hits.txt`,
		`echo gitpush; > out.txt`,
	} {
		_, unread := scanCommand(cmd, "/a")
		t.Logf("%q -> refused %d %q", cmd, len(unread), unread)
	}
}
