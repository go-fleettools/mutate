package winshard

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
)

const listing = "TestA\nTestB\nBenchmarkX\nExampleC\nFuzzD\nok  \texample.com/m\t0.010s\n" +
	"?   \texample.com/m/none\t[no test files]\n" +
	"TestE\r\nok  \texample.com/m/sub\t0.010s\r\n"

func TestParseListReadsNamesPerPackageAndDropsBenchmarks(t *testing.T) {
	got, err := ParseList([]byte(listing))
	if err != nil {
		t.Fatal(err)
	}
	want := []Item{
		{"example.com/m", "TestA"}, {"example.com/m", "TestB"},
		{"example.com/m", "ExampleC"}, {"example.com/m", "FuzzD"},
		{"example.com/m/sub", "TestE"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestParseListRefusesWhatItCannotRead(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"stray line":   {"TestA\nsomething odd\nok  \tp\t1s\n", `unexpected line in the test listing: "something odd"`},
		"cut short":    {"TestA\nok  \tp\t1s\nTestB\n", "1 test name(s) after the last package line"},
		"empty":        {"", "holds no test at all"},
		"only no-test": {"?   \tp\t[no test files]\n", "holds no test at all"},
		"bad ok line":  {"TestA\nok  \t", "unreadable package line"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseList([]byte(tc.in))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

// noPanic turns a crash into an assertion failure: a refusal whose removal
// only makes the code panic is not held by a test.
func noPanic(t *testing.T, what string, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("%s panicked: %v", what, r)
		}
	}()
	f()
}

func TestALineLongerThanTheScannerBufferIsAnErrorNotASilentEnd(t *testing.T) {
	long := strings.Repeat("a", 2<<20)
	if _, err := ParseList([]byte("TestA\nok  \tp\t1s\nTest" + long + "\n")); err == nil || !strings.Contains(err.Error(), "token too long") {
		t.Fatalf("ParseList: %v", err)
	}
	if _, err := ParseLog([]byte("--- PASS: TestA (1.00s)\nok  \tp\t1s\n" + long + "\n")); err == nil || !strings.Contains(err.Error(), "token too long") {
		t.Fatalf("ParseLog: %v", err)
	}
}

func TestACostsLineWithTheWrongFieldCountIsRefusedByName(t *testing.T) {
	noPanic(t, "ParseCosts", func() {
		for _, bad := range []string{"p\tTestA\n", "p\tTestA\t1\textra\n", "justonefield\n"} {
			if _, err := ParseCosts(bad); err == nil || !strings.Contains(err.Error(), "costs line 1: want pkg<TAB>Name<TAB>seconds") {
				t.Errorf("%q: %v", bad, err)
			}
		}
	})
}

func TestParseCosts(t *testing.T) {
	got, err := ParseCosts("# c\n\np\tTestA\t1.5\r\np\tTestB\t0\n")
	if err != nil {
		t.Fatal(err)
	}
	if got["p\tTestA"] != 1.5 || got["p\tTestB"] != 0 || len(got) != 2 {
		t.Fatalf("got %v", got)
	}
	for _, bad := range []string{"p\tTestA\n", "p\tTestA\tx\n", "p\tTestA\t-1\n"} {
		if _, err := ParseCosts(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestTheCommittedCostsFileParsesAndIsNotEmpty(t *testing.T) {
	c, err := EmbeddedCosts()
	if err != nil {
		t.Fatal(err)
	}
	if len(c) < 100 {
		t.Fatalf("only %d costs: the file was truncated or never generated", len(c))
	}
}

func TestParseLogKeepsTopLevelTimesPerPackage(t *testing.T) {
	log := "2026-12-19T09:08:00.5706238Z --- PASS: TestA (1.25s)\r\n" +
		"2026-12-19T09:08:00.5706238Z     --- PASS: TestA/sub (9.00s)\n" +
		"--- FAIL: TestB (2.00s)\n" +
		"2026-12-19T09:08:01.0000000Z ok  \texample.com/m\t3.3s\n" +
		"--- SKIP: TestC (0.00s)\nFAIL\texample.com/n\t1s\n"
	got, err := ParseLog([]byte(log))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"example.com/m\tTestA\t1.25\n", "example.com/m\tTestB\t2.00\n", "example.com/n\tTestC\t0.00\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "TestA/sub") {
		t.Errorf("a subtest was kept:\n%s", got)
	}
	if _, err := ParseLog([]byte("nothing\n")); err == nil || !strings.Contains(err.Error(), "no per-test time") {
		t.Fatalf("err = %v", err)
	}
}

func manyItems(n int) ([]Item, map[string]float64) {
	var items []Item
	costs := map[string]float64{}
	for i := 0; i < n; i++ {
		it := Item{"p", fmt.Sprintf("Test%03d", i)}
		items = append(items, it)
		if i%3 != 0 { // a third of them has no measured cost
			costs[it.key()] = float64(i%17) + 0.5
		}
	}
	return items, costs
}

func TestPlanIsAPartitionForEveryShardCount(t *testing.T) {
	items, costs := manyItems(100)
	for n := 1; n <= 8; n++ {
		plan, err := Plan(items, costs, n)
		if err != nil {
			t.Fatalf("n=%d: %v", n, err)
		}
		total := 0
		for _, s := range plan {
			total += len(s)
		}
		if len(plan) != n || total != len(items) {
			t.Fatalf("n=%d: %d shards holding %d of %d tests", n, len(plan), total, len(items))
		}
	}
}

func TestPlanBalancesByCostAndIsDeterministic(t *testing.T) {
	// the big one sorts LAST by name: only its cost puts it first
	items := []Item{{"p", "TestZBig"}, {"p", "TestS1"}, {"p", "TestS2"}, {"p", "TestS3"}}
	costs := map[string]float64{"p\tTestZBig": 30, "p\tTestS1": 10, "p\tTestS2": 10, "p\tTestS3": 10}
	plan, err := Plan(items, costs, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan[0]) != 1 || plan[0][0].Name != "TestZBig" || len(plan[1]) != 3 {
		t.Fatalf("plan = %v", plan)
	}
	again, _ := Plan([]Item{items[3], items[2], items[1], items[0]}, costs, 2)
	if !reflect.DeepEqual(plan, again) {
		t.Fatalf("input order changed the plan:\n%v\n%v", plan, again)
	}
}

func TestAnUnmeasuredTestCostsTheMeanSoItIsNotFree(t *testing.T) {
	items := []Item{{"p", "TestM1"}, {"p", "TestM2"}, {"p", "TestNew1"}, {"p", "TestNew2"}}
	costs := map[string]float64{"p\tTestM1": 10, "p\tTestM2": 10}
	plan, err := Plan(items, costs, 2)
	if err != nil {
		t.Fatal(err)
	}
	// mean = 10: every test weighs 10, two per shard. Were an unmeasured test
	// free, both would land on the lighter shard.
	if len(plan[0]) != 2 || len(plan[1]) != 2 {
		t.Fatalf("plan = %v", plan)
	}
}

func TestPlanRefusesBadCountAndMoreShardsThanTests(t *testing.T) {
	items, costs := manyItems(3)
	noPanic(t, "Plan(n=0)", func() {
		if _, err := Plan(items, costs, 0); err == nil || !strings.Contains(err.Error(), "shard count 0: need at least 1") {
			t.Fatalf("n=0: %v", err)
		}
	})
	if _, err := Plan(items, costs, 4); err == nil || !strings.Contains(err.Error(), "shard 4 of 4 is empty") {
		t.Fatalf("n=4 over 3 tests: %v", err)
	}
}

func TestPlanWithoutAnyCostUsesOneSecondEach(t *testing.T) {
	items, _ := manyItems(4)
	plan, err := Plan(items, nil, 2)
	if err != nil || len(plan[0]) != 2 || len(plan[1]) != 2 {
		t.Fatalf("plan = %v, err = %v", plan, err)
	}
}

func TestVerifyNamesTheTestThatIsInNoShardOrTwoOrWasNeverListed(t *testing.T) {
	items := []Item{{"p", "TestA"}, {"p", "TestB"}, {"p", "TestC"}}
	for name, tc := range map[string]struct {
		shards [][]Item
		want   string
	}{
		"left out":  {[][]Item{{{"p", "TestA"}}, {{"p", "TestB"}}}, "p TestC: listed 1, planned 0"},
		"twice":     {[][]Item{{{"p", "TestA"}, {"p", "TestB"}}, {{"p", "TestB"}, {"p", "TestC"}}}, "p TestB: listed 1, planned 2"},
		"invented":  {[][]Item{{{"p", "TestA"}, {"p", "TestB"}}, {{"p", "TestC"}, {"p", "TestZ"}}}, "p TestZ: planned but never listed"},
		"empty":     {[][]Item{{{"p", "TestA"}, {"p", "TestB"}, {"p", "TestC"}}, {}}, "shard 2 of 2 is empty"},
		"other pkg": {[][]Item{{{"p", "TestA"}, {"q", "TestB"}}, {{"p", "TestC"}}}, "q TestB: planned but never listed"},
	} {
		t.Run(name, func(t *testing.T) {
			err := Verify(items, tc.shards)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
	if err := Verify(items, [][]Item{{{"p", "TestA"}}, {{"p", "TestB"}, {"p", "TestC"}}}); err != nil {
		t.Fatalf("a true partition was refused: %v", err)
	}
}

func TestRunRegexpAnchorsAndQuotes(t *testing.T) {
	if got, want := RunRegexp([]string{"TestA", "TestB.c"}), `^(?:TestA|TestB\.c)$`; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestStartedReadsTopLevelRunLinesOnly(t *testing.T) {
	got := Started([]byte("=== RUN   TestA\r\n=== RUN   TestA/sub\n=== RUN   TestB\n--- PASS: TestC (0s)\n"))
	if !reflect.DeepEqual(got, map[string]bool{"TestA": true, "TestB": true}) {
		t.Fatalf("got %v", got)
	}
}

func TestMatrixNamesEveryShard(t *testing.T) {
	got, err := Matrix(3)
	if err != nil || got != "matrix={\"shard\":[1,2,3]}\nshards=3\n" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := Matrix(0); err == nil {
		t.Fatal("0 shards accepted")
	}
}

// fakeGo answers `go test -list` with the given tests, and `go test -v ... -run
// RE pkg` by printing "=== RUN" for every test RE selects, except those in skip.
func fakeGo(all map[string][]string, skip map[string]bool, runErr error, ran *[][]string) Runner {
	return func(args []string, w io.Writer) error {
		if args[1] == "-list" {
			var b bytes.Buffer
			for pkg, names := range all {
				for _, n := range names {
					b.WriteString(n + "\n")
				}
				fmt.Fprintf(&b, "ok  \t%s\t0.1s\n", pkg)
			}
			_, err := w.Write(b.Bytes())
			return err
		}
		*ran = append(*ran, args)
		pkg := args[len(args)-1]
		re := args[len(args)-2]
		for _, n := range all[pkg] {
			for _, alt := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(re, "^(?:"), ")$"), "|") {
				if alt == n && !skip[n] {
					fmt.Fprintf(w, "=== RUN   %s\n--- PASS: %s (0.00s)\n", n, n)
				}
			}
		}
		return runErr
	}
}

func TestRunExecutesOnlyItsShardAndTheShardsTogetherRunEverything(t *testing.T) {
	all := map[string][]string{"p": {"TestA", "TestB", "TestC", "TestD", "TestE"}}
	seen := map[string]int{}
	for s := 1; s <= 2; s++ {
		var ran [][]string
		var out bytes.Buffer
		_, err := Run(fakeGo(all, nil, nil, &ran), []string{"./..."}, s, 2, []string{"-race"}, nil, &out)
		if err != nil {
			t.Fatalf("shard %d: %v", s, err)
		}
		if len(ran) != 1 || ran[0][0] != "test" || ran[0][1] != "-v" || ran[0][2] != "-race" {
			t.Fatalf("shard %d ran %v", s, ran)
		}
		for n := range Started(out.Bytes()) {
			seen[n]++
		}
	}
	if len(seen) != 5 {
		t.Fatalf("shards ran %v, want all five", seen)
	}
	for n, c := range seen {
		if c != 1 {
			t.Errorf("%s ran %d times", n, c)
		}
	}
}

func TestRunFailsWhenAnAssignedTestNeverStarted(t *testing.T) {
	all := map[string][]string{"p": {"TestA", "TestB"}}
	var ran [][]string
	_, err := Run(fakeGo(all, map[string]bool{"TestA": true, "TestB": true}, nil, &ran), []string{"p"}, 1, 2, nil, nil, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "was assigned to this shard and never started") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunFailsWhenGoTestFailsAndWhenTheListingFails(t *testing.T) {
	all := map[string][]string{"p": {"TestA", "TestB"}}
	var ran [][]string
	_, err := Run(fakeGo(all, nil, errors.New("exit status 1"), &ran), []string{"p"}, 1, 2, nil, nil, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "p: exit status 1") {
		t.Fatalf("err = %v", err)
	}
	bad := func([]string, io.Writer) error { return errors.New("boom") }
	if _, err := Run(bad, []string{"p"}, 1, 2, nil, nil, io.Discard); err == nil || !strings.Contains(err.Error(), "go test -list failed") {
		t.Fatalf("err = %v", err)
	}
	junk := func(_ []string, w io.Writer) error { _, err := io.WriteString(w, "junk\n"); return err }
	if _, err := Run(junk, []string{"p"}, 1, 2, nil, nil, io.Discard); err == nil || !strings.Contains(err.Error(), "unexpected line") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunRefusesAShardOutsideTheRange(t *testing.T) {
	for _, s := range []int{0, 3, -1} {
		noPanic(t, "Run", func() {
			_, err := Run(nil, nil, s, 2, nil, nil, io.Discard)
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("shard %d is outside 1..2", s)) {
				t.Fatalf("shard %d: %v", s, err)
			}
		})
	}
}

func TestRunRefusesMoreShardsThanTests(t *testing.T) {
	all := map[string][]string{"p": {"TestA"}}
	var ran [][]string
	_, err := Run(fakeGo(all, nil, nil, &ran), []string{"p"}, 1, 2, nil, nil, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "is empty") || len(ran) != 0 {
		t.Fatalf("err = %v, ran %v", err, ran)
	}
}
