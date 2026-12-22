package jswani

import "testing"

// TestPendingStashCoAlloc checks the effect of deferred stash
// materialisation (Issue #216): the activation stash of a closure factory
// is materialised in the allocation of the closure that captures it, a
// stash that is never captured is never allocated, and every pending slot
// is released when the script finishes.
func TestPendingStashCoAlloc(t *testing.T) {
	r := New()
	_, err := r.RunString(`
function makeCounter(s) { let v = s; return function () { return ++v; }; }
function noCapture(n) { let a = n; if (n < 0) { return () => a; } { let b = a + 1; if (n < 0) return () => b; return b; } }
var fns = [];
`)
	if err != nil {
		t.Fatal(err)
	}
	vm := r.vm
	allocs, coAllocs, pending := vm.stashAllocs, vm.stashCoAllocs, vm.stashPending
	v, err := r.RunString(`
for (var i = 0; i < 1000; i++) { fns.push(makeCounter(i)); noCapture(i); }
var s = 0;
for (var j = 0; j < fns.length; j++) { s += fns[j](); }
s
`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "500500" {
		t.Fatalf("result: got %s, want 500500", got)
	}
	if d := vm.stashAllocs - allocs; d > 10 {
		t.Errorf("separate stash allocations: got %d, want ~0", d)
	}
	if d := vm.stashCoAllocs - coAllocs; d < 1000 {
		t.Errorf("co-allocated stashes: got %d, want >= 1000", d)
	}
	if d := vm.stashPending - pending; d < 3000 {
		t.Errorf("pending stashes: got %d, want >= 3000", d)
	}
	if vm.pendH != 0 || vm.pendV != 0 {
		t.Errorf("pending slots not released: pendH=%d pendV=%d", vm.pendH, vm.pendV)
	}
}
