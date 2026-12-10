package main

// Security review of go-fleettools/mutate#69 at
// fe91d3e8ca680260e3277ac42880060038780687. Each test states the property the
// spec promises and FAILS on that head.

import (
	"strings"
	"testing"
)

var review69Survivor = []entry{{Line: 10, Verdict: survived, Cond: "n > 100"}}

const review69Trailer = "Mutant-Equivalent: g.go:Check: n > 100: the caller clamps, see g.go:40-44"

// F1. The spec: the trailer sits "in a commit of the pushed range". The gate
// reads base..HEAD whatever the push sends, so a declaration held by a LOCAL
// commit that the refspec leaves behind exempts the survivor while the pushed
// history carries no declaration at all.
func TestReview69SecDeclarationInACommitThatIsNotPushed(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	gitIn(t, work, "commit", "--allow-empty", "-m", "local only", "-m", review69Trailer)
	code, msg, why := hookOn(t, work, "gitpush origin HEAD~1:refs/heads/feature")
	if code != 2 {
		t.Errorf("exit %d, want 2: the survivor is exempted by a trailer of HEAD, a commit `HEAD~1:refs/heads/feature` does not push:\n%s\n%s", code, msg, why)
	}
}

// F2. Same property through a replace ref: `git log` reads the REPLACEMENT's
// message, `git push` sends the ORIGINAL object. The declaration exists on this
// machine only.
func TestReview69SecDeclarationThroughAReplaceRef(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	pushed := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "commit", "--amend", "-m", "a second guard, held too", "-m", review69Trailer)
	forged := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, work, "reset", "--hard", pushed)
	gitIn(t, work, "replace", pushed, forged)
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("exit %d, want 2: commit %s holds no trailer, only its local replacement does:\n%s\n%s", code, pushed, msg, why)
	}
}

// F3. A citation is accepted on its shape alone: a file that does not exist, at
// a line no file has, is a proof.
func TestReview69SecCitationOfAFileThatDoesNotExist(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	gitIn(t, work, "commit", "--allow-empty", "-m", "declare", "-m",
		"Mutant-Equivalent: g.go:Check: n > 100: x.y:1")
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 2 {
		t.Errorf("exit %d, want 2: `x.y:1` cites a file HEAD does not hold:\n%s\n%s", code, msg, why)
	}
}

// F4. The printed exemption does not say WHICH guard: no line. A function with
// the same condition twice (`err != nil`) lets a declaration written for one
// guard answer the other, and the printed line reads the same.
func TestReview69SecThePrintedExemptionNamesItsLine(t *testing.T) {
	t.Setenv(recordsEnv, t.TempDir())
	work := newPushRepo(t)
	panicRecord(t, work, review69Survivor)
	gitIn(t, work, "commit", "--allow-empty", "-m", "declare", "-m", review69Trailer)
	code, msg, why := hookOn(t, work, "gitpush")
	if code != 0 || !strings.Contains(msg, "g.go:10") {
		t.Errorf("exit %d; the exemption printed does not name g.go:10, the guard it exempts:\n%s\n%s", code, msg, why)
	}
}

// F5. The proof is echoed to the user as written: an escape sequence in it
// reaches the terminal (erase-line hides the exemption just printed).
func TestReview69SecControlBytesOfAProofAreNotEchoed(t *testing.T) {
	q := parseEquivalents("g.go:Check: n > 100: see g.go:1 \x1b[2K\x1b[1A\x1b[2K")
	proof, found := q.claim("g.go", "Check", "n > 100")
	if !found || strings.ContainsRune(proof, 0x1b) {
		t.Errorf("found = %v, proof = %q: an ESC byte of the commit message is kept in what the gate prints", found, proof)
	}
}
