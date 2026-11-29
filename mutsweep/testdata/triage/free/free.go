// Package free holds a redundant guard that costs nothing: the loop below it
// already does nothing on empty input, and allocates nothing either way.
package free

// Sum adds the values of m.
func Sum(m map[string]int) int {
	if len(m) == 0 {
		return 0
	}
	total := 0
	for _, v := range m {
		total += v
	}
	return total
}
