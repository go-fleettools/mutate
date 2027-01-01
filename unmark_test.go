package main

import "testing"

// A marked error report is a test speaking, not the toolchain.
func TestAMarkedReportIsNoBuildFailure(t *testing.T) {
	if looksLikeBuildFailure("\x0f    a_test.go:3: build constraints exclude all Go files\x0e\n") {
		t.Error("a test's own report read as a build failure")
	}
}
