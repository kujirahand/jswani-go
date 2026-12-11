package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestNumericSlots checks the semantics of numeric local slots
// (Issue #21, PR-2): eligible var bindings live in tagged slots
// instead of the Value stack. Observable behaviour must be identical,
// in particular across recursion (a recycled slot array must not leak
// values between activations), suspension, exceptions and interleaved
// calls.
func TestNumericSlots(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"mandelbrotShape", `function f(){
			var zr = 0.5, zi = 0.25, cr = 0.1, ci = 0.2;
			var tr = zr*zr - zi*zi + cr;
			var ti = 2.0*zr*zi + ci;
			zr = tr; zi = ti;
			return String(zr) + ',' + String(zi);
		} f();`, "0.2875,0.45"},
		{"readBeforeWrite", `function f(){
			var a;
			var b = a * 2 + 1;
			return String(b);
		} f();`, "NaN"},
		{"recursionOwnSlots", `function rec(n){
			var x = n * 1.5 + 0.5;
			var y;
			if (n > 0) { y = rec(n - 1); } else { y = 0; }
			return String(x) + '/' + String(y);
		} rec(2);`, "3.5/2/0.5/0"},
		{"interleavedCalls", `function g(v){ var t = v * 2 + 1; return t; }
			function f(){
				var a = 1.5 * 2 + 1;
				var b = g(a);
				var c = a * 3 + b;
				return String(c);
			} f();`, "21"},
		{"slotHoldsString", `function f(){
			var a = 1 * 2 + 3;
			a = 'x' + 'y';
			var b = a;
			return b + '!';
		} f();`, "xy!"},
		{"slotHoldsObject", `function f(){
			var a = 1 * 2 + 3;
			a = {v: 42};
			return String(a.v * 1 + 0);
		} f();`, "42"},
		{"slotBecomesBigInt", `function f(){
			var a = 1 * 2 + 3;
			a = 10n;
			return String(a * 2n + 1n);
		} f();`, "21"},
		{"exceptionAcrossSlots", `function g(){ var t = 1 * 2 + 3; throw new Error('x'); }
			function f(){
				var a = 2 * 3 + 4;
				try { g(); } catch (e) { return String(a) + '/' + e.message; }
				return 'no';
			} f();`, "10/x"},
		{"closureCapturedStaysCorrect", `function f(){
			var a = 1 * 2 + 3;
			var get = function(){ return a; };
			a = 4 * 5 + 6;
			return String(get());
		} f();`, "26"},
		{"generatorSuspendsSlots", `function* gen(){
			var a = 1 * 2 + 3;
			yield a;
			a = a * 10 + 1;
			yield a;
		}
		var it = gen();
		String(it.next().value) + ',' + String(it.next().value);`, "5,51"},
		{"loopSlots", `function f(){
			var sum = 0;
			for (var i = 0; i < 5; i++) {
				var t = i * 1.5 + 0.5;
				sum += t;
			}
			return String(sum);
		} f();`, "17.5"},
		{"nestedBlockReads", `function f(){
			var a = 2 * 3 + 1;
			var r = 0;
			{ r = a * 2 + 1; }
			return String(r);
		} f();`, "15"},
		// Regression (Sol review): sibling calls recycle the slot
		// slices through the spare, and activation epochs must never
		// repeat, or the second call would see the first call's
		// unwritten slot as initialised.
		{"siblingCallsDoNotLeak", `function g(v, write){
			var x;
			if (write) x = v * 1 + 0;
			return String(x);
		} g(7, true) + '/' + g(0, false);`, "7/undefined"},
		{"siblingCallsDifferentFuncs", `function g(v){ var x = v * 1 + 0; return x; }
			function h(){ var y; return String(y * 1 + 0); }
			String(g(7)) + '/' + h();`, "7/NaN"},
		{"conditionalWrites", `function f(c){
			var a = 1 * 2 + 3;
			if (c) { a = 4 * 5 + 6; }
			return String(a * 1 + 0);
		} f(true) + '/' + f(false);`, "26/5"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString(tc.src)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if v.String() != tc.want {
				t.Fatalf("got %q, want %q", v.String(), tc.want)
			}
		})
	}

	t.Run("asyncSlots", func(t *testing.T) {
		r := jswani.New()
		var got string
		r.Set("capture", func(s string) { got = s })
		_, err := r.RunString(`
			async function f(){
				var a = 1 * 2 + 3;
				await Promise.resolve();
				a = a * 10 + 1;
				return a;
			}
			f().then(function(v){ capture(String(v)); });
		`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		// Flush microtasks by running a no-op script turn.
		if _, err := r.RunString(""); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "51" {
			t.Fatalf("got %q, want %q", got, "51")
		}
	})
}
