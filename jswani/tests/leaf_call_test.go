package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestLeafCallSpectralShape checks the spectral-norm A(i, j) shape,
// called inside numeric expressions in a loop (Issue #206), against
// the same computation done in plain Go.
func TestLeafCallSpectralShape(t *testing.T) {
	const n = 60
	r := jswani.New()
	v, err := r.RunString(`
(function () {
	function A(i, j) {
		return 1 / (((i + j) * (i + j + 1)) / 2 + i + 1);
	}
	var u = [];
	for (var k = 0; k < 60; k++) { u.push(k + 1); }
	var s = 0;
	for (var i = 0; i < 60; i++) {
		for (var j = 0; j < 60; j++) {
			s += A(i, j) * u[j];
		}
	}
	return s;
})()`)
	if err != nil {
		t.Fatal(err)
	}
	a := func(i, j float64) float64 {
		return 1 / (((i+j)*(i+j+1))/2 + i + 1)
	}
	want := 0.0
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			want += a(float64(i), float64(j)) * float64(j+1)
		}
	}
	if got := v.ToFloat(); got != want {
		t.Fatalf("got %v want %v", got, want)
	}
}

// TestLeafCallSemantics pins the call semantics the leafCall fusion
// must preserve: every case must behave exactly like a plain call,
// with the fusion firing or not.
func TestLeafCallSemantics(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"basic", `
(function () {
	function A(i, j) { return 1 / (((i + j) * (i + j + 1)) / 2 + i + 1); }
	var s = 0, t = 0;
	for (var i = 0; i < 4; i++) {
		s += A(i, 1) * 2;
		t += A.call(null, i, 1) * 2;
	}
	return (s === t) + '|' + (A(0, 1) * 1);
})()`, "true|0.5"},
		{"reassignedFunction", `
(function () {
	function A(i, j) { return i + j; }
	var s = 0;
	for (var k = 0; k < 10; k++) {
		if (k === 5) { A = function (i, j) { return 999; }; }
		s += A(k, 1) * 1;
	}
	return s;
})()`, "5010"},
		{"reassignedAndRestored", `
(function () {
	function A(i, j) { return i * j; }
	var orig = A;
	var s = 0;
	for (var k = 0; k < 15; k++) {
		if (k === 5) { A = function (i, j) { return -1; }; }
		if (k === 10) { A = orig; }
		s += A(k, 2) * 1;
	}
	return s;
})()`, "135"},
		{"reassignedToSameShape", `
(function () {
	function A(i, j) { return i + j; }
	var s = 0;
	for (var k = 0; k < 4; k++) {
		if (k === 2) { A = function (i, j) { return i - j; }; }
		s += A(k, 1) * 1;
	}
	return s;
})()`, "6"},
		{"reassignedToNonFunction", `
(function () {
	function A(i, j) { return i + j; }
	var s = 0;
	try {
		for (var k = 0; k < 10; k++) {
			if (k === 3) { A = 5; }
			s += A(k, 1) * 1;
		}
		return 'no';
	} catch (e) {
		return (e instanceof TypeError ? 'TypeError:' : 'other:') + s;
	}
})()`, "TypeError:6"},
		{"stringArgument", `
(function () {
	function A(i, j) { return i + j; }
	var s = 0;
	for (var k = 0; k < 3; k++) { s += A('3', 1) * 1; }
	return s;
})()`, "93"},
		{"stringArgumentMul", `
(function () {
	function A(i, j) { return i * j; }
	var s = 0;
	for (var k = 0; k < 3; k++) { s += A('4', 2) * 1; }
	return s;
})()`, "24"},
		{"valueOfArgument", `
(function () {
	function A(i, j) { return i + j; }
	var log = 0;
	var o = { valueOf: function () { log++; return 2; } };
	var s = 0;
	for (var k = 0; k < 4; k++) { s += A(o, 1) * 1; }
	return s + '|' + log;
})()`, "12|4"},
		{"stringArgumentMultiOp", `
(function () {
	function A(i, j) { return 1 / (((i + j) * (i + j + 1)) / 2 + i + 1); }
	var s = 0;
	for (var k = 0; k < 3; k++) { s += A('3', 1) * 1; }
	return s.toFixed(6);
})()`, "0.000622"},
		{"valueOfArgumentReusedParam", `
(function () {
	function A(i, j) { return 1 / (((i + j) * (i + j + 1)) / 2 + i + 1); }
	function counter() { var n = 0; return { n: 0, valueOf: function () { this.n++; return this.n; } }; }
	var o1 = counter(), o2 = counter();
	var s1 = 0, s2 = 0;
	for (var k = 0; k < 3; k++) { s1 += A(o1, 1) * 1; }
	for (var k = 0; k < 3; k++) { var t = A(o2, 1); s2 += t * 1; }
	return (s1 === s2 && o1.n === o2.n) ? 'same|' + o1.n : 'diff|' + s1 + '|' + s2 + '|' + o1.n + '|' + o2.n;
})()`, "same|9"},
		{"tooFewArguments", `
(function () {
	function A(i, j) { return i + j; }
	var s = 0;
	for (var k = 0; k < 3; k++) { s += A(k) * 1; }
	return s;
})()`, "NaN"},
		{"tooManyArguments", `
(function () {
	function A(i, j) { return i + j; }
	var log = '';
	function side(x) { log += 'x'; return x; }
	var s = 0;
	for (var k = 0; k < 3; k++) { s += A(k, 1, side(7)) * 1; }
	return s + '|' + log;
})()`, "6|xxx"},
		{"referencesOuterVariable", `
(function () {
	var g = 10;
	function B(i) { return i + g; }
	var s = 0;
	for (var k = 0; k < 4; k++) {
		if (k === 2) { g = 100; }
		s += B(k) * 1;
	}
	return s;
})()`, "226"},
		{"referencesGlobal", `
var gg = 5;
(function () {
	function B(i) { return i * gg; }
	var s = 0;
	for (var k = 0; k < 4; k++) {
		if (k === 2) { gg = 1; }
		s += B(k) * 1;
	}
	return s;
})()`, "10"},
		{"multipleStatements", `
(function () {
	function C(i) { var t = i * 2; return t + 1; }
	function D(i) { i = i + 1; return i * 2; }
	function E(i) { if (i > 1) { return 0; } return i; }
	var s = 0;
	for (var k = 0; k < 4; k++) { s += C(k) * 1 + D(k) * 1 + E(k) * 1; }
	return s;
})()`, "37"},
		{"divisionByZero", `
(function () {
	function Q(a, b) { return a / b; }
	function N(a) { return -a; }
	var out = '';
	for (var k = 0; k < 2; k++) {
		out += (Q(1, 0) * 1) + ',' + (Q(0, 0) * 1) + ',' + (Q(-1, 0) * 1) + ',' + (1 / (N(0) * 1)) + ';';
	}
	return out;
})()`, "Infinity,NaN,-Infinity,-Infinity;Infinity,NaN,-Infinity,-Infinity;"},
		{"negativeZeroResult", `
(function () {
	function Z(a, b) { return a * b; }
	var x = 0;
	for (var k = 0; k < 2; k++) { x = Z(-1, 0) + 0 * 1; }
	var y = 0;
	for (var k = 0; k < 2; k++) { y = -Z(1, 0) * 1; }
	return Object.is(x, 0) + '|' + Object.is(y, -0);
})()`, "true|true"},
		{"unaryPlus", `
(function () {
	function U(a) { return +a + -(-a); }
	var s = 0;
	for (var k = 0; k < 3; k++) { s += U(k) * 1; }
	return s;
})()`, "6"},
		{"integerPrecision", `
(function () {
	function P(a, b) { return a * b + 1; }
	function S(a, b) { return a + b - 1; }
	var pairs = [[94906267, 94906267], [1099511627776, 1048577], [9007199254740991, 2], [-3037000499, 3037000499], [123456789, 987654321]];
	var out = [];
	for (var r = 0; r < 2; r++) {
		for (var k = 0; k < pairs.length; k++) {
			var a = pairs[k][0], b = pairs[k][1];
			var inl = P(a, b) * 1 + 0;
			var gen = P.call(null, a, b);
			var inl2 = S(a, b) * 1 + 0;
			var gen2 = S.call(null, a, b);
			out.push(inl === gen && inl2 === gen2);
		}
	}
	return out.join(',');
})()`, "true,true,true,true,true,true,true,true,true,true"},
		{"nestedTree", `
(function () {
	function A(i, j) { return 1 / (((i + j) * (i + j + 1)) / 2 + i + 1); }
	var s = 0, t = 0;
	for (var i = 0; i < 5; i++) {
		for (var j = 0; j < 5; j++) {
			s += (A(i, j) + A(j, i)) * 2 - A(i, i) / 3 + A(i + 1, j * 2);
			var a1 = A.call(null, i, j), a2 = A.call(null, j, i), a3 = A.call(null, i, i), a4 = A.call(null, i + 1, j * 2);
			t += (a1 + a2) * 2 - a3 / 3 + a4;
		}
	}
	return s === t;
})()`, "true"},
		{"arrayElementArguments", `
(function () {
	function A(i, j) { return i * 10 + j; }
	var v = [1, 2, 3, 4];
	var s = 0;
	for (var k = 0; k < 3; k++) { s += A(v[k], v[k + 1]) * 1; }
	return s;
})()`, "69"},
		{"nonNumericContext", `
(function () {
	function A(i, j) { return i + j; }
	var log = [];
	A(1, 2);
	var x = A(1, 2);
	var y = '' + A('a', 2);
	for (var k = 0; k < 2; k++) { log.push(A(k, 1)); }
	return x + '|' + y + '|' + log.join(',');
})()`, "3|a2|1,2"},
		{"strictBlockFunction", `
(function () {
	'use strict';
	var s = 0;
	{
		function L(a) { return a * 3; }
		for (var k = 0; k < 4; k++) { s += L(k) * 1; }
	}
	return s;
})()`, "18"},
		{"closureRecreated", `
(function () {
	function outer(m) {
		function A(i) { return i * 2; }
		var s = 0;
		for (var k = 0; k < 3; k++) { s += A(k) * m; }
		return s;
	}
	return outer(1) + outer(10);
})()`, "66"},
		{"duplicateDeclaration", `
(function () {
	function A(i, j) { return i + j; }
	function A(i, j) { return i * j; }
	var s = 0;
	for (var k = 0; k < 4; k++) { s += A(k, 3) * 1; }
	return s;
})()`, "18"},
		{"shadowedByParameter", `
(function () {
	function A(i, j) { return i + j; }
	function f(A) {
		var s = 0;
		for (var k = 0; k < 3; k++) { s += A(k, 1) * 1; }
		return s;
	}
	return f(function (i, j) { return i * 100; });
})()`, "300"},
		{"argumentEvaluationOrder", `
(function () {
	function A(i, j) { return i - j; }
	var log = '';
	function a() { log += 'a'; return 5; }
	function b() { log += 'b'; return 2; }
	var s = 0;
	for (var k = 0; k < 2; k++) { s += A(a(), b()) * 1; }
	return s + '|' + log;
})()`, "6|abab"},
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
