package main

import (
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/go-fleettools/mutate/internal/winshard"
)

// honouringRunner is a fake go that, unlike goodRunner, starts only the tests
// the -run argument selects, as go does. It appends each started test to
// *started and each argument list it was given to *calls.
func honouringRunner(names []string, started *[]string, calls *[][]string) winshard.Runner {
	return func(args []string, w io.Writer) error {
		*calls = append(*calls, append([]string(nil), args...))
		if args[1] == "-list" {
			for _, n := range names {
				fmt.Fprintln(w, n)
			}
			fmt.Fprintln(w, "ok  \tp\t1s")
			return nil
		}
		for i, a := range args {
			if a != "-run" {
				continue
			}
			re := regexp.MustCompile(args[i+1])
			for _, n := range names {
				if re.MatchString(n) {
					fmt.Fprintf(w, "=== RUN   %s\n", n)
					*started = append(*started, n)
				}
			}
		}
		return nil
	}
}

func testNames(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("Test%02d", i+1)
	}
	return names
}

// mutate#109 F1: the number given to winshard.Run is the shard that runs. Six
// commands, each with its own number, start exactly the tests the plan gives
// that shard, and together each listed test once.
func TestEachShardRunsItsOwnTestsAndTogetherTheWholeListing(t *testing.T) {
	const n = 6
	names := testNames(18)
	costs, err := loadCosts()
	if err != nil {
		t.Fatal(err)
	}
	items := make([]winshard.Item, len(names))
	for i, name := range names {
		items[i] = winshard.Item{Pkg: "p", Name: name}
	}
	plan, err := winshard.Plan(items, costs, n)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	var all []string
	for k := 1; k <= n; k++ {
		var started []string
		var calls [][]string
		f := filepath.Join(dir, fmt.Sprintf("digest-%d.txt", k))
		code, _, e := runWith(t, honouringRunner(names, &started, &calls), "run", "-shard", fmt.Sprint(k), "-shards", fmt.Sprint(n), "-pkgs", "p", "-digest-file", f)
		if code != 0 {
			t.Fatalf("shard %d: code %d err %q", k, code, e)
		}
		var want []string
		for _, it := range plan[k-1] {
			want = append(want, it.Name)
		}
		sort.Strings(started)
		sort.Strings(want)
		if !reflect.DeepEqual(started, want) {
			t.Fatalf("shard %d started %v, the plan gives it %v", k, started, want)
		}
		all = append(all, started...)
	}
	sort.Strings(all)
	if !reflect.DeepEqual(all, names) {
		t.Fatalf("the six shards together started %v, want each of %v once", all, names)
	}
	if code, out, e := runWith(t, nil, "agree", "-shards", fmt.Sprint(n), dir); code != 0 {
		t.Fatalf("agree: code %d out %q err %q", code, out, e)
	}
}

// mutate#109 F3: whatever the size of the listing, a shard that listed one more
// test publishes another digest, so agree refuses, and names that shard.
func TestAShardThatListedOneMoreTestIsRefusedByAgreeForEveryListingSize(t *testing.T) {
	const n = 6
	for size := n; size < n+12; size++ {
		dir := t.TempDir()
		for k := 1; k <= n; k++ {
			names := testNames(size)
			if k == 3 {
				names = append(names, "TestZExtra")
			}
			var started []string
			var calls [][]string
			f := filepath.Join(dir, fmt.Sprintf("digest-%d.txt", k))
			if code, _, e := runWith(t, honouringRunner(names, &started, &calls), "run", "-shard", fmt.Sprint(k), "-shards", fmt.Sprint(n), "-pkgs", "p", "-digest-file", f); code != 0 {
				t.Fatalf("size %d shard %d: code %d err %q", size, k, code, e)
			}
		}
		code, _, e := runWith(t, nil, "agree", "-shards", fmt.Sprint(n), dir)
		if code != 1 || !strings.Contains(e, "shard 3 computed plan") {
			t.Fatalf("size %d: agree code %d err %q, want a refusal naming shard 3", size, code, e)
		}
	}
}

// mutate#109 F4: the go flags after -- reach the listing and the run.
func TestTheCommandPassesEveryGoFlagAfterTheDoubleDashToGo(t *testing.T) {
	names := testNames(2)
	var started []string
	var calls [][]string
	code, _, e := runWith(t, honouringRunner(names, &started, &calls), "run", "-shard", "1", "-shards", "1", "-pkgs", "p", "--", "-race", "-timeout", "30m")
	if code != 0 {
		t.Fatalf("code %d err %q", code, e)
	}
	want := [][]string{
		{"test", "-list", ".", "-race", "-timeout", "30m", "p"},
		{"test", "-v", "-race", "-timeout", "30m", "-run", "^(?:Test01|Test02)$", "p"},
	}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("go was called with %q, want %q", calls, want)
	}
}
