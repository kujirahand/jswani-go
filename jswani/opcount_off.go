//go:build !jswani_opcount

package jswani

// opcountEnabled is false without the jswani_opcount tag, so the guarded
// call in vm.run() is dead code and eliminated at compile time.
const opcountEnabled = false

func countOp(instruction) {}

func countNewFast() {}

func countCtxSlim() {}

func countCallDirect() {}

func countNewMicro() {}

func countSplitStream() {}

func countSortSnapshot() {}

func countJoinPrealloc() {}

func countMathCall() {}

func countLeafCall() {}

// LeafCallCount returns the Issue #206 inline leaf call counter;
// without the jswani_opcount build tag it is always zero.
func LeafCallCount() uint64 {
	return 0
}

// MathCallCount returns the Issue #180 fused Math call counter;
// without the jswani_opcount build tag it is always zero.
func MathCallCount() uint64 {
	return 0
}

func countHasOwnCall() {}

// HasOwnCallCount returns the Issue #210 fused hasOwnProperty call
// counter; without the jswani_opcount build tag it is always zero.
func HasOwnCallCount() uint64 {
	return 0
}

// JoinPreallocCount returns the Issue #173 join-preallocation counter;
// without the jswani_opcount build tag it is always zero.
func JoinPreallocCount() uint64 {
	return 0
}

// SortSnapshotCount returns the Issue #171 snapshot-sort counter;
// without the jswani_opcount build tag it is always zero.
func SortSnapshotCount() uint64 {
	return 0
}

// SplitStreamCount returns the Issue #168 streaming-split counter;
// without the jswani_opcount build tag it is always zero.
func SplitStreamCount() uint64 {
	return 0
}

// CallPathCounts returns the Issue #35 call-path counters; without the
// jswani_opcount build tag they are always zero.
func CallPathCounts() (newFast, ctxSlim uint64) {
	return 0, 0
}

// CallDirectCount returns the Issue #78 callDirect counter; without the
// jswani_opcount build tag it is always zero.
func CallDirectCount() uint64 {
	return 0
}

// NewMicroCount returns the _newCall micro-context counter; without
// the jswani_opcount build tag it is always zero.
func NewMicroCount() uint64 {
	return 0
}
