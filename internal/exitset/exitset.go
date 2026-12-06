// Package exitset reads a list of process exit statuses such as "71-77,99" and
// classifies what a test command's exit status says about a mutant.
//
// Why: a mutant is CAUGHT only when the test command reports a test failure. A
// remote runner (`offload test`) exits 71-77 when the host is unreachable or
// overloaded; read as "failed", every such mutant would be a kill and the sweep a
// false green. The classification therefore names what is KNOWN to mean "a test
// failed" and treats every other non-zero status as unread.
package exitset

import (
	"fmt"
	"strconv"
	"strings"
)

// Defaults, as flag values so they print in --help.
//
// DefaultCaught is `go test`'s status for a test failure, a panic and a build
// failure (cmd/go, "Test packages"). DefaultUnread is the sysexits(3) range
// EX__BASE..EX__MAX, 64-78, which a runner uses for "the command line, the host
// or the protocol failed" -- never for a verdict about the code.
const (
	DefaultCaught = "1"
	DefaultUnread = "64-78"
)

// Set is a set of exit statuses.
type Set map[int]bool

// Parse reads "1", "71-77" or "1,64-78,99"; an empty list is the default. Only
// 1..255 are statuses a process can exit with, so anything else is an error
// rather than a set that quietly never matches.
func Parse(list, def string) (Set, error) {
	if strings.TrimSpace(list) == "" {
		list = def
	}
	s := Set{}
	for _, field := range strings.Split(list, ",") {
		field = strings.TrimSpace(field)
		lo, hi, isRange := strings.Cut(field, "-")
		if !isRange {
			hi = lo
		}
		a, errA := strconv.Atoi(lo)
		b, errB := strconv.Atoi(hi)
		if errA != nil || errB != nil || a < 1 || b > 255 || a > b {
			return nil, fmt.Errorf("%q is not an exit status or a range of them in 1-255 (as 71 or 71-77)", field)
		}
		for n := a; n <= b; n++ {
			s[n] = true
		}
	}
	return s, nil
}

// Overlap returns a status in both sets, or 0.
func Overlap(a, b Set) int {
	for n := 1; n <= 255; n++ {
		if a[n] && b[n] {
			return n
		}
	}
	return 0
}

// Kind is what a non-zero status of the test command means.
type Kind int

const (
	// Failed: the command reported a test failure; the mutant is caught.
	Failed Kind = iota
	// Unread: the command did not say whether a test failed.
	Unread
)

// Classify reads a non-zero status. A status below 1 is a command that never
// started or was killed by a signal (os/exec reports -1): it said nothing.
// A status in the unread set is unread even if the caught set also holds it.
func Classify(code int, caught, unread Set) Kind {
	if code < 1 || unread[code] || !caught[code] {
		return Unread
	}
	return Failed
}
