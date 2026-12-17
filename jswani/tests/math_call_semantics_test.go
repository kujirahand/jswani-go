package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestMathCallSemantics pins the Math.* call semantics that the
// Issue #180 C1 call fusion (stackMathCall) must preserve. The fused
// path fires only when the global Math binding resolves to the
// standard Math object, the callee resolves to one of the standard
// Math method objects, and every argument converts to a number
// without running user code; everything else must behave exactly as
// the generic call does. These cases run against the plain engine
// semantics, so they must pass with the fusion on or off.
func TestMathCallSemantics(t *testing.T) {
	tests := []struct{ name, src, want string }{
		// --- basics ---
		{"sqrt", `Math.sqrt(4) + '|' + Math.sqrt(2)`, "2|1.4142135623730951"},
		{"abs", `Math.abs(-3) + '|' + Math.abs(3) + '|' + Math.abs(-0)`, "3|3|0"},
		{"floorCeil", `Math.floor(1.5) + '|' + Math.ceil(1.5) + '|' + Math.floor(-1.5) + '|' + Math.ceil(-1.5)`, "1|2|-2|-1"},
		{"pow", `Math.pow(2, 10) + '|' + Math.pow(2, -1) + '|' + Math.pow(9, 0.5)`, "1024|0.5|3"},
		{"atan2", `Math.atan2(0, -1) + '|' + Math.atan2(1, 0)`, "3.141592653589793|1.5707963267948966"},
		{"maxMin", `Math.max(1, 5, 3) + '|' + Math.min(1, 5, 3) + '|' + Math.max() + '|' + Math.min()`, "5|1|-Infinity|Infinity"},
		{"manyArgs", `Math.max(1, 2, 3, 4, 5) + '|' + Math.sqrt(9, 999)`, "5|3"},
		{"expLog", `Math.exp(0) + '|' + Math.log(Math.E) + '|' + Math.log2(8) + '|' + Math.log10(1000)`, "1|1|3|3"},
		{"trig", `Math.sin(0) + '|' + Math.cos(0) + '|' + Math.tan(0)`, "0|1|0"},

		// --- special values ---
		{"sqrtNegZero", `Object.is(Math.sqrt(-0), -0) + '|' + Object.is(Math.sqrt(0), 0)`, "true|true"},
		{"sqrtNaNInf", `Math.sqrt(NaN) + '|' + Math.sqrt(Infinity) + '|' + Math.sqrt(-1)`, "NaN|Infinity|NaN"},
		{"roundHalf", `Math.round(0.5) + '|' + Math.round(2.5) + '|' + Math.round(-2.5) + '|' + Math.round(-0.6)`, "1|3|-2|-1"},
		{"roundNegHalfZero", `Object.is(Math.round(-0.5), -0) + '|' + Object.is(Math.round(0.4), 0)`, "true|true"},
		{"signEdges", `Math.sign(-3) + '|' + Math.sign(3) + '|' + Object.is(Math.sign(-0), -0) + '|' + Object.is(Math.sign(0), 0) + '|' + Math.sign(NaN)`, "-1|1|true|true|NaN"},
		{"truncEdges", `Math.trunc(-1.5) + '|' + Math.trunc(1.9) + '|' + Object.is(Math.trunc(-0.5), -0)`, "-1|1|true"},
		{"maxMinZeroSign", `Object.is(Math.max(-0, 0), 0) + '|' + Object.is(Math.max(-0, 0), -0) + '|' + Object.is(Math.min(-0, 0), -0) + '|' + Object.is(Math.min(0, -0), -0)`, "true|false|true|true"},
		{"maxMinNaN", `Math.max(NaN, 1) + '|' + Math.min(1, NaN)`, "NaN|NaN"},
		{"powEdges", `Math.pow(0, 0) + '|' + Math.pow(NaN, 0) + '|' + Math.pow(1, Infinity) + '|' + Math.pow(-2, 0.5) + '|' + Math.pow(2, 53)`, "1|1|NaN|NaN|9007199254740992"},
		{"powIntExact", `Math.pow(3, 33)`, "5559060566555523"},
		{"floorHuge", `Math.floor(4503599627370495.5) + '|' + Math.ceil(-4503599627370495.5)`, "4503599627370495|-4503599627370495"},

		// --- pure conversions (no user code) ---
		{"stringArg", `Math.sqrt('16') + '|' + Math.floor('2.7') + '|' + Math.abs('-5')`, "4|2|5"},
		{"boolNullUndef", `Math.sqrt(true) + '|' + Math.sqrt(null) + '|' + Math.sqrt(undefined) + '|' + Math.sqrt()`, "1|0|NaN|NaN"},
		{"numericContext", `
var s = 0;
for (var i = 0; i < 5; i++) { s += Math.sqrt(i * i); }
s;`, "10"},

		// --- arguments that run user code must take the generic path ---
		// Looped like the tampering cases: the fusion only fires
		// once the call site's caches are warm.
		{"valueOfArg", `
var log = '';
var o = { valueOf: function () { log += 'v'; return 25; } };
var r = 0;
for (var i = 0; i < 3; i++) { r = Math.sqrt(o); }
log + '|' + r;`, "vvv|5"},
		{"valueOfOrder", `
var log = '';
var a = { valueOf: function () { log += 'a'; return 16; } };
var b = { valueOf: function () { log += 'b'; return 2; } };
var r = 0;
for (var i = 0; i < 3; i++) { r = Math.pow(a, b); }
log + '|' + r;`, "ababab|256"},
		{"maxCoercesAllAfterNaN", `
var log = '';
function mk(tag, v) { return { valueOf: function () { log += tag; return v; } }; }
var a = mk('a', 1), b = mk('b', NaN), c = mk('c', 3);
var r = 0;
for (var i = 0; i < 3; i++) { r = Math.max(a, b, c); }
log + '|' + r;`, "abcabcabc|NaN"},
		{"maxMinPureNaNCoercesLaterArgs", `
var log = '';
var o = { valueOf: function () { log += 'v'; return 1; } };
var out = '';
for (var i = 0; i < 3; i++) {
	out += Math.max(NaN, o) + ',' + Math.max(1, NaN, o) + ',' + Math.min(NaN, o) + ';';
}
log + '|' + out;`, "vvvvvvvvv|NaN,NaN,NaN;NaN,NaN,NaN;NaN,NaN,NaN;"},
		{"symbolArgThrows", `
var out = '';
for (var i = 0; i < 3; i++) {
	try { Math.sqrt(Symbol('s')); out += 'no'; } catch (e) { out += e instanceof TypeError ? 'T' : '?'; }
}
out;`, "TTT"},
		{"bigintArgThrows", `
var out = '';
for (var i = 0; i < 3; i++) {
	try { Math.sqrt(4n); out += 'no'; } catch (e) { out += e instanceof TypeError ? 'T' : '?'; }
}
out;`, "TTT"},

		// --- callee / receiver tampering must take the generic path ---
		// The call sites run in loops so the inline caches warm up on
		// the tampered value: a single execution would take the
		// generic path anyway and prove nothing about the fusion.
		{"replacedMethod", `
var orig = Math.sqrt;
Math.sqrt = function (x) { return 99; };
var a = 0;
for (var i = 0; i < 3; i++) { a = Math.sqrt(4); }
Math.sqrt = orig;
var b = 0;
for (var i = 0; i < 3; i++) { b = Math.sqrt(4); }
a + '|' + b;`, "99|2"},
		{"swappedMethod", `
var orig = Math.sqrt;
Math.sqrt = Math.abs;
var a = 0;
for (var i = 0; i < 3; i++) { a = Math.sqrt(-4); }
Math.sqrt = orig;
a + '|' + Math.sqrt(4);`, "4|2"},
		{"deletedMethod", `
var orig = Math.sqrt;
delete Math.sqrt;
var a;
for (var i = 0; i < 3; i++) {
	try { Math.sqrt(4); a = 'no'; } catch (e) { a = e instanceof TypeError ? 'TypeError' : 'other'; }
}
Math.sqrt = orig;
a + '|' + Math.sqrt(9);`, "TypeError|3"},
		{"getterMethod", `
var orig = Object.getOwnPropertyDescriptor(Math, 'sqrt');
var log = '';
Object.defineProperty(Math, 'sqrt', { configurable: true, get: function () { log += 'g'; return orig.value; } });
var a = 0;
for (var i = 0; i < 3; i++) { a = Math.sqrt(36); }
Object.defineProperty(Math, 'sqrt', orig);
log + '|' + a;`, "ggg|6"},
		{"mathObjectReplaced", `
var realMath = Math;
globalThis.Math = { sqrt: function (x) { return 7; } };
var a = 0;
for (var i = 0; i < 3; i++) { a = Math.sqrt(4); }
globalThis.Math = realMath;
a + '|' + Math.sqrt(4);`, "7|2"},
		{"mathNotObject", `
var realMath = Math;
globalThis.Math = 5;
var a;
try { Math.sqrt(4); a = 'no'; } catch (e) { a = e instanceof TypeError ? 'TypeError' : 'other'; }
globalThis.Math = realMath;
a;`, "TypeError"},
		{"extractedStillWorks", `
var s = Math.sqrt;
s(81);`, "9"},
		{"thisIgnored", `
var f = Math.floor;
Reflect.apply(f, { marker: 1 }, [3.7]);`, "3"},
		{"evalShadow", `
(function () {
	function readSqrt(x) { return Math.sqrt(x); }
	var a = 0;
	for (var i = 0; i < 3; i++) { a = readSqrt(9); }
	var before = a;
	eval("var Math = { sqrt: function (x) { return 42; } }");
	for (var i = 0; i < 3; i++) { a = readSqrt(9); }
	return before + '|' + a;
})()`, "3|42"},
		{"evalShadowArg", `
(function () {
	function readFloor(x) { return Math.floor(x); }
	var a = 0;
	for (var i = 0; i < 3; i++) { a = readFloor(9.5); }
	var before = a;
	eval("var Math = { floor: function (x) { return -1; } }");
	for (var i = 0; i < 3; i++) { a = readFloor(9.5); }
	return before + '|' + a;
})()`, "9|-1"},
		// --- tampering AFTER the fused path has captured the
		// standard method: the warm loop runs first, so the identity
		// table and the call-site memo already hold the standard
		// object when the tampering happens.
		{"replacedAfterCapture", `
var orig = Math.sqrt;
var a = 0;
for (var i = 0; i < 3; i++) { a += Math.sqrt(4); }
Math.sqrt = function (x) { return 99; };
var b = 0;
for (var i = 0; i < 3; i++) { b = Math.sqrt(4); }
Math.sqrt = orig;
var c = 0;
for (var i = 0; i < 3; i++) { c = Math.sqrt(4); }
a + '|' + b + '|' + c;`, "6|99|2"},
		{"swappedAfterCapture", `
var orig = Math.sqrt;
var a = 0;
for (var i = 0; i < 3; i++) { a += Math.sqrt(4); }
Math.sqrt = Math.abs;
var b = 0;
for (var i = 0; i < 3; i++) { b = Math.sqrt(-4); }
Math.sqrt = orig;
a + '|' + b;`, "6|4"},
		{"deletedAfterCapture", `
var orig = Math.sqrt;
var a = 0;
for (var i = 0; i < 3; i++) { a += Math.sqrt(4); }
delete Math.sqrt;
var b;
for (var i = 0; i < 3; i++) {
	try { Math.sqrt(4); b = 'no'; } catch (e) { b = e instanceof TypeError ? 'TypeError' : 'other'; }
}
Math.sqrt = orig;
a + '|' + b + '|' + Math.sqrt(9);`, "6|TypeError|3"},
		{"getterAfterCapture", `
var orig = Object.getOwnPropertyDescriptor(Math, 'sqrt');
var a = 0;
for (var i = 0; i < 3; i++) { a += Math.sqrt(36); }
var log = '';
Object.defineProperty(Math, 'sqrt', { configurable: true, get: function () { log += 'g'; return orig.value; } });
var b = 0;
for (var i = 0; i < 3; i++) { b = Math.sqrt(36); }
Object.defineProperty(Math, 'sqrt', orig);
a + '|' + log + '|' + b;`, "18|ggg|6"},
		{"mathReplacedAfterCapture", `
var realMath = Math;
var a = 0;
for (var i = 0; i < 3; i++) { a += Math.sqrt(4); }
globalThis.Math = { sqrt: function (x) { return 7; } };
var b = 0;
for (var i = 0; i < 3; i++) { b = Math.sqrt(4); }
globalThis.Math = realMath;
a + '|' + b;`, "6|7"},

		// --- global lexical bindings shadow the global object's
		// properties (readCached must decline them, TDZ included)
		{"globalLetArgShadow", `
globalThis.x = 16;
let x = 25;
var out = [];
for (var i = 0; i < 3; i++) { out.push(Math.sqrt(x)); }
out.join(',');`, "5,5,5"},
		{"globalLetTDZ", `
globalThis.y = 16;
var out = [];
for (var i = 0; i < 2; i++) {
	try { out.push(Math.sqrt(y)); } catch (e) { out.push(e.name); }
}
let y = 25;
out.join(',');`, "ReferenceError,ReferenceError"},
		{"globalLetMathSameScript", `
function f(x) { return Math.sqrt(x); }
let Math = { sqrt: function (x) { return 42; } };
var b = 0;
for (var i = 0; i < 3; i++) { b = f(9); }
b;`, "42"},
		{"evalNoShadowOutside", `
function readSqrt(x) { return Math.sqrt(x); }
(function () {
	eval("var Math = { sqrt: function (x) { return 42; } }");
	return 0;
})();
readSqrt(9);`, "3"},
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

// TestMathCallGlobalLetAcrossScripts pins the cross-script form of
// the global lexical shadow: a fused call site warmed by one script
// must honour a `let Math` binding created by a later script in the
// same Runtime (the binding lives in the global stash, not on the
// global object).
func TestMathCallGlobalLetAcrossScripts(t *testing.T) {
	r := jswani.New()
	if _, err := r.RunString(`function f(x) { return Math.sqrt(x); } f(9); f(9);`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`let Math = { sqrt: function (x) { return 42; } };`); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunString(`f(9);`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "42" {
		t.Fatalf("got %q want %q", got, "42")
	}
}
