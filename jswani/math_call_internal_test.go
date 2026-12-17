package jswani

import (
	"testing"
)

func compileMathCallTest(t *testing.T, src string, on bool) *Program {
	t.Helper()
	old := enableStackMathCall
	enableStackMathCall = on
	defer func() { enableStackMathCall = old }()
	p, err := Compile("math-call.js", src, false)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func countStackMathCalls(p *Program) int {
	n := 0
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			if _, ok := ins.(*stackMathCall); ok {
				n++
			}
		}
	})
	return n
}

func TestMathCallEmission(t *testing.T) {
	cases := map[string]int{
		`function f(x){ return Math.sqrt(x); } f(2)`:                      1,
		`function f(x){ return Math.floor(x) + Math.pow(x, 2); } f(2)`:    2,
		`var s = 0; for (var i = 0; i < 3; i++) { s += Math.sqrt(i); } s`: 1,
		`Math.max(1, 2)`: 1,
		// Not fused: not a pure Math method.
		`function f(){ return Math.random(); } f()`: 0,
		// Not fused: the receiver is a local, not the global binding.
		`function f(m){ return m.sqrt(4); } f(Math)`: 0,
		// Not fused: unknown method name.
		`function f(){ return Math.nope(1); } f()`: 0,
		// Not fused: too many arguments to absorb.
		`function f(){ return Math.max(1, 2, 3, 4, 5); } f()`: 0,
	}
	for src, want := range cases {
		if n := countStackMathCalls(compileMathCallTest(t, src, true)); n != want {
			t.Errorf("%q: %d stackMathCall, want %d", src, n, want)
		}
		if n := countStackMathCalls(compileMathCallTest(t, src, false)); n != 0 {
			t.Errorf("fusion off, %q: %d stackMathCall, want 0", src, n)
		}
	}
}

// TestMathCallLazyTable pins the lazy construction of the Math
// method identity table: a Runtime that never calls a Math method
// through a fused site builds no part of it, and each method is
// recorded only when a fused call for it first fires.
func TestMathCallLazyTable(t *testing.T) {
	r := New()
	if _, err := r.RunString(`1 + 1`); err != nil {
		t.Fatal(err)
	}
	if r.mathMethodTable != nil {
		t.Fatalf("mathMethodTable built without any Math call: %v", r.mathMethodTable)
	}
	// Merely reading a method does not record it either: capture
	// happens on the fused call path only.
	if _, err := r.RunString(`var f = Math.floor; typeof f`); err != nil {
		t.Fatal(err)
	}
	if r.mathMethodTable != nil {
		t.Fatalf("mathMethodTable built by a bare read: %v", r.mathMethodTable)
	}
	p := compileMathCallTest(t, `var s = 0; for (var i = 0; i < 10; i++) { s += Math.sqrt(i); } s`, true)
	if _, err := r.RunProgram(p); err != nil {
		t.Fatal(err)
	}
	if len(r.mathMethodTable) != 1 {
		t.Fatalf("mathMethodTable has %d entries after sqrt calls, want 1", len(r.mathMethodTable))
	}
	for _, kind := range r.mathMethodTable {
		if kind != mathFuncSqrt {
			t.Fatalf("mathMethodTable kind = %v, want mathFuncSqrt", kind)
		}
	}
	p2 := compileMathCallTest(t, `var s = 0; for (var i = 0; i < 10; i++) { s += Math.floor(i); } s`, true)
	if _, err := r.RunProgram(p2); err != nil {
		t.Fatal(err)
	}
	if len(r.mathMethodTable) != 2 {
		t.Fatalf("mathMethodTable has %d entries after floor calls, want 2", len(r.mathMethodTable))
	}
}

// TestMathCallDifferential runs each program with the Math call
// fusion off and on and requires identical results (or identical
// errors). The battery concentrates on the shapes the fused path
// must decline or handle exactly: tampered Math objects and methods,
// arguments whose conversion runs user code, and edge values.
func TestMathCallDifferential(t *testing.T) {
	cases := []string{
		`function f(x){ return Math.sqrt(x); } f(2)`,
		`function f(x){ return Math.sqrt(x); } f(-1)`,
		`function f(){ var s = 0; for (var i = 0; i < 20; i++) { s += Math.sqrt(i) + Math.floor(i / 3) + Math.pow(i, 2); } return s; } f()`,
		`Math.round(0.5) + '|' + Math.round(-0.5) + '|' + Math.round(2.5)`,
		`Object.is(Math.round(-0.5), -0) + '|' + Object.is(Math.sign(-0), -0)`,
		`Math.max(3, 1, 4) + '|' + Math.min(3, 1, 4) + '|' + Math.max() + '|' + Math.max(-0, 0)`,
		`Math.trunc(-1.5) + '|' + Math.trunc(5) + '|' + Math.abs(-0)`,
		`Math.sqrt('16') + '|' + Math.floor(true) + '|' + Math.sqrt(null) + '|' + Math.sqrt(undefined)`,
		`var o = { valueOf: function () { return 25; } }; Math.sqrt(o)`,
		`try { Math.sqrt(Symbol('s')); 'no'; } catch (e) { e.name; }`,
		`try { Math.floor(4n); 'no'; } catch (e) { e.name; }`,
		`var orig = Math.sqrt; Math.sqrt = function (x) { return 99; }; var a = 0; for (var i = 0; i < 3; i++) { a = Math.sqrt(4); } Math.sqrt = orig; a + '|' + Math.sqrt(4)`,
		`var orig = Math.sqrt; Math.sqrt = Math.abs; var a = 0; for (var i = 0; i < 3; i++) { a = Math.sqrt(-4); } Math.sqrt = orig; a`,
		`var orig = Math.sqrt; delete Math.sqrt; var a; for (var i = 0; i < 3; i++) { try { Math.sqrt(4); a = 'no'; } catch (e) { a = e.name; } } Math.sqrt = orig; a + '|' + Math.sqrt(9)`,
		`var realMath = Math; globalThis.Math = { sqrt: function (x) { return 7; } }; var a = 0; for (var i = 0; i < 3; i++) { a = Math.sqrt(4); } globalThis.Math = realMath; a + '|' + Math.sqrt(4)`,
		`var desc = Object.getOwnPropertyDescriptor(Math, 'sqrt'); var n = 0; Object.defineProperty(Math, 'sqrt', { configurable: true, get: function () { n++; return desc.value; } }); var a = 0; for (var i = 0; i < 3; i++) { a = Math.sqrt(36); } Object.defineProperty(Math, 'sqrt', desc); n + '|' + a`,
		`function f(){ return Math.sqrt(arguments[0]); } f(49)`,
		`Math.atan2(1, 2) + '|' + Math.hypot ? 'h' : 'h'`,
		`var s = 0; for (var i = 0; i < 100; i++) { s += Math.sqrt(i * 1.5); } s.toFixed(6)`,
	}
	for i, src := range cases {
		run := func(on bool) string {
			r := New()
			p := compileMathCallTest(t, src, on)
			// Run twice: the first run warms the inline caches
			// through the generic path, the second is the one
			// that can actually take the fused path.
			if _, err := r.RunProgram(p); err != nil {
				return "err1:" + err.Error()
			}
			v, err := r.RunProgram(p)
			if err != nil {
				return "err:" + err.Error()
			}
			return v.String()
		}
		off, on := run(false), run(true)
		if off != on {
			t.Errorf("case %d: off=%q on=%q\nsrc: %s", i, off, on, src)
		}
	}
}
