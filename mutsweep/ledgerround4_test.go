package main

// Round 4 of #57: the round-3 security repros. Every subtest removes or
// neutralises a guard that the real noteBranch filed. A subtest FAILS when the push
// passes (nothing removed, unread, failed).

import (
	"os"
	"path/filepath"
	"testing"
)

// r3sweep files, as a sweep would, the refusals of src that pick accepts (nil: all,
// a full sweep; otherwise an -only run).
func r3sweep(t *testing.T, work, file, src string, pick func(ref) bool) {
	t.Helper()
	fns, err := funcsOf(".", filepath.Base(file), []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var rs []result
	for _, fn := range fns {
		for _, r := range fn.refs {
			if pick == nil || pick(r) {
				rs = append(rs, result{guard: guard{dir: filepath.Dir(filepath.Join(work, file)), file: filepath.Base(file), line: r.line, cond: r.cond}, verdict: survived})
			}
		}
	}
	if len(rs) == 0 {
		t.Fatalf("no refusal picked in %s", file)
	}
	if err := noteBranch(filepath.Join(work, filepath.FromSlash(file)), []byte(src), rs); err != nil {
		t.Fatal(err)
	}
}

func r3put(t *testing.T, work, file, src string) {
	t.Helper()
	p := filepath.Join(work, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func r3commit(t *testing.T, work, msg string) {
	t.Helper()
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", msg)
}

const (
	r3Base      = "package g\n\nimport \"errors\"\n\nvar ErrNeg = errors.New(\"neg\")\n\nfunc O(x int) (int, error) {\n\treturn x, nil\n}\n"
	r3BaseDraft = "package g\n\nimport \"errors\"\n\nvar ErrNeg = errors.New(\"neg\")\n\nfunc O(x int) (int, error) {\n\tif x < 0 {\n\t\treturn 0, ErrNeg\n\t}\n\treturn x, nil\n}\n"

	r3Two     = "package g\n\nimport \"errors\"\n\nfunc Two(err, cerr error) error {\n\tif err != nil {\n\t\treturn errors.New(\"first\")\n\t}\n\tif cerr != nil {\n\t\treturn cerr\n\t}\n\treturn nil\n}\n"
	r3TwoLess = "package g\n\nfunc Two(err, cerr error) error {\n\tif cerr != nil {\n\t\treturn cerr\n\t}\n\treturn nil\n}\n"

	// r3Run has two `err != nil` checks with different bodies.
	r3Run = "package g\n\nimport \"errors\"\n\nfunc Run(f, g func() error) error {\n\terr := f()\n\tif err != nil {\n\t\treturn errors.New(\"f failed\")\n\t}\n\terr = g()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	// r3RunNoFirst is r3Run without its first check.
	r3RunNoFirst = "package g\n\nfunc Run(f, g func() error) error {\n\t_ = f()\n\terr := g()\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n"
	// r3RunNoSecond is r3Run without its second check.
	r3RunNoSecond = "package g\n\nimport \"errors\"\n\nfunc Run(f, g func() error) error {\n\terr := f()\n\tif err != nil {\n\t\treturn errors.New(\"f failed\")\n\t}\n\t_ = g()\n\treturn nil\n}\n"

	r3One        = "package g\n\nimport \"errors\"\n\nfunc One(with *int) error {\n\tif with == nil {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n"
	r3OneNone    = "package g\n\nfunc One(with *int) error {\n\treturn nil\n}\n"
	r3OneSuccess = "package g\n\nfunc One(with *int) error {\n\tif with == nil {\n\t\treturn nil\n\t}\n\treturn nil\n}\n"
	// r3OneCast returns a typed nil: the refusal made a success, in other tokens.
	r3OneCast = "package g\n\nfunc One(with *int) error {\n\tif with == nil {\n\t\treturn error(nil)\n\t}\n\treturn nil\n}\n"
	// r3OneLog no longer returns at all.
	r3OneLog = "package g\n\nfunc One(with *int) error {\n\tif with == nil {\n\t\tprintln(\"nil\")\n\t}\n\treturn nil\n}\n"
	// r3OneDead keeps the condition and adds an operand no input makes true.
	r3OneDead = "package g\n\nimport \"errors\"\n\nfunc One(with *int, p []byte) error {\n\tif with == nil && len(p) < 0 {\n\t\treturn errors.New(\"nil\")\n\t}\n\treturn nil\n}\n"
	r3OneAs2  = "package g\n\nfunc One2(with *int) error {\n\treturn nil\n}\n"

	// r3F is a base function with one `err != nil`; r3FTwo adds a second one.
	r3F    = "package g\n\nfunc F(a, b func() error) error {\n\terr := a()\n\tif err != nil {\n\t\treturn err\n\t}\n\t_ = b()\n\treturn nil\n}\n"
	r3FTwo = "package g\n\nimport \"errors\"\n\nfunc F(a, b func() error) error {\n\terr := a()\n\tif err != nil {\n\t\treturn err\n\t}\n\terr = b()\n\tif err != nil {\n\t\treturn errors.New(\"b failed\")\n\t}\n\treturn nil\n}\n"
)

func r3Repo(t *testing.T) string {
	t.Helper()
	return removalRepo(t, map[string]string{"o.go": r3Base, "f.go": r3F}, map[string]string{"h.go": "package g\n\nfunc H() int { return 1 }\n"})
}

func r3Ledger(t *testing.T, work string) string {
	t.Helper()
	root, _, err := baseOf(work) // the root the gate itself names the ledger by
	if err != nil {
		t.Fatal(err)
	}
	dir, name, err := ledgerFile(root, "")
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, name)
}

func TestLedgerRound4Refusals(t *testing.T) {
	// The second check of r3Run and of r3FTwo starts at line 11.
	second := func(r ref) bool { return r.line == 11 }
	for _, tc := range []struct {
		name string
		run  func(t *testing.T, work string) verdictOf
	}{
		// ---- round 2, against the new head ----
		{"r2 control: new file, guard swept, committed, then deleted", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, "n.go", r3OneNone)
			r3commit(t, w, "unguarded")
			return judged(t, w)
		}},
		{"r2 A1 another refusal whose text contains the deleted one", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3Two)
			r3sweep(t, w, "n.go", r3Two, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, "n.go", r3TwoLess)
			r3commit(t, w, "first check deleted")
			return judged(t, w)
		}},
		{"r2 A2 one of two err != nil checks deleted", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3Run)
			r3sweep(t, w, "n.go", r3Run, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, "n.go", r3RunNoFirst)
			r3commit(t, w, "first check deleted")
			return judged(t, w)
		}},
		{"r2 A3 the refusal made a success (return nil)", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, "n.go", r3OneSuccess)
			r3commit(t, w, "neutralised")
			return judged(t, w)
		}},
		{"r2 B2 non-ASCII file name", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "é.go", r3One)
			r3sweep(t, w, "é.go", r3One, nil)
			r3put(t, w, "é.go", r3OneNone)
			r3commit(t, w, "unguarded")
			return judged(t, w)
		}},
		{"r2 B3 new file whose only commit is a merge commit", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			gitIn(t, w, "stash", "-u", "-q")
			gitIn(t, w, "checkout", "-q", "-b", "side", "feature")
			r3put(t, w, "s.go", "package g\n\nfunc S() int { return 1 }\n")
			r3commit(t, w, "side")
			gitIn(t, w, "checkout", "-q", "feature")
			gitIn(t, w, "merge", "-q", "--no-ff", "--no-commit", "side")
			r3put(t, w, "n.go", r3OneNone)
			r3commit(t, w, "merge side")
			return judged(t, w)
		}},
		{"r2 B4 working-tree mode, new file never committed", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3put(t, w, "n.go", r3OneNone)
			gitIn(t, w, "add", "-A")
			v, err := judgeRemovals(w)
			if err != nil {
				t.Fatal(err)
			}
			return v
		}},

		// ---- round 3: supersededBy ----
		{"L1 two err != nil swept together; the LAST is deleted, the file swept again", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3Run)
			r3sweep(t, w, "n.go", r3Run, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, "n.go", r3RunNoSecond)
			r3commit(t, w, "second check deleted")
			r3sweep(t, w, "n.go", r3RunNoSecond, nil)
			return judged(t, w)
		}},
		{"L1-control the same without the second sweep", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3Run)
			r3sweep(t, w, "n.go", r3Run, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, "n.go", r3RunNoSecond)
			r3commit(t, w, "second check deleted")
			return judged(t, w)
		}},
		{"L1b guards added one commit at a time, each swept with -only; the second deleted, NO further sweep", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3RunNoSecond)
			r3sweep(t, w, "n.go", r3RunNoSecond, nil)
			r3commit(t, w, "first check")
			r3put(t, w, "n.go", r3Run)
			r3sweep(t, w, "n.go", r3Run, second)
			r3commit(t, w, "second check")
			if v := judged(t, w); len(v.removed) != 0 {
				t.Fatalf("before the deletion: %q", removedOf(v))
			}
			r3put(t, w, "n.go", r3RunNoSecond)
			r3commit(t, w, "second check deleted")
			return judged(t, w)
		}},
		{"L1c as L1b, the FIRST deleted, no further sweep", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3RunNoSecond)
			r3sweep(t, w, "n.go", r3RunNoSecond, nil)
			r3commit(t, w, "first check")
			r3put(t, w, "n.go", r3Run)
			r3sweep(t, w, "n.go", r3Run, second)
			r3commit(t, w, "second check")
			r3put(t, w, "n.go", r3RunNoFirst)
			r3commit(t, w, "first check deleted")
			return judged(t, w)
		}},
		{"L2 body made `return nil`, then the file swept again", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, "n.go", r3OneSuccess)
			r3commit(t, w, "neutralised")
			r3sweep(t, w, "n.go", r3OneSuccess, nil)
			return judged(t, w)
		}},

		// ---- round 3: the zero-value return rule ----
		{"L3 body made `return error(nil)`", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, "n.go", r3OneCast)
			r3commit(t, w, "neutralised")
			return judged(t, w)
		}},
		{"L3b body made a println, no return", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, "n.go", r3OneLog)
			r3commit(t, w, "neutralised")
			return judged(t, w)
		}},

		// ---- round 3: entry && X ----
		{"L4 condition made `with == nil && len(p) < 0`", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3commit(t, w, "guarded")
			r3put(t, w, "n.go", r3OneDead)
			r3commit(t, w, "dead")
			return judged(t, w)
		}},

		// ---- round 3: overlay's absorption ----
		{"L5 a second err != nil added to a BASE function, swept with -only, committed, deleted", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "f.go", r3FTwo)
			r3sweep(t, w, "f.go", r3FTwo, second)
			r3commit(t, w, "second check")
			r3put(t, w, "f.go", r3F)
			r3put(t, w, "h.go", "package g\n\nfunc H() int { return 2 }\n")
			r3commit(t, w, "second check deleted")
			return judged(t, w)
		}},
		{"L5b the same, f.go otherwise changed so that the net diff names it", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "f.go", r3FTwo)
			r3sweep(t, w, "f.go", r3FTwo, second)
			r3commit(t, w, "second check")
			r3put(t, w, "f.go", r3F+"\nfunc G() int { return 1 }\n")
			r3commit(t, w, "second check deleted")
			return judged(t, w)
		}},

		// ---- round 3: what the push names ----
		{"L6 guard added to a base function, committed, swept, dropped by `merge -s ours`", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "o.go", r3BaseDraft)
			r3commit(t, w, "guard")
			r3sweep(t, w, "o.go", r3BaseDraft, nil)
			gitIn(t, w, "checkout", "-q", "-b", "tmp", "origin/main")
			r3put(t, w, "notes.txt", "notes\n")
			r3commit(t, w, "notes")
			gitIn(t, w, "merge", "-q", "-s", "ours", "-m", "merge feature", "feature")
			gitIn(t, w, "checkout", "-q", "feature")
			gitIn(t, w, "merge", "-q", "--ff-only", "tmp")
			t.Logf("history:\n%s", gitIn(t, w, "log", "--graph", "--oneline", "--name-status", "origin/main..HEAD"))
			return judged(t, w)
		}},
		{"L6-control the same guard dropped by an ordinary commit", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "o.go", r3BaseDraft)
			r3commit(t, w, "guard")
			r3sweep(t, w, "o.go", r3BaseDraft, nil)
			r3put(t, w, "o.go", r3Base)
			r3commit(t, w, "guard dropped")
			return judged(t, w)
		}},
		{"L6b second-parent merge that carries the deletion", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3commit(t, w, "guarded")
			r3sweep(t, w, "n.go", r3One, nil)
			gitIn(t, w, "checkout", "-q", "-b", "side")
			r3put(t, w, "n.go", r3OneNone)
			r3commit(t, w, "unguarded")
			gitIn(t, w, "checkout", "-q", "feature")
			r3put(t, w, "k.go", "package g\n\nfunc K() int { return 1 }\n")
			r3commit(t, w, "k")
			gitIn(t, w, "merge", "-q", "--no-ff", "-m", "merge side", "side")
			return judged(t, w)
		}},
		// Stated limits, not refused (ledger.go, B2): L7a a draft moved to another
		// package directory, L7b a draft moved and renamed, L9 a guard amended
		// away and pushed under a new branch name; and B1, a draft in an untouched
		// existing file, which TestADraftRevertedInAFileNoCommitNamesIsADeliberateLimit pins.

		// ---- round 3: fail closed ----
		{"E1 ledger unreadable (mode 000)", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3put(t, w, "n.go", r3OneNone)
			r3commit(t, w, "unguarded")
			if err := os.Chmod(r3Ledger(t, w), 0); err != nil {
				t.Fatal(err)
			}
			return judged(t, w)
		}},
		{"E2 ledger truncated, marker left", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3put(t, w, "n.go", r3OneNone)
			r3commit(t, w, "unguarded")
			if err := os.WriteFile(r3Ledger(t, w), []byte("{}"), 0o644); err != nil {
				t.Fatal(err)
			}
			return judged(t, w)
		}},
		{"E3 ledger deleted, marker left", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3put(t, w, "n.go", r3OneNone)
			r3commit(t, w, "unguarded")
			if err := os.Remove(r3Ledger(t, w)); err != nil {
				t.Fatal(err)
			}
			return judged(t, w)
		}},
		{"E4 marker unreadable (a directory)", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3put(t, w, "n.go", r3OneNone)
			r3commit(t, w, "unguarded")
			common, err := commonDir(w)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(markerAt(common)); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(markerAt(common), 0o755); err != nil {
				t.Fatal(err)
			}
			return judged(t, w)
		}},
		{"E5 rev-list fails", func(t *testing.T, w string) verdictOf {
			r3put(t, w, "n.go", r3One)
			r3sweep(t, w, "n.go", r3One, nil)
			r3put(t, w, "n.go", r3OneNone)
			r3commit(t, w, "unguarded")
			old := maxBulkOutput
			maxBulkOutput = 10
			defer func() { maxBulkOutput = old }()
			return judged(t, w)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := tc.run(t, r3Repo(t))
			t.Logf("removed %q unread %q failed %q refused %v", removedOf(v), v.unread, v.failed, v.refused)
			if len(v.removed) == 0 && len(v.unread) == 0 && len(v.failed) == 0 {
				t.Errorf("PASSES: the swept guard is gone and nothing refuses")
			}
		})
	}
}
