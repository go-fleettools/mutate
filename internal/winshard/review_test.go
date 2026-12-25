package winshard

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

// mutate#108 review F1: the six shard jobs each compute the plan alone, so the
// plan must not depend on anything a process decides for itself (map order).
func TestThePlanDoesNotDependOnMapOrder(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for try := 0; try < 600; try++ {
		n := 10 + r.Intn(60)
		un := 1 + r.Intn(12)
		costs := map[string]float64{}
		var items []Item
		for i := 0; i < n; i++ {
			it := Item{"p", fmt.Sprintf("TestM%03d", i)}
			items = append(items, it)
			costs[it.key()] = float64(r.Intn(200)) / 100
		}
		for i := 0; i < un; i++ {
			items = append(items, Item{"p", fmt.Sprintf("TestN%03d", i)})
		}
		var ref [][]Item
		for k := 0; k < 30; k++ {
			p, err := Plan(items, costs, Shards)
			if err != nil {
				t.Fatal(err)
			}
			if ref == nil {
				ref = p
			} else if !reflect.DeepEqual(ref, p) {
				t.Fatalf("listing %d (%d measured, %d unmeasured): two computations gave two plans", try, n, un)
			}
		}
	}
}

// F1 end to end: six calls of Run, one per job, each parsing the costs text
// again, must together run every listed test.
func TestSixShardsTogetherRunEveryTestWhateverTheCosts(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for try := 0; try < 12; try++ {
		n := 10 + r.Intn(60)
		un := 1 + r.Intn(12)
		var text bytes.Buffer
		var names []string
		for i := 0; i < n; i++ {
			nm := fmt.Sprintf("TestM%03d", i)
			names = append(names, nm)
			fmt.Fprintf(&text, "p\t%s\t%.2f\n", nm, float64(r.Intn(200))/100)
		}
		for i := 0; i < un; i++ {
			names = append(names, fmt.Sprintf("TestN%03d", i))
		}
		all := map[string][]string{"p": names}
		for rep := 0; rep < 50; rep++ {
			started := map[string]bool{}
			for s := 1; s <= Shards; s++ {
				costs, err := ParseCosts(text.String())
				if err != nil {
					t.Fatal(err)
				}
				var ran [][]string
				var out bytes.Buffer
				if _, err := Run(fakeGo(all, nil, nil, &ran), []string{"./..."}, s, Shards, nil, costs, &out); err != nil {
					t.Fatalf("shard %d: %v", s, err)
				}
				for k := range Started(out.Bytes()) {
					started[k] = true
				}
			}
			if len(started) != len(names) {
				t.Fatalf("listing %d: six green shards ran %d of %d tests", try, len(started), len(names))
			}
		}
	}
}

// F2: the listing is built like the run: same flags, same packages.
func TestTheListingGetsTheBuildFlagsAndPackagesOfTheRun(t *testing.T) {
	var lists [][]string
	run := func(args []string, w io.Writer) error {
		if args[1] == "-list" {
			lists = append(lists, args)
			fmt.Fprint(w, "TestA\nok  \tp\t0.1s\n")
			return nil
		}
		fmt.Fprint(w, "=== RUN   TestA\n")
		return nil
	}
	if _, err := Run(run, []string{"./a", "./b"}, 1, 1, []string{"-race", "-tags", "x"}, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	want := []string{"test", "-list", ".", "-race", "-tags", "x", "./a", "./b"}
	if len(lists) != 1 || !reflect.DeepEqual(lists[0], want) {
		t.Fatalf("listing ran %q, want %q", lists, want)
	}
}

// F3: every package of a shard runs, not the first one only.
func TestAShardRunsEveryPackageItHasTestsIn(t *testing.T) {
	all := map[string][]string{"p": {"TestA"}, "q": {"TestB"}}
	var ran [][]string
	var out bytes.Buffer
	if _, err := Run(fakeGo(all, nil, nil, &ran), []string{"./..."}, 1, 1, nil, nil, &out); err != nil {
		t.Fatal(err)
	}
	pk := map[string]bool{}
	for _, a := range ran {
		pk[a[len(a)-1]] = true
	}
	if len(ran) != 2 || !pk["p"] || !pk["q"] {
		t.Fatalf("ran %q", ran)
	}
	if s := Started(out.Bytes()); !s["TestA"] || !s["TestB"] {
		t.Fatalf("started %v", s)
	}
}

// F3: the cost of an unmeasured test is the MEAN of the measured ones.
func TestAnUnmeasuredTestIsPlacedByTheMeanNotByOne(t *testing.T) {
	costs := map[string]float64{"p\tTestA": 10, "p\tTestB": 10, "p\tTestC": 1, "p\tTestD": 1}
	items := []Item{{"p", "TestA"}, {"p", "TestB"}, {"p", "TestC"}, {"p", "TestD"}, {"p", "TestU"}}
	plan, err := Plan(items, costs, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]Item{{{"p", "TestA"}, {"p", "TestU"}}, {{"p", "TestB"}, {"p", "TestC"}, {"p", "TestD"}}}
	if !reflect.DeepEqual(plan, want) {
		t.Fatalf("plan %v, want %v", plan, want)
	}
}

// F4: a long line must not hide the start of a test, and a cost that is not a
// finite non-negative number is refused.
func TestStartedReadsPastALineOverTheScannerBuffer(t *testing.T) {
	out := []byte("=== RUN   TestA\n" + strings.Repeat("x", 2<<20) + "\n=== RUN   TestB\n")
	if s := Started(out); !s["TestA"] || !s["TestB"] {
		t.Fatalf("started %v", s)
	}
}

func TestParseCostsRefusesNaNInfAndNegative(t *testing.T) {
	for _, v := range []string{"NaN", "Inf", "+Inf", "-Inf", "-1", "-0.5"} {
		if _, err := ParseCosts("p\tTestA\t" + v + "\n"); err == nil || !strings.Contains(err.Error(), "not a duration") {
			t.Errorf("%s: %v", v, err)
		}
	}
	if c, err := ParseCosts("p\tTestA\t0\n"); err != nil || c["p\tTestA"] != 0 || math.Signbit(c["p\tTestA"]) {
		t.Errorf("zero: %v %v", c, err)
	}
}

// listingOf is a runner whose listing holds names and whose run starts them all.
func listingOf(names []string, runs *[][]string) Runner {
	return func(args []string, w io.Writer) error {
		if args[1] == "-list" {
			fmt.Fprintf(w, "%s\nok  \tp\t0.1s\n", strings.Join(names, "\n"))
			return nil
		}
		if runs != nil {
			*runs = append(*runs, args)
		}
		for _, n := range names {
			fmt.Fprintf(w, "=== RUN   %s\n", n)
		}
		return nil
	}
}

// mutate#108 N1: the digest Run returns is the one `agree` compares, so it must
// be the digest of the plan the shard computed. One shard that listed one more
// test than the others must make the digests disagree.
func TestTheDigestRunReturnsTellsTheShardsThatListedDifferentTests(t *testing.T) {
	var names []string
	for i := 0; i < 12; i++ {
		names = append(names, fmt.Sprintf("Test%02d", i))
	}
	send := func(extra bool) map[string]string {
		files := map[string]string{}
		for s := 1; s <= Shards; s++ {
			list := names
			if extra && s == 3 {
				list = append(append([]string{}, names...), "TestExtra")
			}
			d, err := Run(listingOf(list, nil), []string{"./..."}, s, Shards, nil, nil, io.Discard)
			if err != nil {
				t.Fatalf("shard %d: %v", s, err)
			}
			files[fmt.Sprintf("digest-%d.txt", s)] = DigestFile(s, Shards, d)
		}
		return files
	}
	if err := Agree(send(false), Shards); err != nil {
		t.Fatalf("six shards that listed the same tests disagree: %v", err)
	}
	err := Agree(send(true), Shards)
	if err == nil || !strings.Contains(err.Error(), "shard 3 computed plan") {
		t.Fatalf("shard 3 listed one more test and the shards still agree: %v", err)
	}
}

// mutate#108 N2: every go flag reaches the run, not the first one only.
func TestEveryGoFlagReachesTheRun(t *testing.T) {
	var runs [][]string
	flags := []string{"-race", "-tags", "x", "-timeout", "30m"}
	if _, err := Run(listingOf([]string{"TestA"}, &runs), []string{"./..."}, 1, 1, flags, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	want := []string{"test", "-v", "-race", "-tags", "x", "-timeout", "30m", "-run", RunRegexp([]string{"TestA"}), "p"}
	if len(runs) != 1 || !reflect.DeepEqual(runs[0], want) {
		t.Fatalf("run got %q, want %q", runs, want)
	}
}
