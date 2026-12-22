//go:build jswani_opcount

package jswani

import (
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
)

// opcountEnabled is a constant so that the guarded call in vm.run() is
// removed by the compiler in builds without the jswani_opcount tag.
const opcountEnabled = true

var opcount struct {
	mu     sync.RWMutex
	counts map[string]*uint64
}

// countOp records one execution of ins, keyed by its type name with any
// leading '*' removed so pointer and value receivers share a counter.
func countOp(ins instruction) {
	name := strings.TrimPrefix(reflect.TypeOf(ins).String(), "*")
	opcount.mu.RLock()
	c := opcount.counts[name]
	opcount.mu.RUnlock()
	if c == nil {
		opcount.mu.Lock()
		if opcount.counts == nil {
			opcount.counts = make(map[string]*uint64)
		}
		if c = opcount.counts[name]; c == nil {
			c = new(uint64)
			opcount.counts[name] = c
		}
		opcount.mu.Unlock()
	}
	atomic.AddUint64(c, 1)
}

// OpCounts returns a snapshot of the executed-instruction counts by type name.
func OpCounts() map[string]uint64 {
	opcount.mu.RLock()
	defer opcount.mu.RUnlock()
	res := make(map[string]uint64, len(opcount.counts))
	for k, c := range opcount.counts {
		res[k] = atomic.LoadUint64(c)
	}
	return res
}

// ResetOpCounts clears all instruction counters.
func ResetOpCounts() {
	opcount.mu.Lock()
	opcount.counts = nil
	opcount.mu.Unlock()
	atomic.StoreUint64(&newFastCount, 0)
	atomic.StoreUint64(&newMicroCount, 0)
	atomic.StoreUint64(&ctxSlimCount, 0)
	atomic.StoreUint64(&callDirectCount, 0)
	atomic.StoreUint64(&splitStreamCount, 0)
	atomic.StoreUint64(&sortSnapshotCount, 0)
	atomic.StoreUint64(&joinPreallocCount, 0)
	atomic.StoreUint64(&mathCallCount, 0)
	atomic.StoreUint64(&leafCallCount, 0)
	atomic.StoreUint64(&hasOwnCallCount, 0)
}

// Call-path counters for Issue #35: how many `new` expressions took the
// VM-internal _newCall fast path, and how many calls entered through
// pushCtxSlim. They prove the fast paths are actually exercised (the
// Issue #34 lesson), which instruction counts alone cannot show.
var newFastCount, ctxSlimCount, callDirectCount, newMicroCount uint64

func countNewFast() {
	atomic.AddUint64(&newFastCount, 1)
}

func countCtxSlim() {
	atomic.AddUint64(&ctxSlimCount, 1)
}

func countNewMicro() {
	atomic.AddUint64(&newMicroCount, 1)
}

var splitStreamCount uint64

func countSplitStream() {
	atomic.AddUint64(&splitStreamCount, 1)
}

var sortSnapshotCount uint64

func countSortSnapshot() {
	atomic.AddUint64(&sortSnapshotCount, 1)
}

var joinPreallocCount uint64

func countJoinPrealloc() {
	atomic.AddUint64(&joinPreallocCount, 1)
}

var mathCallCount uint64

func countMathCall() {
	atomic.AddUint64(&mathCallCount, 1)
}

// MathCallCount returns how many Math method calls were evaluated
// directly by the stackMathCall fusion (Issue #180). It is a separate
// function so the CallPathCounts signature stays unchanged.
func MathCallCount() uint64 {
	return atomic.LoadUint64(&mathCallCount)
}

var leafCallCount uint64

func countLeafCall() {
	atomic.AddUint64(&leafCallCount, 1)
}

// LeafCallCount returns how many leaf function calls were evaluated
// inline by the leafCall fusion (Issue #206).
func LeafCallCount() uint64 {
	return atomic.LoadUint64(&leafCallCount)
}

var hasOwnCallCount uint64

func countHasOwnCall() {
	atomic.AddUint64(&hasOwnCallCount, 1)
}

// HasOwnCallCount returns how many hasOwnProperty calls were evaluated
// directly by the stackHasOwnCall fusion (Issue #210). It is a separate
// function so the CallPathCounts signature stays unchanged.
func HasOwnCallCount() uint64 {
	return atomic.LoadUint64(&hasOwnCallCount)
}

// JoinPreallocCount returns how many Array.prototype.join calls on the
// dense fast path preallocated the result builder to the exact total
// length (Issue #173). It is a separate function so the CallPathCounts
// signature stays unchanged.
func JoinPreallocCount() uint64 {
	return atomic.LoadUint64(&joinPreallocCount)
}

// SortSnapshotCount returns how many Array.prototype.sort calls took
// the Issue #171 snapshot fast path for standard dense arrays.
func SortSnapshotCount() uint64 {
	return atomic.LoadUint64(&sortSnapshotCount)
}

// SplitStreamCount returns how many RegExp.prototype[Symbol.split]
// calls built their fields on the streaming match-pair path
// (Issue #168). It is a separate function so the CallPathCounts
// signature stays unchanged.
func SplitStreamCount() uint64 {
	return atomic.LoadUint64(&splitStreamCount)
}

func countCallDirect() {
	atomic.AddUint64(&callDirectCount, 1)
}

// CallPathCounts returns the current call-path counter values.
func CallPathCounts() (newFast, ctxSlim uint64) {
	return atomic.LoadUint64(&newFastCount), atomic.LoadUint64(&ctxSlimCount)
}

// CallDirectCount returns how many calls took the vm.callDirect fast
// path (Issue #78). It is a separate function so the CallPathCounts
// signature stays unchanged.
func CallDirectCount() uint64 {
	return atomic.LoadUint64(&callDirectCount)
}

// NewMicroCount returns how many _newCall constructions entered the
// constructor through pushCtxMicro. It is a separate function so the
// CallPathCounts signature stays unchanged.
func NewMicroCount() uint64 {
	return atomic.LoadUint64(&newMicroCount)
}
