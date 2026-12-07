//go:build race

package main

// raceSlowdown scales time limits: the race detector makes the parser several
// times slower, and the limit is about the plain build.
const raceSlowdown = 20
