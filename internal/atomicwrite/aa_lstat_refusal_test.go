package atomicwrite

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
)

// The file name sorts first so this runs before any other test that reads a
// missing path: a ReadBounded that lets an Lstat failure through must be
// reported here as an assertion, not found as a nil-FileInfo crash elsewhere.
func TestAaReadBoundedRefusesWhenLstatFails(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "absent")
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("the Lstat failure was not refused before use: %v", r)
		}
	}()
	b, err := ReadBounded(missing, 10)
	if err == nil {
		t.Fatalf("ReadBounded of a missing file answered %q and no error", b)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error %v; want it to wrap fs.ErrNotExist", err)
	}
	if b != nil {
		t.Errorf("bytes %q returned beside an error", b)
	}
}
