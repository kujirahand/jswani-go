package jswani

import "testing"

// Tests for the form C extension of arrayStoreLoop (Issue #164): a
// slot-stride update `k += s` whose stride lives in a numeric slot,
// so the update is the _nOp3 form instead of a numStackBin:
//
//	loadNumStack{tmp, k}; _nOp3{'+', a: tmp(k), b: slot(s)};
//	_nAdd{tmp}; storeNumStack{tmp, k}
//
// The stride binding is slot-allocated (finaliseVarAlloc) when it is
// a function-scope var whose accesses are predominantly numeric —
// a plain local stride, a var initialised from a parameter, or an
// outer variable the compiler slots (the sieve variant below).

// strideSieveBody is a sieve-marking kernel whose stride variable
// is slot-allocated: i is never used as an element index (the fill
// and the scan use a different variable j), so its accesses are
// predominantly numeric and finaliseVarAlloc slots it. The marking
// loop's stride read is then a numeric-slot read (form C), unlike
// sieveBody (Issue #162), where i is read by `if (flags[i])` — an
// index use — and stays on the stack (form B). Marking the
// multiples of every i still leaves exactly the primes flagged, so
// the count is pi(m).
const strideSieveBody = `
	var flags = new Array(m + 1);
	for (var j = 2; j <= m; j++) {
		flags[j] = true;
	}
	for (var i = 2; i <= m; i++) {
		for (var k = i + i; k <= m; k += i) {
			flags[k] = false;
		}
	}
	var count = 0;
	for (var j = 2; j <= m; j++) {
		if (flags[j]) {
			count++;
		}
	}
	return count;`

func TestArrayStoreStrideEmission(t *testing.T) {
	// wantC pins how many of the fused loops use the form C
	// update specifically: a total count alone is not enough,
	// because a case with a form A loop alongside (sieve marking)
	// would still pass if the form C match silently stopped
	// working (the review of this issue).
	cases := map[string]struct {
		src   string
		want  int
		wantC int
	}{
		// A plain local stride: s is slot-allocated because its
		// only access is the numeric update read.
		"plain local stride": {
			`function f(){ var a = new Array(200); var s = 3; for (var k = 0; k < 200; k += s) { a[k] = 1; } return a.length } f()`, 1, 1,
		},
		// The marking kernel: the fill loop fuses as form A and
		// the marking loop as form C (its stride is the slotted
		// outer variable).
		"sieve marking": {
			`function f(m){` + strideSieveBody + `} f(100)`, 2, 1,
		},
		// Marking only, no fill: the one fused loop is form C.
		"marking only": {
			`function f(n){ var flags = new Array(n); for (var i = 2; i < n; i++) { for (var k = i + i; k <= n; k += i) { flags[k] = false; } } return flags.length } f(10)`, 1, 1,
		},
		// A stride var initialised from a parameter. (The
		// receiver is a local array: a parameter receiver is
		// outside the matcher's scope for every form, as the
		// store's receiver must be a plain stack local.)
		"param copied to var": {
			`function f(n, s0){ var a = new Array(n); var s = s0; var x = s * 2; for (var k = 0; k < n; k += s) { a[k] = 0; } return a.length + x } f(100, 3)`, 1, 1,
		},
		// The plain-assignment spelling of the same update.
		"assign form": {
			`function f(n){ var a = new Array(n); var s = 3; var x = s * 2; for (var k = 0; k < n; k = k + s) { a[k] = 0; } return a.length + x } f(100)`, 1, 1,
		},
		// Inclusive bound.
		"inclusive bound": {
			`function f(){ var a = new Array(200); var s = 3; for (var k = 0; k <= 200; k += s) { a[k] = 1; } return a.length } f()`, 1, 1,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if n := storeLoopCount(compileStoreLoopTest(t, c.src, false)); n != 0 {
				t.Fatalf("fusion off: %d loops", n)
			}
			p := compileStoreLoopTest(t, c.src, true)
			if n := storeLoopCount(p); n != c.want {
				t.Fatalf("fusion on: %d loops, want %d", n, c.want)
			}
			if n := storeLoopFormCCount(p); n != c.wantC {
				t.Fatalf("fusion on: %d form C loops, want %d", n, c.wantC)
			}
		})
	}
}

func TestArrayStoreStrideEmissionNegative(t *testing.T) {
	cases := map[string]string{
		// The receiver is a local array in every case below, so
		// each case reaches the update-shape checks it is named
		// for: with a parameter receiver the matcher declines at
		// its receiver check and the update is never examined.
		// (The first five cases originally used a parameter
		// receiver, which left the update rejection itself
		// unverified — the review of this issue.)
		//
		// A subtraction update is a different _nOp3 (form B does
		// not accept '-' either).
		"countdown subtract": `function f(n){ var a = new Array(n); var s = 3; var x = s * 2; for (var k = n; k > 0; k -= s) { a[k] = 0; } return a.length + x } f(100)`,
		// Swapped operands never become an _nOp3 at all.
		"swapped operands": `function f(n){ var a = new Array(n); var s = 3; var x = s * 2; for (var k = 0; k < n; k = s + k) { a[k] = 0; } return a.length + x } f(100)`,
		// A captured stride lives in the stash, not a numeric
		// slot: the update reads it with loadNumStash.
		"captured stride": `function f(n){ var a = new Array(n); var s = 3; var g = function() { return s; }; for (var k = 0; k < n; k += s) { a[k] = 0; } return g() } f(100)`,
		// A parameter stride is read through captureBinary, a
		// different instruction family (Issue #164 docs).
		"param stride": `function f(n, s){ var a = new Array(n); for (var k = s; k < n; k += s) { a[k] = 0; } return a.length } f(100, 3)`,
		// The update stores into a different variable than the
		// induction variable. (j is read generically twice after
		// the loop so it stays on the frame stack and the update
		// really is the loadNumStack/_nOp3/storeNumStack shape
		// with a mismatched store target.)
		"update stores elsewhere": `function f(n){ var a = new Array(n); var s = 3; var j = 0; for (var k = 0; k < n; j = k + s) { a[k] = 1; } return j + "," + j } f(10)`,
		// The update advances a different variable than the
		// induction variable (its load and store agree with each
		// other, but not with the head's variable). j is read
		// generically three times so it stays on the stack.
		"update loads elsewhere": `function f(n){ var a = new Array(n); var s = 3; var j = 0; for (var k = 0; k < n; j = j + s) { a[k] = 1; } return [j, j, j].join(",") } f(10)`,
		// A let induction variable updates through a regBin
		// block, not an _nOp3.
		"let induction": `function f(n, s){ var a = new Array(n); for (let k = s; k < n; k += s) { a[k] = 0; } return a.length } f(100, 3)`,
		// The stride operand is the induction variable itself
		// (never slotted, so this is the numStackBin family and
		// form B already rejects it).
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

// TestArrayStoreStrideEmissionNoSpecialise covers the plain _nOp3
// carrier of form C: with numeric specialisation off, the update's
// _nOp3 is not wrapped in a specialised type, and the matcher must
// unwrap the plain value instead (and still reject '-').
func TestArrayStoreStrideEmissionNoSpecialise(t *testing.T) {
	old := enableNumSpecialize
	enableNumSpecialize = false
	defer func() { enableNumSpecialize = old }()
	pos := `function f(){ var a = new Array(200); var s = 3; for (var k = 0; k < 200; k += s) { a[k] = 1; } return a.length } f()`
	if n := storeLoopCount(compileStoreLoopTest(t, pos, true)); n != 1 {
		t.Fatalf("plain _nOp3: %d loops fused, want 1", n)
	}
	if n := storeLoopFormCCount(compileStoreLoopTest(t, pos, true)); n != 1 {
		t.Fatalf("plain _nOp3: %d form C loops fused, want 1", n)
	}
	neg := `function f(n){ var a = new Array(n); var s = 3; var x = s * 2; for (var k = n; k > 0; k -= s) { a[k] = 0; } return a.length + x } f(100)`
	if n := storeLoopCount(compileStoreLoopTest(t, neg, true)); n != 0 {
		t.Fatalf("plain _nOp3 '-': %d loops fused, want 0", n)
	}
}

// TestArrayStoreStrideDifferential runs each program with fusion
// off and on and requires identical results. Every case that is
// meant to exercise the fused body or a guard must run at least
// arrayStoreLoopMinIters iterations (the estimate gate deopts
// shorter loops before any guard is consulted — see the warning in
// TestArrayStoreLoopDifferential), and must actually fuse as
// form C, which the runner asserts: a total count alone would
// also pass on a form A loop fused alongside (the sieve's fill),
// leaving the form C path itself unexercised.
func TestArrayStoreStrideDifferential(t *testing.T) {
	cases := []string{
		// Basic strided fills, several strides and remainders.
		`function f(){ var a = new Array(200); var s = 3; for (var k = 0; k < 200; k += s) { a[k] = 1; } var c = 0; for (var i = 0; i < 200; i++) { if (a[i] === 1) { c++; } } return [c, a.length].join(",") } f()`,
		`function f(){ var a = new Array(400); var s = 7; for (var k = 1; k <= 400; k += s) { a[k] = 1; } var c = 0; for (var i = 0; i <= 400; i++) { if (a[i] === 1) { c++; } } return c } f()`,
		`function f(){ var a = new Array(200); var s = 1; for (var k = 0; k < 200; k += s) { a[k] = 1; } return a.join(",") } f()`,
		// The sieve variant: pi(1000) = 168, pi(10000) = 1229.
		`function f(m){` + strideSieveBody + `} f(1000)`,
		`function f(m){` + strideSieveBody + `} f(10000)`,
		// Negative stride with an ascending update spelling: the
		// direction guard must deopt (the generic update moves
		// against the test in the fused model's terms — here the
		// test is a countdown, so a negative stride is the
		// monotone direction and the loop fuses).
		`function f(){ var a = new Array(201); var s = -3; for (var k = 200; k > 0; k += s) { a[k] = 1; } var c = 0; for (var i = 0; i <= 200; i++) { if (a[i] === 1) { c++; } } return c } f()`,
		// A stride too large for the range: the estimate gate
		// deopts; and a large stride over a large range, which
		// does fuse (100 iterations).
		`function f(){ var a = new Array(40); var s = 1000; for (var k = 0; k < 40; k += s) { a[k] = 1; } return [a[0], k].join(",") } f()`,
		`function f(){ var a = new Array(100000); var s = 1000; for (var k = 0; k < 100000; k += s) { a[k] = 1; } var c = 0; for (var i = 0; i < 100000; i += 997) { if (a[i] === 1) { c++; } } return [c, a[99000]].join(",") } f()`,
		// Chunk crossing (2500 iterations) and the induction
		// variable's value after the loop (write-back).
		`function f(){ var a = new Array(5000); var s = 2; for (var k = 0; k < 5000; k += s) { a[k] = 1; } return [k, a[4998], a[4999]].join(",") } f()`,
		// Fractional stride: the fused guard deopts; the generic
		// path writes named properties for fractional indices.
		// (200 / 2.5 = 80 iterations: above the estimate gate, so
		// the stride guard itself — not the gate — is what deopts.
		// A 50-bound version of this case silently deopted at the
		// gate and let a guard mutation survive.)
		`function f(){ var a = new Array(200); var s = 2.5; for (var k = 0; k < 200; k += s) { a[k] = 1; } return [a[0], a["2.5"], a[5], Object.keys(a).length].join(",") } f()`,
		// Non-numeric strides: the generic update concatenates /
		// produces NaN; the fused entry must deopt.
		`function f(){ var a = new Array(50); var s = "2"; for (var k = 0; k < 50; k += s) { a[k] = 1; } return [a[0], a["02"], a["022"], typeof k, k].join(",") } f()`,
		`function f(){ var a = new Array(50); var s; for (var k = 0; k < 50; k += s) { a[k] = 1; } return [a[0], String(k), a.length].join(",") } f()`,
		`function f(){ var a = new Array(40); var s = 1/0; for (var k = 0; k < 40; k += s) { a[k] = 1; } return [a[0], k].join(",") } f()`,
		// A setter on Array.prototype intercepts a strided hole
		// write: the chain guard deopts. (200 / 3 = 67 iterations,
		// above the estimate gate, so the chain guard itself is
		// consulted — a 40-bound version deopted at the gate.)
		`function f(){ var hits = 0; Object.defineProperty(Array.prototype, "6", { set: function(v) { hits++; }, configurable: true }); var a = new Array(200); var s = 3; for (var k = 0; k < 200; k += s) { a[k] = true; } delete Array.prototype[6]; return [hits, Object.keys(a).length].join(",") } f()`,
		// Frozen receiver: deopt (also above the gate).
		`function f(){ var a = Object.freeze(new Array(200)); var s = 3; for (var k = 0; k < 200; k += s) { a[k] = true; } return Object.keys(a).length } f()`,
		// Sparse hand-over mid-loop: the prefill leaves 350
		// elements, so the density rule's idx/objCount branch
		// trips after the fused loop has written densely.
		`function f(){ var a = new Array(20000); for (var j = 0; j < 350; j++) { a[j] = 1; } var s = 100; for (var k = 4000; k < 20000; k += s) { a[k] = 1; } return [a[4000], a[4100], Object.keys(a).length].join(",") } f()`,
		// The stride is rewritten between entries of the inner
		// loop: each entry must re-read the slot (s = 1, 2, 3
		// write 300, 150 and 100 elements respectively).
		`function f(){ var a1 = new Array(300); var a2 = new Array(300); var a3 = new Array(300); var arrs = [a1, a2, a3]; var s = 1; for (var r = 0; r < 3; r++) { var a = arrs[r]; for (var k = 0; k < 300; k += s) { a[k] = 1; } s += 1; } var c = [0, 0, 0]; for (var i = 0; i < 300; i++) { if (a1[i] === 1) { c[0]++; } if (a2[i] === 1) { c[1]++; } if (a3[i] === 1) { c[2]++; } } return c.join(",") } f()`,
		// Recursion: each activation has its own stride slot
		// (epoch isolation). Both loops run at least the gate's
		// 32 iterations (400/3 and 300/7), so both actually fuse.
		`function g(n, s0){ var a = new Array(n); var st = s0; var x = st * 2; for (var k = 0; k < n; k += st) { a[k] = 1; } var inner = 0; if (n > 350) { inner = g(300, 7); } var c = 0; for (var i = 0; i < n; i++) { if (a[i] === 1) { c++; } } return c + inner + x } g(400, 3)`,
		// Recursion with the parent's stride slot reused after
		// the child activation returns: the second entry must
		// re-read the parent's own slot value (the child's
		// activation ran on its own fusedTmp/slotGen slices in
		// between).
		`function g(n, s0){ var a = new Array(n); var st = s0; var x = st * 2; for (var k = 0; k < n; k += st) { a[k] = 1; } var inner = 0; if (n > 350) { inner = g(300, 7); for (var k = 0; k < n; k += st) { a[k] = 2; } } var c1 = 0, c2 = 0; for (var i = 0; i < n; i++) { if (a[i] === 1) { c1++; } if (a[i] === 2) { c2++; } } return c1 + c2 * 1000 + inner + x } g(400, 3)`,
		// A stride slot this activation never wrote: the second
		// call's slot reads as undefined through the epoch check
		// (the first call wrote its own activation's slot), so
		// the fused entry deopts and the generic update produces
		// NaN, exactly as with a plain undefined stride.
		`function g(c){ var a = new Array(200); var s; if (c) { s = 3; } for (var k = 0; k < 200; k += s) { a[k] = 1; } return [a[0], String(k), a.length].join(",") } function f(){ return g(true) + "|" + g(false) } f()`,
		// Receiver is not an array: the fused entry deopts.
		`function f(){ var a = {}; var s = 3; for (var k = 0; k < 200; k += s) { a[k] = true; } return Object.keys(a).length } f()`,
		// Integral float induction start (float write-back).
		`function f(){ var a = new Array(200); var s = 3; for (var k = Math.sqrt(4); k < 200; k += s) { a[k] = 1; } return [k, a[2], a[197]].join(",") } f()`,
	}
	for i, src := range cases {
		t.Run(string(rune('A'+i)), func(t *testing.T) {
			run := func(on bool) string {
				r := New()
				p := compileStoreLoopTest(t, src, on)
				if on && storeLoopCount(p) == 0 {
					t.Fatal("no loop fused; the differential would be vacuous")
				}
				if on && storeLoopFormCCount(p) == 0 {
					t.Fatal("no form C loop fused; the differential would not exercise form C")
				}
				v, err := r.RunProgram(p)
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

// TestArrayStoreStrideDeoptEmitted pins the deopt coverage of the
// form C differential suite: each program must actually fuse, so
// running it necessarily passes through the fused instruction and
// its guard failure.
func TestArrayStoreStrideDeoptEmitted(t *testing.T) {
	// Bounds are 200 (67 iterations at stride 3) wherever the
	// guard under test is consulted after the estimate gate
	// (receiver and chain guards), so the deopt really comes from
	// that guard. The stride guards run before the gate and would
	// deopt at any size.
	cases := map[string]string{
		"proto setter":      `function f(){ Object.defineProperty(Array.prototype, "6", { set: function(v) {}, configurable: true }); var a = new Array(200); var s = 3; for (var k = 0; k < 200; k += s) { a[k] = true; } delete Array.prototype[6]; return 0 } f()`,
		"frozen":            `function f(){ var a = Object.freeze(new Array(200)); var s = 3; for (var k = 0; k < 200; k += s) { a[k] = true; } return 0 } f()`,
		"fractional stride": `function f(){ var a = new Array(200); var s = 2.5; for (var k = 0; k < 200; k += s) { a[k] = 1; } return 0 } f()`,
		"string stride":     `function f(){ var a = new Array(50); var s = "2"; for (var k = 0; k < 50; k += s) { a[k] = 1; } return 0 } f()`,
		"object receiver":   `function f(){ var a = {}; var s = 3; for (var k = 0; k < 200; k += s) { a[k] = true; } return Object.keys(a).length } f()`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			p := compileStoreLoopTest(t, src, true)
			if n := storeLoopCount(p); n != 1 {
				t.Fatalf("%d loops fused, want 1 (deopt coverage lost)", n)
			}
			if n := storeLoopFormCCount(p); n != 1 {
				t.Fatalf("%d form C loops fused, want 1 (deopt coverage lost)", n)
			}
		})
	}
}

// TestArrayStoreStrideInternalState pins the internal state after a
// fused form C run: a dense strided fill must leave the same
// objCount the generic path leaves, and the sparse hand-over must
// leave the array in sparse storage.
func TestArrayStoreStrideInternalState(t *testing.T) {
	run := func(p *Program) Value {
		r := New()
		v, err := r.RunProgram(p)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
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
	fill := `function f(){ var a = new Array(2000); var s = 2; for (var k = 0; k < 2000; k += s) { a[k] = 1; } return a } f()`
	fillOn := compileStoreLoopTest(t, fill, true)
	if n := storeLoopFormCCount(fillOn); n != 1 {
		t.Fatalf("%d form C loops fused, want 1; the state assertions would be vacuous", n)
	}
	off, on := arrOf(run(compileStoreLoopTest(t, fill, false))), arrOf(run(fillOn))
	if off.objCount != on.objCount || len(off.values) != len(on.values) || off.length != on.length {
		t.Fatalf("fill state differs: off objCount=%d values=%d length=%d, on objCount=%d values=%d length=%d",
			off.objCount, len(off.values), off.length, on.objCount, len(on.values), on.length)
	}
	if on.objCount != 1000 {
		t.Fatalf("objCount = %d, want 1000", on.objCount)
	}
	// The state above is identical on the generic path, so it
	// cannot show the fused body ran; the iteration counter can.
	if n := storeLoopFusedIters(fillOn); n != 1000 {
		t.Fatalf("fused iterations = %d, want 1000 (the fused body must have run)", n)
	}

	sparse := `function f(){ var a = new Array(20000); for (var j = 0; j < 350; j++) { a[j] = 1; } var s = 100; for (var k = 4000; k < 20000; k += s) { a[k] = 1; } return a } f()`
	// The prefill fuses as form A and the strided loop as form C;
	// pin both so the sparse assertion exercises the form C
	// hand-over, not only the generic path.
	sparseOn := compileStoreLoopTest(t, sparse, true)
	if n := storeLoopCount(sparseOn); n != 2 {
		t.Fatalf("%d loops fused, want 2; the state assertions would be vacuous", n)
	}
	if n := storeLoopFormCCount(sparseOn); n != 1 {
		t.Fatalf("%d form C loops fused, want 1; the sparse assertion would not exercise form C", n)
	}
	obj, _ := asObject(run(sparseOn))
	if _, ok := obj.self.(*sparseArrayObject); !ok {
		t.Fatalf("sparse hand-over: self is %T, want *sparseArrayObject", obj.self)
	}
}

// TestArrayStoreStrideFusedExecution pins that the fused form C
// body itself runs — not merely that a loop fused at compile time
// and the program produced the right answer. The fused and
// generic paths are semantically identical, so a guard mutation
// that deopts every entry (the review of this issue flipped the
// stride direction check and watched every result-based test
// stay green) is visible only in the fused instruction's
// iteration counter. Cases that must run assert the counter,
// with exact counts where the shape is form-C-only and fully
// fused; cases that must deopt assert it stays at 0, which also
// keeps the deopt coverage honest: the instruction must exist
// (form C emission is asserted) yet never run its body. Every
// case also runs with fusion off and requires the same result.
func TestArrayStoreStrideFusedExecution(t *testing.T) {
	// want is the exact number of fused iterations, or -1 for
	// "some, count not pinned" (the program also fuses a form A
	// loop, or hands over mid-loop, so the form C share is not
	// fixed by the source alone).
	runs := map[string]struct {
		src  string
		want int64
	}{
		// Form-C-only shapes with fully fused runs: these are
		// the cases that detect a direction-check flip, in both
		// directions.
		"plain fill": {
			`function f(){ var a = new Array(200); var s = 3; for (var k = 0; k < 200; k += s) { a[k] = 1; } return a.length } f()`, 67,
		},
		"chunk crossing": {
			`function f(){ var a = new Array(5000); var s = 2; for (var k = 0; k < 5000; k += s) { a[k] = 1; } return a.length } f()`, 2500,
		},
		"countdown": {
			`function f(){ var a = new Array(201); var s = -3; for (var k = 200; k > 0; k += s) { a[k] = 1; } return a.length } f()`, 67,
		},
		// Shapes whose fused share is not fixed: the sieve also
		// fuses its form A fill, and the sparse case hands over
		// to the generic path part-way through.
		"sieve marking": {
			`function f(m){` + strideSieveBody + `} f(1000)`, -1,
		},
		"sparse hand-over": {
			`function f(){ var a = new Array(20000); for (var j = 0; j < 350; j++) { a[j] = 1; } var s = 100; for (var k = 4000; k < 20000; k += s) { a[k] = 1; } return a.length } f()`, -1,
		},
		"stride rewritten between entries": {
			`function f(){ var a1 = new Array(300); var a2 = new Array(300); var a3 = new Array(300); var arrs = [a1, a2, a3]; var s = 1; for (var r = 0; r < 3; r++) { var a = arrs[r]; for (var k = 0; k < 300; k += s) { a[k] = 1; } s += 1; } return a3.length } f()`, -1,
		},
		"recursion": {
			`function g(n, s0){ var a = new Array(n); var st = s0; var x = st * 2; for (var k = 0; k < n; k += st) { a[k] = 1; } var inner = 0; if (n > 350) { inner = g(300, 7); } return inner + x } g(400, 3)`, -1,
		},
	}
	for name, c := range runs {
		t.Run("runs/"+name, func(t *testing.T) {
			p := compileStoreLoopTest(t, c.src, true)
			if n := storeLoopFormCCount(p); n == 0 {
				t.Fatal("no form C loop fused; the execution assertion would be vacuous")
			}
			if _, err := New().RunProgram(p); err != nil {
				t.Fatal(err)
			}
			got := storeLoopFusedIters(p)
			if c.want >= 0 && got != c.want {
				t.Fatalf("fused iterations = %d, want %d (the fused body must have run)", got, c.want)
			}
			if c.want < 0 && got == 0 {
				t.Fatal("fused iterations = 0; the fused body never ran")
			}
		})
	}
	deopts := map[string]string{
		// The stride guards reject these at entry.
		"fractional stride": `function f(){ var a = new Array(200); var s = 2.5; for (var k = 0; k < 200; k += s) { a[k] = 1; } return a.length } f()`,
		"string stride":     `function f(){ var a = new Array(50); var s = "2"; for (var k = 0; k < 50; k += s) { a[k] = 1; } return a.length } f()`,
		"undefined stride":  `function f(){ var a = new Array(50); var s; for (var k = 0; k < 50; k += s) { a[k] = 1; } return a.length } f()`,
		"infinite stride":   `function f(){ var a = new Array(40); var s = 1/0; for (var k = 0; k < 40; k += s) { a[k] = 1; } return a.length } f()`,
		// Too few estimated iterations: the entry gate deopts
		// before any guard is consulted.
		"estimate gate": `function f(){ var a = new Array(40); var s = 1000; for (var k = 0; k < 40; k += s) { a[k] = 1; } return a.length } f()`,
		// The receiver / chain guards reject these after the
		// estimate gate.
		"proto setter":    `function f(){ Object.defineProperty(Array.prototype, "6", { set: function(v) {}, configurable: true }); var a = new Array(200); var s = 3; for (var k = 0; k < 200; k += s) { a[k] = true; } delete Array.prototype[6]; return 0 } f()`,
		"frozen":          `function f(){ var a = Object.freeze(new Array(200)); var s = 3; for (var k = 0; k < 200; k += s) { a[k] = true; } return 0 } f()`,
		"object receiver": `function f(){ var a = {}; var s = 3; for (var k = 0; k < 200; k += s) { a[k] = true; } return Object.keys(a).length } f()`,
	}
	for name, src := range deopts {
		t.Run("deopts/"+name, func(t *testing.T) {
			p := compileStoreLoopTest(t, src, true)
			if n := storeLoopFormCCount(p); n != 1 {
				t.Fatalf("%d form C loops fused, want 1; the deopt assertion would be vacuous", n)
			}
			v, err := New().RunProgram(p)
			if err != nil {
				t.Fatal(err)
			}
			if n := storeLoopFusedIters(p); n != 0 {
				t.Fatalf("fused iterations = %d, want 0 (the entry must have deopted)", n)
			}
			off, err := New().RunProgram(compileStoreLoopTest(t, src, false))
			if err != nil {
				t.Fatal(err)
			}
			if v.String() != off.String() {
				t.Fatalf("on=%q off=%q", v, off)
			}
		})
	}
}

// The stride benchmarks come in On/Off pairs compiled in the same
// process, for a controlled A/B of the form C extension: the Off
// variant is exactly the pre-extension behaviour (the matcher
// declines and the original instructions run).

func benchStrideProgram(b *testing.B, name, src string, on bool, want int) *Program {
	b.Helper()
	old := enableArrayStoreLoopFusion
	enableArrayStoreLoopFusion = on
	p, err := Compile(name, src, false)
	enableArrayStoreLoopFusion = old
	if err != nil {
		b.Fatal(err)
	}
	if n := storeLoopCount(p); n != want {
		b.Fatalf("%d loops fused, want %d", n, want)
	}
	return p
}

func runBenchProgram(b *testing.B, p *Program) {
	b.Helper()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := New().RunProgram(p); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkArrayStoreStrideLoop{On,Off} measures the form C shape
// in isolation: a strided fill whose stride is a slot-allocated
// local (the program contains no other store loop).
const strideFillBenchSrc = `function f(n){
	var a = new Array(n);
	var s = 3;
	for (var k = 0; k < n; k += s) { a[k] = 1; }
	return a.length;
} f(30000)`

func BenchmarkArrayStoreStrideLoopOn(b *testing.B) {
	runBenchProgram(b, benchStrideProgram(b, "stride-bench.js", strideFillBenchSrc, true, 1))
}

func BenchmarkArrayStoreStrideLoopOff(b *testing.B) {
	runBenchProgram(b, benchStrideProgram(b, "stride-bench.js", strideFillBenchSrc, false, 0))
}

// BenchmarkArrayStoreStrideMarking{On,Off} measures the
// sieve-marking kernel (strideSieveBody) at m = 30000: its marking
// loop is the form C shape and its fill loop form A, so the On
// variant fuses both and the Off variant neither. The delta
// attributable to form C alone is the marking loop's share; the
// fill-only delta is measurable from the fill benchmark family of
// Issue #162.
func BenchmarkArrayStoreStrideMarkingOn(b *testing.B) {
	src := `function f(m){` + strideSieveBody + `} f(30000)`
	runBenchProgram(b, benchStrideProgram(b, "stride-marking-bench.js", src, true, 2))
}

func BenchmarkArrayStoreStrideMarkingOff(b *testing.B) {
	src := `function f(m){` + strideSieveBody + `} f(30000)`
	runBenchProgram(b, benchStrideProgram(b, "stride-marking-bench.js", src, false, 0))
}
