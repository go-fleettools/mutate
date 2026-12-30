package main

// manyShare says whether a file may hold several functions under the key of name
// ("file\x00key"): every init, and every function named _, has the key of the others.
//
// The gate knows a function by that key, a published guard's included, and asks nothing
// of who calls it. So a key that is not one function's own names none, and a guard gained
// under it is not known to be in the function that lost one.
func manyShare(name string) bool {
	return nameOf(name) == "init" || bareName(nameOf(name)) == "_"
}
