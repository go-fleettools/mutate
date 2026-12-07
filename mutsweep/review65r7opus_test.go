package main

import (
	"strings"
	"testing"
)

// Round-7 review (opus), of #65 at 77ea92a: the probe of its comment, as written.

var r7Two = strings.ReplaceAll(ciGuarded, "func One(", "func Two(")

func TestR7ProbeOneDisplacedCopyCancelsTwo(t *testing.T) {
	work := r6Start(t)
	ciPut(t, work, "o.go", r6Renamed)
	ciClean(t, "o.go", r6Renamed)
	ciPut(t, work, "t.go", r7Two)
	ciClean(t, "t.go", r7Two)
	ciCommit(t, work, "n.go", ciNone)
	ciWant(t, judged(t, work)) // 77ea92a: removed ["n.go:One  if with == nil"]
}
