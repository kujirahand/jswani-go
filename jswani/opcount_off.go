//go:build !jswani_opcount

package jswani

// opcountEnabled is false without the jswani_opcount tag, so the guarded
// call in vm.run() is dead code and eliminated at compile time.
const opcountEnabled = false

func countOp(instruction) {}

func countNewFast() {}

func countCtxSlim() {}

// CallPathCounts returns the Issue #35 call-path counters; without the
// jswani_opcount build tag they are always zero.
func CallPathCounts() (newFast, ctxSlim uint64) {
	return 0, 0
}
