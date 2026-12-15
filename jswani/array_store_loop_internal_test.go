package jswani

import (
	"sync"
	"testing"
)

func compileStoreLoopTest(t *testing.T, src string, on bool) *Program {
	t.Helper()
	old := enableArrayStoreLoopFusion
	enableArrayStoreLoopFusion = on
	defer func() { enableArrayStoreLoopFusion = old }()
	p, err := Compile("array-store-loop.js", src, false)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func storeLoopCount(p *Program) int {
	n := 0
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			if _, ok := ins.(*arrayStoreLoop); ok {
				n++
			}
		}
	})
	return n
}

// fillBody is the canonical eligible loop: a constant element store
// driven by a regIncDec update (the nsieve fill loop shape).
const fillBody = `
	var a = new Array(n + 1);
	for (var i = 2; i <= n; i++) {
		a[i] = true;
	}
	var c = 0;
	for (var i = 2; i <= n; i++) {
		if (a[i]) { c++; }
	}
	return c;`

// sieveBody is the full nsieve shape: the fill loop plus the scan loop
// whose inner marking loop updates by a slot stride (k += i).
const sieveBody = `
	var flags = new Array(m + 1);
	var i;
	for (i = 2; i <= m; i++) {
		flags[i] = true;
	}
	var count = 0;
	for (i = 2; i <= m; i++) {
		if (flags[i]) {
			for (var k = i + i; k <= m; k += i) {
				flags[k] = false;
			}
			count++;
		}
	}
	return count;`

func TestArrayStoreLoopEmission(t *testing.T) {
	src := `function f(n){` + fillBody + `} f(50)`
	if n := storeLoopCount(compileStoreLoopTest(t, src, false)); n != 0 {
		t.Fatalf("fusion off: %d loops", n)
	}
	if n := storeLoopCount(compileStoreLoopTest(t, src, true)); n != 1 {
		t.Fatalf("fusion on: %d loops, want 1", n)
	}
	src = `function f(m){` + sieveBody + `} f(100)`
	if n := storeLoopCount(compileStoreLoopTest(t, src, true)); n != 2 {
		t.Fatalf("sieve: %d loops, want 2 (fill + marking)", n)
	}
}

func TestArrayStoreLoopEmissionNegative(t *testing.T) {
	cases := map[string]string{
		// The stored value is not a constant.
		"non-constant value": `function f(n){ var a = new Array(n); var v = 1; for (var i = 0; i < n; i++) { a[i] = v; } return a.length } f(10)`,
		// Two stores in the body.
		"two stores": `function f(n){ var a = new Array(n); var b = new Array(n); for (var i = 0; i < n; i++) { a[i] = 1; b[i] = 2; } return a.length } f(10)`,
		// The store index is not the induction variable.
		"other index": `function f(n){ var a = new Array(n); var j = 0; for (var i = 0; i < n; i++) { a[j] = 1; } return a.length } f(10)`,
		// An extra statement after the store.
		"extra statement": `function f(n){ var a = new Array(n); var s = 0; for (var i = 0; i < n; i++) { a[i] = 1; s += 1; } return s } f(10)`,
		// i += 2 is not a +-1 update nor a slot-stride add.
		"step two": `function f(n){ var a = new Array(n); for (var i = 0; i < n; i += 2) { a[i] = 1; } return a.length } f(10)`,
		// k += k: the stride operand is the induction variable itself.
		"self stride": `function f(n){ var a = new Array(n); for (var k = 1; k < n; k += k) { a[k] = 1; } return a.length } f(10)`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if n := storeLoopCount(compileStoreLoopTest(t, src, true)); n != 0 {
				t.Fatalf("%d loops fused, want 0", n)
			}
		})
	}
}

func TestArrayStoreLoopDifferential(t *testing.T) {
	cases := []string{
		// Canonical fill, several sizes (5000 crosses chunk boundaries).
		`function f(n){` + fillBody + `} f(50)`,
		`function f(n){` + fillBody + `} f(0)`,
		`function f(n){` + fillBody + `} f(5000)`,
		// Full sieve: pi(1000) = 168, pi(10000) = 1229.
		`function f(m){` + sieveBody + `} f(1000)`,
		`function f(m){` + sieveBody + `} f(10000)`,
		// Countdown store loop (form A, rGt with delta -1).
		`function f(){ var a = new Array(6); for (var i = 5; i > 0; i--) { a[i] = 7; } return a.join(",") } f()`,
		// Non-constant store in a countdown (differential only).
		`function f(){ var a = new Array(6); for (var i = 5; i > 0; i--) { a[i] = i * 10; } return a.join(",") } f()`,
		// Countdown to a negative bound: indices below zero become
		// named properties; the fused loop must hand over mid-loop.
		`function f(){ var a = new Array(5); for (var i = 3; i >= -2; i--) { a[i] = 7; } return [a.length, a[0], a["-1"], a["-2"]].join(",") } f()`,
		// Bound beyond the array length: the generic path extends the
		// array; the fused loop must hand over at the length edge.
		`function f(){ var a = new Array(3); for (var i = 0; i <= 10; i++) { a[i] = true; } return [a.length, a[10]].join(",") } f()`,
		// Stride loop (form B) with a plain stride.
		`function f(){ var a = new Array(20); var s = 3; for (var k = 0; k < 20; k += s) { a[k] = 1; } var c = 0; for (var i = 0; i < 20; i++) { if (a[i] === 1) { c++; } } return c } f()`,
		// Stride held in a slot the outer loop rewrites between
		// entries of the inner loop.
		`function f(){ var a = new Array(30); for (var s = 1; s <= 3; s++) { for (var k = 0; k < 30; k += s) { a[k] = s; } } return a.join(",") } f()`,
		// Non-numeric stride: numStackBin deoptimises; so must we.
		`function f(){ var a = new Array(5); var s = "2"; for (var k = 0; k < 5; k += s) { a[k] = 1; } return [typeof k, a.length].join(",") } f()`,
		// Fractional induction start: named-property stores, deopt.
		`function f(){ var a = new Array(5); for (var i = 0.5; i < 3; i++) { a[i] = true; } return [a["0.5"], a["1.5"], a.length].join(",") } f()`,
		// Integral float induction start (float write-back path).
		`function f(){ var a = new Array(5); for (var i = Math.sqrt(4); i < 5; i++) { a[i] = 1; } return a.join(",") } f()`,
		// Stored values of several kinds.
		`function f(){ var a = new Array(4); var o = {x: 1}; for (var i = 0; i < 4; i++) { a[i] = o; } return a[3] === o } f()`,
		`function f(){ var a = new Array(4); for (var i = 0; i < 4; i++) { a[i] = "s"; } return a.join(",") } f()`,
		`function f(){ var a = new Array(4); for (var i = 0; i < 4; i++) { a[i] = undefined; } return [a.length, Object.keys(a).length].join(",") } f()`,
		// Receiver is not an array: deopt.
		`function f(){ var a = {}; for (var i = 0; i < 3; i++) { a[i] = true; } return Object.keys(a).length } f()`,
		`function f(){ var a = "abc"; for (var i = 0; i < 3; i++) { a[i] = "x"; } return a } f()`,
		// A setter on Array.prototype intercepts hole writes: deopt.
		`function f(){ var hits = 0; Object.defineProperty(Array.prototype, "5", { set: function(v) { hits++; }, configurable: true }); var a = new Array(10); for (var i = 0; i < 10; i++) { a[i] = true; } delete Array.prototype[5]; return [hits, Object.keys(a).length].join(",") } f()`,
		// A data property on Array.prototype: hole writes shadow it
		// with an own property, exactly like the generic path.
		`function f(){ Array.prototype[7] = "proto"; var a = new Array(10); for (var i = 0; i < 10; i++) { a[i] = true; } var own = a.hasOwnProperty(7) + "," + a[7]; delete Array.prototype[7]; return own } f()`,
		// An accessor element on the array itself: deopt.
		`function f(){ var a = new Array(6); var hits = 0; Object.defineProperty(a, "3", { set: function(v) { hits++; }, configurable: true }); for (var i = 0; i < 6; i++) { a[i] = true; } return hits } f()`,
		// A non-writable element: sloppy stores are ignored.
		`function f(){ var a = new Array(6); Object.defineProperty(a, "3", { value: 9, writable: false, configurable: true }); for (var i = 0; i < 6; i++) { a[i] = true; } return a[3] } f()`,
		// Frozen and sealed arrays: deopt; sloppy stores are ignored.
		`function f(){ var a = Object.freeze(new Array(4)); for (var i = 0; i < 4; i++) { a[i] = true; } return Object.keys(a).length } f()`,
		`function f(){ var a = Object.seal([1, 2, 3]); for (var i = 0; i < 3; i++) { a[i] = 9; } return a.join(",") } f()`,
		`function f(){ var a = Object.preventExtensions([1, 2, 3]); for (var i = 0; i < 3; i++) { a[i] = 9; } return a.join(",") } f()`,
		// Strict-mode store into a frozen array throws.
		`function f(){ "use strict"; var a = Object.freeze(new Array(4)); try { for (var i = 0; i < 4; i++) { a[i] = true; } return "no-throw"; } catch (e) { return e.name; } } f()`,
		// Sparse migration: strided writes into a large fresh array
		// convert it to sparse storage on the generic path; the fused
		// loop (form B, stride = the outer induction variable) must
		// hand over instead of writing densely.
		`function f(){ var a = new Array(100000); for (var i = 5000; i < 5001; i++) { for (var k = i; k < 100000; k += i) { a[k] = 1; } } return [a.length, a[5000], a[95000], Object.keys(a).length].join(",") } f()`,
		// The same migration with a constant stride (this shape does
		// not currently fuse; differential coverage only).
		`function f(){ var a = new Array(100000); for (var k = 5000; k < 100000; k += 5000) { a[k] = 1; } return [a.length, a[5000], a[95000], Object.keys(a).length].join(",") } f()`,
		// Dense fill of a large array (growth + chunking).
		`function f(){ var a = new Array(20000); for (var i = 0; i < 20000; i++) { a[i] = i % 7; } var s = 0; for (var i = 0; i < 20000; i++) { s += a[i]; } return s } f()`,
		// Zero iterations.
		`function f(){ var a = new Array(3); for (var i = 5; i < 3; i++) { a[i] = true; } return a.length } f()`,
		// The loop variable is read after the loop.
		`function f(){ var a = new Array(10); var i; for (i = 0; i < 10; i++) { a[i] = 1; } return i } f()`,
		// A generator containing an eligible loop.
		`function* f(){ var a = new Array(5); for (var i = 0; i < 5; i++) { a[i] = i; } yield a.join(","); } var g = f(); g.next().value`,
		// The same loop shape in a nested function.
		`function g(n){ var a = new Array(n); for (var i = 0; i < n; i++) { a[i] = 2; } return a } g(7).join(",")`,
	}
	for i, src := range cases {
		t.Run(string(rune('A'+i)), func(t *testing.T) {
			run := func(on bool) string {
				r := New()
				v, err := r.RunProgram(compileStoreLoopTest(t, src, on))
				if err != nil {
					return "err:" + err.Error()
				}
				return v.String()
			}
			off, on := run(false), run(true)
			if off != on {
				t.Fatalf("off=%q on=%q\nsrc: %s", off, on, src)
			}
		})
	}
}

// TestArrayStoreLoopDeoptEmitted pins the deopt coverage of the
// differential suite: each program below must actually fuse, so
// running it necessarily passes through the fused instruction's guard
// failure and delegation to the original instructions.
func TestArrayStoreLoopDeoptEmitted(t *testing.T) {
	cases := map[string]string{
		"object receiver": `function f(){ var a = {}; for (var i = 0; i < 3; i++) { a[i] = true; } return Object.keys(a).length } f()`,
		"proto setter":    `function f(){ Object.defineProperty(Array.prototype, "5", { set: function(v) {}, configurable: true }); var a = new Array(10); for (var i = 0; i < 10; i++) { a[i] = true; } delete Array.prototype[5]; return 0 } f()`,
		"frozen":          `function f(){ var a = Object.freeze(new Array(4)); for (var i = 0; i < 4; i++) { a[i] = true; } return 0 } f()`,
		"fractional ind":  `function f(){ var a = new Array(5); for (var i = 0.5; i < 3; i++) { a[i] = true; } return 0 } f()`,
		"beyond length":   `function f(){ var a = new Array(3); for (var i = 0; i <= 10; i++) { a[i] = true; } return a.length } f()`,
		"sparse stride":   `function f(){ var a = new Array(100000); for (var i = 5000; i < 5001; i++) { for (var k = i; k < 100000; k += i) { a[k] = 1; } } return a.length } f()`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			if n := storeLoopCount(compileStoreLoopTest(t, src, true)); n != 1 {
				t.Fatalf("%d loops fused, want 1 (deopt coverage lost)", n)
			}
		})
	}
}

// TestArrayStoreLoopInternalState pins the internal representation
// after fused execution: a dense fill must leave the same objCount
// and backing length the generic path leaves, and the sparse-density
// hand-over must leave the array in sparse storage, exactly as if
// the generic loop had run.
func TestArrayStoreLoopInternalState(t *testing.T) {
	run := func(src string, on bool) Value {
		r := New()
		p := compileStoreLoopTest(t, src, on)
		if on && storeLoopCount(p) == 0 {
			t.Fatal("no loop fused; the state assertions would be vacuous")
		}
		v, err := r.RunProgram(p)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	fill := `function f(){ var a = new Array(20000); for (var i = 0; i < 20000; i++) { a[i] = 1; } return a } f()`
	arrOf := func(v Value) *arrayObject {
		obj, ok := asObject(v)
		if !ok {
			t.Fatal("result is not an object")
		}
		arr, ok := obj.self.(*arrayObject)
		if !ok {
			t.Fatalf("result self is %T, want *arrayObject", obj.self)
		}
		return arr
	}
	off, on := arrOf(run(fill, false)), arrOf(run(fill, true))
	if off.objCount != on.objCount || len(off.values) != len(on.values) || off.length != on.length {
		t.Fatalf("fill state differs: off objCount=%d values=%d length=%d, on objCount=%d values=%d length=%d",
			off.objCount, len(off.values), off.length, on.objCount, len(on.values), on.length)
	}
	if on.objCount != 20000 {
		t.Fatalf("objCount = %d, want 20000", on.objCount)
	}

	// Holes inside already-materialised storage: a[9] materialises
	// values up to index 9, so the fused fill writes holes through
	// the in-storage branch, whose objCount maintenance the generic
	// path performs in _setOwnIdx.
	holey := `function f(){ var a = new Array(10); a[9] = 1; for (var i = 0; i < 10; i++) { a[i] = 2; } return a } f()`
	hoff, hon := arrOf(run(holey, false)), arrOf(run(holey, true))
	if hoff.objCount != hon.objCount || hon.objCount != 10 {
		t.Fatalf("holey fill: off objCount=%d, on objCount=%d, want both 10", hoff.objCount, hon.objCount)
	}

	sparse := `function f(){ var a = new Array(100000); for (var i = 5000; i < 5001; i++) { for (var k = i; k < 100000; k += i) { a[k] = 1; } } return a } f()`
	obj, _ := asObject(run(sparse, true))
	if _, ok := obj.self.(*sparseArrayObject); !ok {
		t.Fatalf("sparse hand-over: self is %T, want *sparseArrayObject", obj.self)
	}
}

func TestArrayStoreLoopInterrupt(t *testing.T) {
	r := New()
	started := make(chan struct{})
	done := make(chan struct{})
	if err := r.Set("notify", func() { close(started) }); err != nil {
		t.Fatal(err)
	}
	src := `notify(); function f(){ var a = new Array(200000000); for (var i = 0; i < 200000000; i++) { a[i] = 1; } return i } f()`
	p := compileStoreLoopTest(t, src, true)
	if storeLoopCount(p) == 0 {
		t.Fatal("no loop fused")
	}
	go func() { defer close(done); <-started; r.Interrupt("array-store-loop-interrupt") }()
	_, err := r.RunProgram(p)
	<-done
	if e, ok := err.(*InterruptedError); !ok || e.Value() != "array-store-loop-interrupt" {
		t.Fatalf("unexpected interrupt: %v", err)
	}
}

func TestArrayStoreLoopSharedProgram(t *testing.T) {
	src := `function f(m){` + sieveBody + `} f(2000)`
	p := compileStoreLoopTest(t, src, true)
	if storeLoopCount(p) == 0 {
		t.Fatal("no loop fused")
	}
	want, err := New().RunProgram(compileStoreLoopTest(t, src, false))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				r := New()
				v, err := r.RunProgram(p)
				if err != nil {
					t.Errorf("run: %v", err)
					return
				}
				if v.String() != want.String() {
					t.Errorf("got %q want %q", v, want)
					return
				}
			}
		}()
	}
	wg.Wait()
}
