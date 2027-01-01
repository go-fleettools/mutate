package main

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The invariant at the top of ledger.go, asked of the cases the five review rounds
// of #57 cited and of the two refusals of pushes that removed nothing (go-zpkg
// zpkb, go-authn harden). Every case files its entries with the real noteBranch.

// ciSweep files every refusal of src (the text of file) as asked by a sweep.
func ciSweep(t *testing.T, work, file, src string) {
	t.Helper()
	fns, err := funcsOf(".", path.Base(file), []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var rs []result
	for _, fn := range fns {
		for _, r := range fn.refs {
			rs = append(rs, result{guard: guard{file: path.Base(file), line: r.line, cond: r.cond}, verdict: survived})
		}
	}
	if len(rs) == 0 {
		t.Fatalf("no refusal in %s", file)
	}
	if err := noteBranch(filepath.Join(work, filepath.FromSlash(file)), []byte(src), rs); err != nil {
		t.Fatal(err)
	}
}

// ciClean files the record of a full sweep of src that nothing survived.
func ciClean(t *testing.T, file, src string) {
	t.Helper()
	all, err := guardsIn(".", path.Base(file), []byte(src), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := storeRecord(record{SHA256: contentKey([]byte(src)), File: file, Guards: len(all), At: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

// ciFiled files every refusal of src at the commit checked out, as the ledger of
// go-filesystems nfs holds them: an earlier mutsweep filed a body edited in place
// of a base guard, which noteBranch no longer does, and the entries are still there.
func ciFiled(t *testing.T, work, file, src string) {
	t.Helper()
	root, base, err := baseOf(work)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := gitOut(work, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	fns, err := funcsOf(".", path.Base(file), []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var add []ledgerEntry
	for key, fn := range fns {
		for _, r := range fn.refs {
			add = append(add, ledgerEntry{file, key, r.cond, r.body, strings.TrimSpace(string(commit)), base, "", 0, "", 0})
		}
	}
	if len(add) == 0 {
		t.Fatalf("no refusal in %s", file)
	}
	if err := addToLedger(root, "feature", add); err != nil {
		t.Fatal(err)
	}
}

func ciPut(t *testing.T, work, file, src string) {
	t.Helper()
	p := filepath.Join(work, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func ciCommit(t *testing.T, work, file, src string) {
	t.Helper()
	ciPut(t, work, file, src)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", "edit "+file)
}

func ciDrop(t *testing.T, work, file string) {
	t.Helper()
	gitIn(t, work, "rm", "-q", "--", file)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", "drop "+file)
}

// ciRepo is a clone on `feature` (one commit, h.go) over a base that holds o.go.
func ciRepo(t *testing.T) string {
	t.Helper()
	return removalRepo(t, map[string]string{"o.go": ciBase}, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
}

// ciOne is One with the body of its only guard.
func ciOne(guard string) string {
	return "package g\n\nimport \"errors\"\n\nvar none error\n\nfunc One(with *int) (err error) {\n\t" + guard + "\n\t_ = errors.New\n\treturn nil\n}\n"
}

func ciBody(body string) string { return ciOne("if with == nil {\n\t\t" + body + "\n\t}") }

var ciGuarded = ciBody(`return errors.New("nil")`)

const (
	ciBase      = "package g\n\nfunc O(x int) (int, error) {\n\treturn x, nil\n}\n"
	ciBaseDraft = "package g\n\nimport \"errors\"\n\nfunc O(x int) (int, error) {\n\tif x < 0 {\n\t\treturn 0, errors.New(\"neg\")\n\t}\n\treturn x, nil\n}\n"
	ciBaseOther = "package g\n\nimport \"errors\"\n\nfunc O(x int) (int, error) {\n\tif x < 0 {\n\t\treturn -1, errors.New(\"neg\")\n\t}\n\treturn x, nil\n}\n"
	ciNone      = "package g\n\nfunc One(with *int) error {\n\treturn nil\n}\n"

	// Two checks of one condition, told apart by their bodies only.
	ciTwo       = "package g\n\nimport \"errors\"\n\nfunc Run(f, g func() error) error {\n\terr := f()\n\tif err != nil {\n\t\treturn errors.New(\"f failed\")\n\t}\n\terr = g()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	ciTwoFirst  = "package g\n\nfunc Run(f, g func() error) error {\n\t_ = f()\n\terr := g()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	ciTwoSecond = "package g\n\nimport \"errors\"\n\nfunc Run(f, g func() error) error {\n\terr := f()\n\tif err != nil {\n\t\treturn errors.New(\"f failed\")\n\t}\n\t_ = g()\n\treturn nil\n}\n"

	// The zpkb shape: a guard whose body a later commit of the push extends.
	ciPin     = "package g\n\nimport \"fmt\"\n\nfunc versionsFor(proj string, pins map[string]string, demands map[string]int) ([]string, error) {\n\tif v, ok := pins[proj]; ok {\n\t\tfmt.Println(\"pinned\", proj)\n\t\treturn []string{v}, nil\n\t}\n\treturn nil, nil\n}\n"
	ciPinMore = "package g\n\nimport \"fmt\"\n\nfunc versionsFor(proj string, pins map[string]string, demands map[string]int) ([]string, error) {\n\tif v, ok := pins[proj]; ok {\n\t\tif demands[proj] > 0 {\n\t\t\treturn nil, fmt.Errorf(\"pin %s refused\", v)\n\t\t}\n\t\tfmt.Println(\"pinned\", proj)\n\t\treturn []string{v}, nil\n\t}\n\treturn nil, nil\n}\n"

	// The go-authn shape: a variant swept and rewritten before any commit held it.
	ciRedirectBase  = "package g\n\nfunc Check(via []string, req string) error {\n\treturn nil\n}\n"
	ciRedirectDraft = "package g\n\nimport \"errors\"\n\nfunc Check(via []string, req string) error {\n\tif len(via) > 0 && req != \"https\" {\n\t\treturn errors.New(\"downgrade\")\n\t}\n\treturn nil\n}\n"
	ciRedirect      = "package g\n\nimport \"fmt\"\n\nfunc Check(via []string, req string) error {\n\tif n := len(via); n > 0 && via[n-1] == \"https\" && req != \"https\" {\n\t\treturn fmt.Errorf(\"redirect from https to %s refused\", req)\n\t}\n\treturn nil\n}\n"
)

func ciWant(t *testing.T, v verdictOf, want ...string) {
	t.Helper()
	got := removedOf(v)
	if len(got) != len(want) || len(v.unread) != 0 || len(v.failed) != 0 {
		t.Fatalf("removed %q, want %q (unread %q failed %q)", got, want, v.unread, v.failed)
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("removed %q, want %q", got, want)
		}
	}
}

// go-zpkg zpkb, 2026-12-06: `refusal removed cmd/zpkb/factory.go:factory.versionsFor
// if ok` for a guard whose body the push's last commit only extended.
func TestAGuardWhoseBodyALaterCommitExtendsIsNotRemoved(t *testing.T) {
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciPin)
	ciSweep(t, work, "n.go", ciPin)
	ciCommit(t, work, "n.go", ciPin)
	ciCommit(t, work, "n.go", ciPinMore)
	// Until the extended guard is swept, nothing vouches for it: closed.
	ciWant(t, judged(t, work), "n.go:versionsFor  if ok  (its returned value or error changed)")
	ciSweep(t, work, "n.go", ciPinMore)
	ciClean(t, "n.go", ciPinMore)
	// #119 (F3-b), flipped: this used to want NOTHING removed once the extended bytes
	// were swept. The extension adds a return (`return nil, fmt.Errorf(...)`) to the
	// guard, and an added return is a path the old body did not have: `return nil, nil`
	// added in the same place would be indistinguishable by its position, and the
	// sweep of the new bytes asks the new condition, not whether the old path still
	// returns what it did. Fail closed: the guard stays "changed" until the author says
	// why (a Refusal-Removed trailer) or the extension adds no return (next test).
	ciWant(t, judged(t, work), "n.go:versionsFor  if ok  (its returned value or error changed)")
	if _, _, why := hookOn(t, work, "gitpush"); !strings.Contains(why, "refusal removed") {
		t.Errorf("the hook does not say it:\n%s", why)
	}
}

// The zpkb shape without an added return: a later commit extends the guard's body
// with a statement, every return is the base's byte for byte, and the swept bytes
// answer it.
func TestAGuardWhoseBodyALaterCommitExtendsWithoutAReturnIsNotRemoved(t *testing.T) {
	more := strings.Replace(ciPin, "fmt.Println(\"pinned\", proj)", "fmt.Println(\"pinned\", proj)\n\t\tfmt.Println(\"again\", proj)", 1)
	work := ciRepo(t)
	ciPut(t, work, "n.go", ciPin)
	ciSweep(t, work, "n.go", ciPin)
	ciCommit(t, work, "n.go", ciPin)
	ciCommit(t, work, "n.go", more)
	ciWant(t, judged(t, work), "n.go:versionsFor  if ok  (its returned value or error changed)")
	ciSweep(t, work, "n.go", more)
	ciClean(t, "n.go", more)
	ciWant(t, judged(t, work))
	if _, _, why := hookOn(t, work, "gitpush"); strings.Contains(why, "refusal removed") {
		t.Errorf("the hook still says:\n%s", why)
	}
}

// go-authn harden, 462040d: a variant of the guard swept in the working tree and
// rewritten before the commit. No commit of the push held it.
func TestAVariantSweptAndRewrittenBeforeItsCommitIsNotRemoved(t *testing.T) {
	work := removalRepo(t, map[string]string{"redirect.go": ciRedirectBase}, map[string]string{"h.go": "package g\n"})
	ciPut(t, work, "redirect.go", ciRedirectDraft)
	ciSweep(t, work, "redirect.go", ciRedirectDraft)
	ciPut(t, work, "redirect.go", ciRedirect)
	ciSweep(t, work, "redirect.go", ciRedirect)
	ciCommit(t, work, "redirect.go", ciRedirect)
	ciWant(t, judged(t, work))
	if _, _, why := hookOn(t, work, "gitpush"); strings.Contains(why, "refusal removed") {
		t.Errorf("the hook still says:\n%s", why)
	}
}

// go-fleettools fleettools, osvm-volume-image, 2026-12-06: 34 `refusal removed` for
// cmd/buildscan/goroot.go, cmd/ghissue/verdictgate.go and cmd/osvm/quotacheck.go,
// files of OTHER unmerged branches of the same clone that this push never held.
func TestASweptGuardOfAnotherUnmergedBranchIsNotThisPushsToRemove(t *testing.T) {
	for _, when := range []string{"swept before its commit", "swept once committed", "swept once committed, on a detached HEAD"} {
		t.Run(when, func(t *testing.T) {
			work := ciRepo(t)
			if strings.HasSuffix(when, "detached HEAD") {
				gitIn(t, work, "checkout", "-q", "--detach")
			} else {
				gitIn(t, work, "checkout", "-q", "-b", "other")
			}
			ciPut(t, work, "q.go", ciTwo)
			if when == "swept before its commit" {
				ciSweep(t, work, "q.go", ciTwo)
				ciCommit(t, work, "q.go", ciTwo)
			} else {
				ciCommit(t, work, "q.go", ciTwo)
				ciSweep(t, work, "q.go", ciTwo)
			}
			gitIn(t, work, "checkout", "-q", "feature")
			if _, err := os.Stat(filepath.Join(work, "q.go")); err == nil {
				t.Fatal("q.go is on the pushed branch: the fixture tests nothing")
			}
			ciWant(t, judged(t, work))
			if _, _, why := hookOn(t, work, "gitpush"); strings.Contains(why, "refusal removed") {
				t.Errorf("the hook still says:\n%s", why)
			}
		})
	}
}

// go-filesystems nfs, transient-f1, 2026-12-06: the ledger held two entries of
// procWrite whose bodies began with `c.FromArgs = true`, swept at 5f70ce7, a
// commit of the branch as it stood on an older base. The branch was then rebuilt
// on the moved main and that commit is no ancestor of the head. The commits pushed
// keep both refusals as the base has them, byte for byte, and set the flag before
// them and clear it after; both were reported removed.
func TestAStatementInsertedBesideAnUnchangedRefusalRemovesNothing(t *testing.T) {
	src := func(before, mark, after string) string {
		return "package g\n\ntype call struct{ fromArgs bool }\n\nfunc fail(c *call, st int) {}\n\n" +
			"func procWrite(c *call, data []byte, off uint64) int {\n" + before +
			"\tif len(data) > 1024 {\n" + mark + "\t\tfail(c, 22)\n\t\treturn 0\n\t}\n" +
			"\t// the sum has to be expressible\n" +
			"\tif off > 1<<63-uint64(len(data)) {\n" + mark + "\t\tfail(c, 22)\n\t\treturn 0\n\t}\n" + after +
			"\treturn 1\n}\n"
	}
	base := src("", "", "")
	draft := src("", "\t\tc.fromArgs = true\n", "")
	head := src("\t// made from the arguments\n\tc.fromArgs = true\n", "", "\tc.fromArgs = false\n")
	for _, when := range []string{"rebuilt on the same base", "rebuilt on a main that moved"} {
		t.Run(when, func(t *testing.T) {
			work := removalRepo(t, map[string]string{"w.go": base}, map[string]string{"h.go": "package g\n"})
			ciCommit(t, work, "w.go", draft)
			ciFiled(t, work, "w.go", draft)
			if when == "rebuilt on a main that moved" {
				gitIn(t, work, "checkout", "-q", "main")
				ciCommit(t, work, "m.go", "package g\n\nfunc M() int { return 3 }\n")
				gitIn(t, work, "push", "-q", "origin", "main")
				gitIn(t, work, "checkout", "-q", "feature")
			}
			gitIn(t, work, "reset", "-q", "--hard", "origin/main")
			ciCommit(t, work, "w.go", head)
			ciWant(t, judged(t, work))
			if code, _, why := hookOn(t, work, "gitpush"); code != 0 || strings.Contains(why, "refusal removed") {
				t.Errorf("a push that keeps both refusals as the base has them is refused (exit %d):\n%s", code, why)
			}
		})
	}
}

// Rounds 1 and 5: the name of the branch, or having none, is no part of a guard.
func TestADeletedSweptGuardIsRefusedUnderAnyBranchName(t *testing.T) {
	for name, move := range map[string][]string{
		"the same branch":     nil,
		"branch -m":           {"branch", "-m", "renamed"},
		"checkout -b":         {"checkout", "-q", "-b", "work"},
		"a detached HEAD":     {"checkout", "-q", "--detach"},
		"a tag on the commit": {"tag", "draft"},
	} {
		for _, when := range []string{"swept before its first commit", "swept once committed"} {
			t.Run(name+", "+when, func(t *testing.T) {
				work := ciRepo(t)
				ciPut(t, work, "n.go", ciTwo)
				if when == "swept before its first commit" {
					ciSweep(t, work, "n.go", ciTwo)
					ciCommit(t, work, "n.go", ciTwo)
				} else {
					ciCommit(t, work, "n.go", ciTwo)
					ciSweep(t, work, "n.go", ciTwo)
				}
				if move != nil {
					gitIn(t, work, move...)
				}
				ciWant(t, judged(t, work))
				ciCommit(t, work, "n.go", ciTwoSecond)
				ciWant(t, judged(t, work), "n.go:Run  if err != nil")
			})
		}
	}
}

// Rounds 2 and 3: of two checks of one condition, either one deleted is counted;
// sweeping what is left again launders nothing.
func TestEitherOfTwoChecksOfOneConditionIsCounted(t *testing.T) {
	for name, after := range map[string]string{"the first": ciTwoFirst, "the second": ciTwoSecond} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", ciTwo)
			ciSweep(t, work, "n.go", ciTwo)
			ciCommit(t, work, "n.go", after)
			ciSweep(t, work, "n.go", after)
			ciClean(t, "n.go", after)
			ciWant(t, judged(t, work), "n.go:Run  if err != nil")
		})
	}
}

// The osvm shape (go-fleettools/fleettools volume-image, cmd/osvm/volimage.go
// waitStatus, 2026-12-06): a file the push creates, whose function holds two
// `if err != nil`. An earlier commit of the push was swept; a later one rewrote the
// body of the first and kept the second, and the head was swept clean.
const (
	ciWait = "package g\n\nimport \"fmt\"\n\nfunc Wait(get func() (string, error), sleep func() error) error {\n\tfor {\n\t\tst, err := get()\n\t\tif err != nil {\n\t\t\treturn fmt.Errorf(\"get: %w\", err)\n\t\t}\n\t\tif st == \"ok\" {\n\t\t\treturn nil\n\t\t}\n\t\tif err := sleep(); err != nil {\n\t\t\treturn fmt.Errorf(\"still %s: %w\", st, err)\n\t\t}\n\t}\n}\n"
	// The first body tolerates two failures in a row; the second guard is as it was.
	ciWaitNow = "package g\n\nimport \"fmt\"\n\nfunc Wait(get func() (string, error), sleep func() error) error {\n\tfails := 0\n\tfor {\n\t\tst, err := get()\n\t\tif err != nil {\n\t\t\tif fails++; fails >= 3 {\n\t\t\t\treturn fmt.Errorf(\"get: %w\", err)\n\t\t\t}\n\t\t} else {\n\t\t\tfails = 0\n\t\t\tif st == \"ok\" {\n\t\t\t\treturn nil\n\t\t\t}\n\t\t}\n\t\tif err := sleep(); err != nil {\n\t\t\treturn fmt.Errorf(\"still %s: %w\", st, err)\n\t\t}\n\t}\n}\n"
	// The same head with its second guard deleted: a real loss.
	ciWaitLost = "package g\n\nimport \"fmt\"\n\nfunc Wait(get func() (string, error), sleep func() error) error {\n\tfails := 0\n\tfor {\n\t\tst, err := get()\n\t\tif err != nil {\n\t\t\tif fails++; fails >= 3 {\n\t\t\t\treturn fmt.Errorf(\"get: %w\", err)\n\t\t\t}\n\t\t} else {\n\t\t\tfails = 0\n\t\t\tif st == \"ok\" {\n\t\t\t\treturn nil\n\t\t\t}\n\t\t}\n\t\t_ = sleep()\n\t}\n}\n"

	// Three guards of one text, condition and body alike.
	ciSame      = "package g\n\nfunc Run(f, g, h func() error) error {\n\terr := f()\n\tif err != nil {\n\t\treturn err\n\t}\n\terr = g()\n\tif err != nil {\n\t\treturn err\n\t}\n\terr = h()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	ciSameMoved = "package g\n\nfunc Run(f, g, h func() error) error {\n\terr := h()\n\tif err != nil {\n\t\treturn err\n\t}\n\tn := 0\n\t_ = n\n\terr = f()\n\tif err != nil {\n\t\treturn err\n\t}\n\n\terr = g()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	ciSameLost  = "package g\n\nfunc Run(f, g, h func() error) error {\n\terr := f()\n\tif err != nil {\n\t\treturn err\n\t}\n\t_ = g()\n\terr = h()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
)

// #119: this used to assert the rewrite removes nothing. The lost
// `if err != nil { return Errorf }` became `if err != nil { if fails++; fails >= 3
// { return Errorf } }`: the new guard has an extra conjunct, so it refuses strictly
// less often (the first and second failures no longer refuse). That is a real
// loss, and it is reported.
func TestOneOfTwoGuardsOfOneConditionRewrittenInANewFileIsALoss(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciWait)
	ciSweep(t, work, "n.go", ciWait)
	ciCommit(t, work, "n.go", ciWaitNow)
	ciSweep(t, work, "n.go", ciWaitNow)
	ciClean(t, "n.go", ciWaitNow)
	ciWant(t, judged(t, work), "n.go:Wait  if err != nil")
	if code, _, why := hookOn(t, work, "gitpush"); code != 2 {
		t.Fatalf("a push that weakened a guard is not refused (exit %d):\n%s", code, why)
	}

	// The control: the kept guard deleted is one loss, and it is refused.
	ciCommit(t, work, "n.go", ciWaitLost)
	ciSweep(t, work, "n.go", ciWaitLost)
	ciClean(t, "n.go", ciWaitLost)
	ciWant(t, judged(t, work), "n.go:Wait  if err != nil")
}

// Copies of one text are COUNTED (invariant 3 and 4): a function whose copies are
// all still there, in another order and on other lines, lost none; one copy fewer
// is one removal, whatever the sweeps of what is left say.
func TestCopiesOfOneGuardTextAreCountedNotPlaced(t *testing.T) {
	t.Run("all still there", func(t *testing.T) {
		work := ciRepo(t)
		ciCommit(t, work, "n.go", ciSame)
		ciSweep(t, work, "n.go", ciSame)
		ciCommit(t, work, "n.go", ciSameMoved)
		ciSweep(t, work, "n.go", ciSameMoved)
		ciWant(t, judged(t, work))
	})
	t.Run("one fewer", func(t *testing.T) {
		work := ciRepo(t)
		ciCommit(t, work, "n.go", ciSame)
		ciSweep(t, work, "n.go", ciSame)
		ciCommit(t, work, "n.go", ciSameLost)
		ciSweep(t, work, "n.go", ciSameLost)
		ciClean(t, "n.go", ciSameLost)
		ciWant(t, judged(t, work), "n.go:Run  if err != nil")
	})
	t.Run("fewer swept first", func(t *testing.T) {
		// An earlier head held two copies, the pushed one three: nothing is lost.
		work := ciRepo(t)
		ciCommit(t, work, "n.go", ciSameLost)
		ciSweep(t, work, "n.go", ciSameLost)
		ciCommit(t, work, "n.go", ciSame)
		ciWant(t, judged(t, work))
	})
}

// Rounds 2 to 5: a body that no longer refuses is another guard, whatever it is
// spelled as. Nothing here reads the shape of the new body.
func TestASweptGuardWhoseBodyWasRewrittenIsRefusedWhateverTheBody(t *testing.T) {
	for _, guard := range []string{
		"if with == nil {\n\t\treturn nil\n\t}",
		"if with == nil {\n\t\treturn\n\t}",
		"if with == nil {\n\t\treturn err\n\t}",
		"if with == nil {\n\t\treturn none\n\t}",
		"if with == nil {\n\t\treturn errors.Join()\n\t}",
		"if with == nil {\n\t\treturn error(nil)\n\t}",
		"if with == nil {\n\t\treturn *new(error)\n\t}",
		"if with == nil {\n\t\tvar e error\n\t\treturn e\n\t}",
		"if with == nil {\n\t\tfor false {\n\t\t\tpanic(1)\n\t\t}\n\t\treturn nil\n\t}",
		"if with == nil {\n\t\tos.Exit(0x0)\n\t}",
		"if with == nil {\n\t}",
		"if e := error(nil); with == nil {\n\t\treturn e\n\t}",
		"if with == nil || with != nil {\n\t\treturn none\n\t}",
		// The body kept and the condition neutered, or folded into a conjunction.
		"if false && with == nil {\n\t\treturn errors.New(\"nil\")\n\t}",
		"if with == nil && none != nil {\n\t\treturn errors.New(\"nil\")\n\t}",
	} {
		t.Run(guard, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, "n.go", ciGuarded)
			ciSweep(t, work, "n.go", ciGuarded)
			ciCommit(t, work, "n.go", ciOne(guard))
			ciWant(t, judged(t, work), "n.go:One  if with == nil")
		})
	}
}

// Rounds 3 and 4: where a guard is (file, function, directory) is no part of it.
func TestWhereASweptGuardIsDoesNotMatter(t *testing.T) {
	moved := strings.Replace(ciGuarded, "func One(", "func Renamed(", 1)
	t.Run("moved with its function to another file, renamed", func(t *testing.T) {
		work := ciRepo(t)
		ciCommit(t, work, "n.go", ciGuarded)
		ciSweep(t, work, "n.go", ciGuarded)
		ciPut(t, work, "sub/m.go", moved)
		ciDrop(t, work, "n.go")
		ciWant(t, judged(t, work))
	})
	t.Run("its function moved to another file without it", func(t *testing.T) {
		work := ciRepo(t)
		ciCommit(t, work, "n.go", ciGuarded)
		ciSweep(t, work, "n.go", ciGuarded)
		ciPut(t, work, "sub/m.go", ciNone)
		ciDrop(t, work, "n.go")
		ciWant(t, judged(t, work), "n.go:One  if with == nil")
	})
	for _, file := range []string{"é.go", " d/n.go", "a b/n.go"} {
		t.Run("in "+file, func(t *testing.T) {
			work := ciRepo(t)
			ciCommit(t, work, file, ciGuarded)
			ciSweep(t, work, file, ciGuarded)
			ciCommit(t, work, file, ciNone)
			ciWant(t, judged(t, work), file+":One  if with == nil")
		})
	}
	t.Run("a file made a generated one", func(t *testing.T) {
		work := ciRepo(t)
		ciCommit(t, work, "n.go", ciGuarded)
		ciSweep(t, work, "n.go", ciGuarded)
		ciCommit(t, work, "n.go", "// Code generated by hand. DO NOT EDIT.\n\n"+ciGuarded)
		ciWant(t, judged(t, work), "n.go:One  if with == nil")
	})
}

// Rounds 1 and 2: who filed the entry, and against which base, is not read.
func TestAnEntryFiledUnderAnotherNameWithAnUnknownBaseStillCounts(t *testing.T) {
	work := ciRepo(t)
	fns, err := funcsOf(".", "n.go", []byte(ciGuarded))
	if err != nil {
		t.Fatal(err)
	}
	r := fns["One"].refs[0]
	root := strings.TrimSpace(gitIn(t, work, "rev-parse", "--show-toplevel"))
	if err := addToLedger(root, "a-branch-pruned-since", []ledgerEntry{{"elsewhere.go", "Other", r.cond, r.body, "not-hex", "unknown", "", 0, "", 0}}); err != nil {
		t.Fatal(err)
	}
	ciCommit(t, work, "n.go", ciGuarded)
	ciCommit(t, work, "n.go", ciNone)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// Rounds 2 and 4 (and harden#8): a draft no commit of the push held removes nothing,
// reverted or edited, in a file the push names or not.
func TestADraftNoCommitHeldRemovesNothing(t *testing.T) {
	for name, after := range map[string]string{"reverted": ciBase, "its body edited": ciBaseOther} {
		t.Run(name, func(t *testing.T) {
			work := ciRepo(t)
			ciPut(t, work, "o.go", ciBaseDraft)
			ciSweep(t, work, "o.go", ciBaseDraft)
			ciPut(t, work, "o.go", after)
			ciCommit(t, work, "h.go", "package g\n\nfunc H() int { return 2 }\n")
			ciWant(t, judged(t, work))
		})
	}
}

// Round 2: a file only a merge commit changed is a file of the push.
func TestASweptGuardAMergeCommitDeletesIsRefused(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	gitIn(t, work, "checkout", "-q", "-b", "side", "feature")
	ciCommit(t, work, "s.go", "package g\n\nfunc S() int { return 1 }\n")
	gitIn(t, work, "checkout", "-q", "feature")
	gitIn(t, work, "merge", "-q", "--no-ff", "--no-commit", "side")
	ciCommit(t, work, "n.go", ciNone)
	ciWant(t, judged(t, work), "n.go:One  if with == nil")
}

// Round 2: the commit and the push in one command. The head is the working tree.
func TestASweptGuardTheWorkingTreeDeletesIsRefused(t *testing.T) {
	work := ciRepo(t)
	ciCommit(t, work, "n.go", ciGuarded)
	ciSweep(t, work, "n.go", ciGuarded)
	ciPut(t, work, "n.go", ciNone)
	gitIn(t, work, "add", "-A")
	v, err := judgeRemovals(work, "")
	if err != nil {
		t.Fatal(err)
	}
	ciWant(t, v, "n.go:One  if with == nil")
}
