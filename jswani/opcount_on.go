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
}
