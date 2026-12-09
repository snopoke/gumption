package server

import "testing"

// TestCanaryFails fails on purpose: the m0-009 canary PR must show a red
// check. Never merge.
func TestCanaryFails(t *testing.T) {
	t.Fatal("m0-009 canary: this test fails on purpose")
}
