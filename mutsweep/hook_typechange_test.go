package main

import (
	"fmt"
	"strings"
	"testing"
)

const typeGuarded = "package g\n\nfunc F(a int) int {\n\tif a < 0 {\n\t\treturn 0\n\t}\n\treturn a\n}\n"

// ⛔ A Go file that becomes a symlink (120000) or a submodule (160000) is a type
// change, status T of git-diff(1): it was not listed with M and D, and goTree reads
// blobs only, so the guards of the file were gone and nothing was compared. Each of
// the four variants is a refusal naming the file and the guard.
func TestAGoFileThatChangesTypeLosesItsGuards(t *testing.T) {
	for _, mode := range []string{"160000", "120000"} {
		for _, sibling := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s sibling=%v", mode, sibling), func(t *testing.T) {
				head := map[string]string{"README.md": "r\n"}
				if sibling {
					head["p/s.go"] = "package g\n\nvar S = 1\n\n// c\n"
				}
				work := removalRepo(t, map[string]string{"p/x.go": typeGuarded, "p/s.go": "package g\n\nvar S = 1\n"}, head)
				id := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
				if mode == "120000" {
					id = strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD:README.md"))
				}
				gitIn(t, work, "update-index", "--cacheinfo", mode+","+id+",p/x.go")
				gitIn(t, work, "commit", "-m", "type change")
				v := judged(t, work)
				if len(v.failed)+len(v.broken)+len(v.unread) != 0 {
					t.Fatalf("not judged: failed %q broken %q unread %q", v.failed, v.broken, v.unread)
				}
				if len(v.removed) != 1 || v.removed[0].file != "p/x.go" || v.removed[0].fn != "F" {
					t.Errorf("removed = %v, want the guard of F in p/x.go", v.removed)
				}
			})
		}
	}
}

// ls-tree -z ends with a NUL, so the last element of the split is empty and only
// that one is skipped: an empty entry BETWEEN two NULs is a malformed listing.
func TestAnEmptyLsTreeEntryBetweenTwoNULsIsRefused(t *testing.T) {
	withGit(t, func(args []string) ([]byte, error, bool) {
		if args[0] == "ls-tree" {
			return []byte("100644 blob aaaa\tg/a.go\x00\x00100644 blob bbbb\tg/b.go\x00"), nil, true
		}
		return nil, nil, false
	})
	_, _, err := source{"/nowhere", "HEAD"}.goTree("g")
	if err == nil || !strings.Contains(err.Error(), `entry "" is not`) {
		t.Errorf("err = %v, want the empty entry refused", err)
	}
}
