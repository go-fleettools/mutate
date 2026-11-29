// Package costly is the pattern of the pflag survivors of 2026-11-29: an early
// return on empty input in front of a path that allocates. Deleting it changes
// no RESULT a lazy test reads, only the cost.
package costly

import "sort"

// Names returns the keys of m in order.
func Names(m map[string]int) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m)+1)
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
