package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestMathPowSlotBinConst pins the semantics of Math calls whose
// argument is `slot - c` or `slot + c` (Issue #206 stage 1b). The
// stackMathCall fusion absorbs such an argument into one pure read;
// anything that is not plain float64 arithmetic on numbers must fall
// back to the original instructions. The functions run their loops
// several times so the call sites' caches are warm and the fused path
// is actually taken.
func TestMathPowSlotBinConst(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"subInt", `
function f(n) {
	var s = 0;
	for (var k = 1; k <= n; k++) { s += Math.pow(2, k - 1); }
	return s;
}
f(10) + '|' + f(10) + '|' + f(20);`, "1023|1023|1048575"},
		{"addInt", `
function f(n) {
	var s = 0;
	for (var k = 0; k < n; k++) { s += Math.pow(k + 1, 2); }
	return s;
}
f(4) + '|' + f(4);`, "30|30"},
		{"floatSlot", `
function f(n) {
	var s = 0;
	for (var k = 1; k <= n; k++) { var x = k + 0.5; s += Math.pow(x - 0.5, 2); }
	return s;
}
f(3) + '|' + f(3);`, "14|14"},
		{"floatConst", `
function f(n) {
	var r = [];
	for (var k = 1; k <= n; k++) { r.push(Math.pow(k - 0.5, 2)); }
	return r.join(',');
}
f(3) + '|' + f(3);`, "0.25,2.25,6.25|0.25,2.25,6.25"},
		{"partialSumsA1", `
function f(n) {
	var twothirds = 2.0 / 3.0;
	var a1 = 0.0;
	for (var k = 1; k <= n; k++) { a1 += Math.pow(twothirds, k - 1); }
	return a1;
}
var t = 2.0 / 3.0;
var want = 0.0 + Math.pow(t, 0) + Math.pow(t, 1) + Math.pow(t, 2);
(f(3) === want && f(3) === want) ? 'ok' : 'bad:' + f(3) + ' vs ' + want;`, "ok"},
		{"negZero", `
function f() {
	var r = [];
	for (var i = 0; i < 3; i++) {
		var x = -0;
		r.push(Math.pow(x - 0, -1) + '/' + Math.pow(x + 0, -1));
	}
	return r.join(',');
}
f();`, "-Infinity/Infinity,-Infinity/Infinity,-Infinity/Infinity"},
		{"largeInt", `
function f() {
	var r = [];
	for (var i = 0; i < 3; i++) {
		var k = 9007199254740991;
		r.push(Math.pow(k - 1, 1) + '/' + Math.pow(k + 1, 1));
	}
	return r.join(',');
}
f();`, "9007199254740990/9007199254740992,9007199254740990/9007199254740992,9007199254740990/9007199254740992"},

		{"largeFloatSlot", `
function f() {
	var r = [];
	for (var i = 0; i < 3; i++) {
		var k = 4503599627370496;
		k = k * 2 + 1;
		r.push(Math.pow(k - 1, 1));
	}
	return r.join(',');
}
f();`, "9007199254740991,9007199254740991,9007199254740991"},

		{"mulArgNotAbsorbed", `
function f(n) {
	var a1 = 0.0; var a2 = 0.0; var a3 = 0.0; var a4 = 0.0; var a5 = 0.0;
	var a6 = 0.0; var a7 = 0.0; var a8 = 0.0; var a9 = 0.0;
	var twothirds = 2.0 / 3.0;
	var alt = -1.0;
	var r = [];
	for (var k = 1; k <= n; k++) {
		var k2 = k * k;
		var k3 = k2 * k;
		var sk = Math.sin(k);
		var ck = Math.cos(k);
		alt = -alt;
		r.push(Math.pow(k * 2, 1));
		a1 += Math.pow(twothirds, k - 1);
		a2 += 1.0 / Math.sqrt(k);
		a3 += 1.0 / (k * (k + 1.0));
		a4 += 1.0 / (k3 * sk * sk);
		a5 += 1.0 / (k3 * ck * ck);
		a6 += 1.0 / k;
		a7 += 1.0 / k2;
		a8 += alt / (2.0 * k - 1.0);
		a9 += alt / k;
	}
	return r.join(',');
}
f(5) + '|' + f(5);`, "2,4,6,8,10|2,4,6,8,10"},

		// --- non-numeric slot values must take the original path ---
		{"stringSub", `
function f() {
	var r = [];
	var k = 3;
	for (var i = 0; i < 4; i++) {
		if (i == 2) k = '5';
		r.push(Math.pow(2, k - 1));
	}
	return r.join(',');
}
f();`, "4,4,16,16"},
		{"stringAddConcat", `
function f() {
	var r = [];
	var k = 1;
	for (var i = 0; i < 4; i++) {
		if (i == 2) k = '1';
		r.push(Math.pow(2, k + 1));
	}
	return r.join(',');
}
f();`, "4,4,2048,2048"},
		{"undefinedSlot", `
function f() {
	var r = [];
	var k = 1;
	for (var i = 0; i < 4; i++) {
		if (i == 2) k = undefined;
		r.push(Math.pow(2, k - 1));
	}
	return r.join(',');
}
f();`, "1,1,NaN,NaN"},
		{"valueOfSlot", `
function f() {
	var log = '';
	var r = [];
	var k = 2;
	for (var i = 0; i < 4; i++) {
		if (i == 2) k = { valueOf: function () { log += 'v'; return 4; } };
		r.push(Math.pow(2, k - 1));
	}
	return r.join(',') + '|' + log;
}
f();`, "2,2,8,8|vv"},
		{"bigIntThrows", `
function f() {
	var r = [];
	var k = 1;
	for (var i = 0; i < 4; i++) {
		if (i == 2) k = 1n;
		try { r.push(Math.pow(2, k - 1)); } catch (e) { r.push(e.name); }
	}
	return r.join(',');
}
f();`, "1,1,TypeError,TypeError"},

		// --- a replaced Math.pow must be called ---
		{"replacedPow", `
function g(k) { return Math.pow(2, k - 1); }
var before = g(3) + ',' + g(3) + ',' + g(3);
var orig = Math.pow;
Math.pow = function (a, b) { return 'u' + a + ':' + b; };
var after = g(3) + ',' + g(4);
Math.pow = orig;
before + '|' + after + '|' + g(3);`, "4,4,4|u2:2,u2:3|4"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString(tc.src)
			if err != nil {
				t.Fatalf("error: %v\nsrc: %s", err, tc.src)
			}
			if got := v.String(); got != tc.want {
				t.Fatalf("got %q want %q\nsrc: %s", got, tc.want, tc.src)
			}
		})
	}
}
