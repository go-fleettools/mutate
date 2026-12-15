package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

// mutate#83 review round 4 (opus, at f0a507e): changeLedger renamed the ledger and then
// wrote the marker, with no lock, and every gitpush now writes the ledger. Two writers
// that interleaved left the marker out of step with the ledger, and every later read
// said "altered".

// Many writers at once end with every change present and a marker that matches.
func TestConcurrentLedgerWritersLoseNothingAndKeepTheMarkerInStep(t *testing.T) {
	work := ciRepo(t)
	root := rootOf(t, work)
	const n = 24
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i%2 == 0 {
				errs[i] = addToLedger(root, fmt.Sprintf("b%d", i), []ledgerEntry{{File: "f.go", Fn: fmt.Sprint(i), Cond: "c", Body: "b"}})
				return
			}
			errs[i] = changeLedger(root, func(l *ledger) { l.Pushed = append(l.Pushed, fmt.Sprintf("%040d", i)) })
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("writer %d: %v", i, err)
		}
	}
	l, err := readLedger(root)
	if err != nil {
		t.Fatalf("the marker is out of step with the ledger: %v", err)
	}
	for i := range n {
		if i%2 == 0 {
			if len(l.Branches[fmt.Sprintf("b%d", i)]) != 1 {
				t.Errorf("the change of writer %d was lost: %v", i, l.Branches)
			}
		} else if !slices.Contains(l.Pushed, fmt.Sprintf("%040d", i)) {
			t.Errorf("the change of writer %d was lost: %v", i, l.Pushed)
		}
	}
}

// A lock another writer holds is waited for, bounded, and then an ERROR: never a write
// without it.
func TestALedgerLockNotHadInTimeRefusesTheWrite(t *testing.T) {
	work := ciRepo(t)
	root := rootOf(t, work)
	common, err := commonDir(root)
	if err != nil {
		t.Fatal(err)
	}
	held, err := lockLedger(common)
	if err != nil {
		t.Fatal(err)
	}
	old := ledgerLockWait
	ledgerLockWait = 60 * time.Millisecond
	defer func() { ledgerLockWait = old }()
	called := false
	start := time.Now()
	err = changeLedger(root, func(*ledger) { called = true })
	if err == nil {
		t.Fatal("a ledger change went through while another writer held the lock")
	}
	if called {
		t.Error("the change ran without the lock")
	}
	if time.Since(start) < 50*time.Millisecond {
		t.Errorf("it did not wait for the lock: %s", time.Since(start))
	}
	held()
	if err := changeLedger(root, func(*ledger) {}); err != nil {
		t.Fatalf("the lock was not released: %v", err)
	}
}

// A lock file that cannot be opened is an error, not a write without a lock.
func TestALedgerLockThatCannotBeOpenedRefusesTheWrite(t *testing.T) {
	work := ciRepo(t)
	root := rootOf(t, work)
	common, err := commonDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockLedger(filepath.Join(common, "no-such-dir")); err == nil {
		t.Fatal("a lock was had in a directory that does not exist")
	}
}
