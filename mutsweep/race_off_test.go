//go:build !race

package main

// raceSlowdown scales time limits; it is 1 without the race detector.
const raceSlowdown = 1
