package main

import "testing"

// The directories the free-space check asks about: a directory that is not set
// (GOCACHE) or that two names share (the run directory and the temporary one) is
// asked once or not at all, never as "".
func TestTheFreeSpaceCheckAsksEachDirectoryOnceAndNeverAnEmptyOne(t *testing.T) {
	old := freeBytes
	t.Cleanup(func() { freeBytes = old })

	cfg, _ := fixture(t, "")
	cfg.minFreeMB = 1
	t.Setenv("GOCACHE", "")
	t.Setenv("TMPDIR", cfg.runDir())

	asked := map[string]int{}
	freeBytes = func(dir string) (uint64, error) { asked[dir]++; return 1 << 40, nil }
	if err := checkFreeSpace(cfg); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[cfg.runDir()] != 1 {
		t.Errorf("asked %v, want the one directory %q asked once", asked, cfg.runDir())
	}
}
