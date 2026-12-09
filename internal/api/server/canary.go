package server

// CanaryUncovered is untested on purpose: it lowers the module's coverage so
// the m0-009 canary PR shows the coverage gate failing. Never merge.
func CanaryUncovered(n int) int {
	if n > 10 {
		return n * 2
	}
	if n < 0 {
		return -n
	}
	return n + 1
}
