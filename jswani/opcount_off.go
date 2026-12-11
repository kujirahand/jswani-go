//go:build !jswani_opcount

package jswani

// opcountEnabled is false without the jswani_opcount tag, so the guarded
// call in vm.run() is dead code and eliminated at compile time.
const opcountEnabled = false

func countOp(instruction) {}
