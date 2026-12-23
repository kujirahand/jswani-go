package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestNumericCompoundModPow checks %= compiled through the numeric
// access points (Issue #217) and **=, which stays on the generic path.
// Results, conversion order and exceptions must match the generic
// _mod/_exp semantics.
func TestNumericCompoundModPow(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		// %=
		{"modInt", "var a = 10; a %= 3; return String(a)", "1"},
		{"modFloat", "var a = 5.5; a %= 2; return String(a)", "1.5"},
		{"modNegLeft", "var a = -5; a %= 3; return String(a)", "-2"},
		{"modNegRight", "var a = 5; a %= -3; return String(a)", "2"},
		{"modByZero", "var a = 5; a %= 0; return String(a)", "NaN"},
		{"modNegZero", "var a = -4; a %= 2; return String(1 / a === -Infinity)", "true"},
		{"modFloatNegZero", "var a = -4.5; a %= 1.5; return String(Object.is(a, -0))", "true"},
		{"modPosZero", "var a = 4; a %= 2; return String(Object.is(a, 0))", "true"},
		{"modInfDivisor", "var a = 5; a %= Infinity; return String(a)", "5"},
		{"modInfDividend", "var a = Infinity; a %= 2; return String(a)", "NaN"},
		{"modBigInt", "var a = 5n; a %= 3n; return String(a) + typeof a", "2bigint"},
		{"modBigIntNeg", "var a = -5n; a %= 3n; return String(a)", "-2"},
		{"modBigIntZero", "var a = 5n; try { a %= 0n; return 'no' } catch (e) { return e instanceof RangeError ? 'RangeError' : 'other' }", "RangeError"},
		{"modBigIntMixThrows", "var a = 5n; try { a %= 3; return 'no' } catch (e) { return e instanceof TypeError ? 'TypeError' : 'other' }", "TypeError"},
		{"modNumberBigIntMixThrows", "var a = 5; var b = 3n; try { a %= b; return 'no' } catch (e) { return e instanceof TypeError ? 'TypeError' : 'other' }", "TypeError"},
		{"modStringLiteralRHS", "var a = 10; a %= '3'; return String(a) + typeof a", "1number"},
		{"modStringVarRHS", "var a = 10; var s = '3'; a %= s; return String(a) + typeof a", "1number"},
		{"modStringTarget", "var a = '10'; a %= 3; return String(a) + typeof a", "1number"},
		{"modValueOfRHS", `var log = '';
			var b = { valueOf(){ log += 'b'; return 3; } };
			var a = 10; a %= b; return log + '/' + String(a)`, "b/1"},
		{"modConversionAfterRHS", `var log = '';
			function f(){ log += 'f'; return 3; }
			var a = { valueOf(){ log += 'a'; return 10; } };
			a %= f(); return log + '/' + String(a)`, "fa/1"},
		{"modRhsMutatesTarget", "var a = 10; a %= (a = 3); return String(a)", "1"},
		{"modNested", "var a = 10; var b = 7; a %= (b %= 4); return String(a) + '/' + String(b)", "1/3"},
		{"modTreeRHS", "var a = 17; a %= 2 * 3 + 1; return String(a)", "3"},
		{"modAsValue", "var a = 10; var b = (a %= 4) + 1; return String(a) + '/' + String(b)", "2/3"},
		{"modAccumulator", "var s = 1; for (var i = 0; i < 10; i++) { s *= 3; s %= 7 } return String(s)", "4"},
		// **= (generic path)
		{"powInt", "var a = 2; a **= 10; return String(a)", "1024"},
		{"powSqrt", "var a = 9; a **= 0.5; return String(a)", "3"},
		{"powNegExp", "var a = 2; a **= -1; return String(a)", "0.5"},
		{"powNegBase", "var a = -2; a **= 3; return String(a)", "-8"},
		{"powNegBaseFrac", "var a = -8; a **= 1 / 3; return String(a)", "NaN"},
		{"powZeroExp", "var a = NaN; a **= 0; return String(a)", "1"},
		{"powOneNaN", "var a = 1; a **= NaN; return String(a)", "NaN"},
		{"powOneInf", "var a = 1; a **= Infinity; return String(a)", "NaN"},
		{"powMinusOneInf", "var a = -1; a **= -Infinity; return String(a)", "NaN"},
		{"powNegZeroBase", "var a = -0; a **= -1; return String(a)", "-Infinity"},
		{"powBigInt", "var a = 2n; a **= 3n; return String(a) + typeof a", "8bigint"},
		{"powBigIntNegExp", "var a = 2n; try { a **= -1n; return 'no' } catch (e) { return e instanceof RangeError ? 'RangeError' : 'other' }", "RangeError"},
		{"powBigIntMixThrows", "var a = 2n; try { a **= 3; return 'no' } catch (e) { return e instanceof TypeError ? 'TypeError' : 'other' }", "TypeError"},
		{"powStringLiteralRHS", "var a = 2; a **= '3'; return String(a)", "8"},
		{"powStringVarRHS", "var a = 2; var s = '3'; a **= s; return String(a)", "8"},
		{"powValueOfRHS", `var log = '';
			var b = { valueOf(){ log += 'b'; return 2; } };
			var a = 5; a **= b; return log + '/' + String(a)`, "b/25"},
		{"powTreeRHS", "var a = 3; a **= 1 + 1; return String(a)", "9"},
		{"powNested", "var a = 2; var b = 1; a **= (b += 2); return String(a) + '/' + String(b)", "8/3"},
		{"powNestedMod", "var a = 2; var b = 13; a **= (b %= 5); return String(a) + '/' + String(b)", "8/3"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString("function f(){" + tc.body + "} f();")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if v.String() != tc.want {
				t.Fatalf("got %q, want %q", v.String(), tc.want)
			}
		})
	}
}

// TestNumericCompoundModPowDifferential compares %= and **= on local
// vars with the same operation on an object property (generic path)
// for a grid of operand values. Local %= takes the numeric path; local
// **= takes the generic identifier path.
func TestNumericCompoundModPowDifferential(t *testing.T) {
	const script = `
function show(v) {
	if (Object.is(v, -0)) return '-0';
	if (typeof v === 'bigint') return v + 'n';
	return typeof v + ':' + String(v);
}
function numMod(l, r) { try { var a = l; var b = r; a %= b; return show(a); } catch (e) { return e.name; } }
function genMod(l, r) { try { var o = { a: l }; o.a %= r; return show(o.a); } catch (e) { return e.name; } }
function numPow(l, r) { try { var a = l; var b = r; a **= b; return show(a); } catch (e) { return e.name; } }
function genPow(l, r) { try { var o = { a: l }; o.a **= r; return show(o.a); } catch (e) { return e.name; } }
var vals = [0, -0, 1, -1, 2, 3, -5, 5.5, -4.5, 0.5, 1 / 3, NaN, Infinity, -Infinity,
	1e300, 2 ** 53, '7', '', 'x', null, undefined, true, 0n, 2n, -5n, 3n];
var bad = [];
for (var i = 0; i < vals.length; i++) {
	for (var j = 0; j < vals.length; j++) {
		var l = vals[i], r = vals[j];
		var x = numMod(l, r), y = genMod(l, r);
		if (x !== y) bad.push(show(l) + ' % ' + show(r) + ': ' + x + ' vs ' + y);
		x = numPow(l, r); y = genPow(l, r);
		if (x !== y) bad.push(show(l) + ' ** ' + show(r) + ': ' + x + ' vs ' + y);
	}
}
bad.join('\n');
`
	r := jswani.New()
	v, err := r.RunString(script)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s := v.String(); s != "" {
		t.Fatalf("numeric and generic paths differ:\n%s", s)
	}
}
