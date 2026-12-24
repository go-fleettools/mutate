package main

import (
	"bytes"
	"io"
	"testing"
)

// endless is a reader that has no end and counts the bytes asked of it.
type endless struct{ asked int }

func (e *endless) Read(p []byte) (int, error) {
	e.asked += len(p)
	for i := range p {
		p[i] = 'x'
	}
	return len(p), nil
}

// The bound on a sibling is on the bytes ASKED of the file, not on a length looked at
// after it was all read: a reader without an end is refused, and no more than the
// bound plus the one byte that proves it was over is ever requested (#91 N4).
func TestAReaderWithNoEndIsNeverAskedForMoreThanTheBoundPlusOne(t *testing.T) {
	r := &endless{}
	if got := readSiblingBounded(r); got != nil {
		t.Errorf("a reader with no end read as %d bytes, want none", len(got))
	}
	if r.asked > siblingBytes+1 {
		t.Errorf("%d bytes were asked of the reader, want at most %d", r.asked, siblingBytes+1)
	}
	if r.asked < siblingBytes+1 {
		t.Errorf("%d bytes were asked of the reader, want the %d that show it is over the bound", r.asked, siblingBytes+1)
	}
}

// A reader of exactly the bound is read whole, one byte over it is refused.
func TestAReaderOfExactlyTheBoundIsReadWhole(t *testing.T) {
	if got := readSiblingBounded(bytes.NewReader(make([]byte, siblingBytes))); len(got) != siblingBytes {
		t.Errorf("exactly %d bytes read as %d", siblingBytes, len(got))
	}
	if got := readSiblingBounded(bytes.NewReader(make([]byte, siblingBytes+1))); got != nil {
		t.Errorf("%d bytes read as %d, want none", siblingBytes+1, len(got))
	}
	if got := readSiblingBounded(io.MultiReader(bytes.NewReader([]byte("ab")), failing{})); got != nil {
		t.Errorf("a reader that fails read as %q, want none", got)
	}
}

type failing struct{}

func (failing) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
