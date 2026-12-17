package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("the write crashed instead of returning an error (%T)", r)
			}
		}()
		done <- changeLedger(root, func(*ledger) { called = true })
	}()
	select {
	case err = <-done:
	case <-time.After(10 * time.Second):
		held() // lets the waiting writer end
		<-done
		t.Fatal("the wait for the lock was not bounded")
	}
	if err == nil {
		t.Fatal("a ledger change went through while another writer held the lock")
	}
	if strings.Contains(err.Error(), "crashed") {
		t.Fatal(err)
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
	_, err = lockLedger(filepath.Join(common, "no-such-dir"))
	if err == nil {
		t.Fatal("a lock was had in a directory that does not exist")
	}
	// ⛔ The open's own error, not a later one: without the check the nil file fails
	// in the lock call with another error.
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("not the error of the open: %v", err)
	}
}

// A lock that fails for a reason other than "held" ends the wait at once with that
// error, and does not go on to the deadline.
func TestALedgerLockThatFailsEndsTheWaitWithItsError(t *testing.T) {
	work := ciRepo(t)
	common, err := commonDir(rootOf(t, work))
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	old, oldWait := tryLockFn, ledgerLockWait
	tryLockFn = func(*os.File) (bool, error) { return false, boom }
	ledgerLockWait = 5 * time.Second
	defer func() { tryLockFn, ledgerLockWait = old, oldWait }()
	start := time.Now()
	if _, err := lockLedger(common); !errors.Is(err, boom) {
		t.Fatalf("not the error of the lock: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("it waited for the deadline after a failure: %s", time.Since(start))
	}
}
