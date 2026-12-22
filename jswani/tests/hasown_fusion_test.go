package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestHasOwnFusionSemantics pins the obj.hasOwnProperty(key) call
// semantics that the Issue #210 call fusion (stackHasOwnCall) must
// preserve. The fused path fires only when the receiver is an object,
// the callee resolves without user code to the builtin
// Object.prototype.hasOwnProperty, and the key is a primitive;
// everything else must behave exactly as the generic call does. Every
// call site runs in a loop so the fusion is warm when the interesting
// case is reached. These cases run against the plain engine
// semantics, so they must pass with the fusion on or off.
func TestHasOwnFusionSemantics(t *testing.T) {
	tests := []struct{ name, src, want string }{
		// --- basics ---
		{"ownInheritedAbsent", `
function f(o, k) { return o.hasOwnProperty(k); }
var p = { inh: 1 };
var o = Object.create(p);
o.own = 2;
var r = '';
for (var i = 0; i < 5; i++) { r = f(o, 'own') + '|' + f(o, 'inh') + '|' + f(o, 'nope'); }
r;`, "true|false|false"},
		{"plainLiteralKeys", `
function g(o) { return o.hasOwnProperty(5) + '|' + o.hasOwnProperty('x') + '|' + o.hasOwnProperty(1.5); }
var o = { x: 1 };
o[5] = 1;
var r = '';
for (var i = 0; i < 5; i++) { r = g(o); }
r;`, "true|true|false"},
		{"replacedWithOtherNative", `
function g(o) { return o.hasOwnProperty('x'); }
var o = { x: 1 };
var warm = '';
for (var i = 0; i < 5; i++) { warm = g(o); }
var orig = Object.prototype.hasOwnProperty;
Object.prototype.hasOwnProperty = Object.prototype.toString;
var swapped = g(o);
Object.prototype.hasOwnProperty = orig;
warm + '|' + swapped + '|' + g(o);`, "true|[object Object]|true"},
		{"topLevelReceiver", `
var o = { a: 1 };
var r = '';
for (var i = 0; i < 5; i++) { r = o.hasOwnProperty('a') + '|' + o.hasOwnProperty('b'); }
r;`, "true|false"},
		{"classInstance", `
class C { constructor() { this.x = 1; } m() {} }
function f(o, k) { return o.hasOwnProperty(k); }
var c = new C();
var r = '';
for (var i = 0; i < 5; i++) {
	r = f(c, 'x') + '/' + f(c, 'm') + '/' + f(C.prototype, 'm') + '/' + f(Object.prototype, 'toString');
}
r;`, "true/false/true/true"},
		{"numericContext", `
function run() {
	var o = { a: 1 };
	var s = 0;
	for (var i = 0; i < 10; i++) {
		s += o.hasOwnProperty('a') * 2;
		s += o.hasOwnProperty('b');
	}
	return s;
}
run();`, "20"},

		// --- replaced or shadowed methods must be called ---
		{"protoReplacedAndRestored", `
function f(o, k) { return o.hasOwnProperty(k); }
var o = { a: 1 };
var out = [];
for (var i = 0; i < 5; i++) { out.push(f(o, 'a')); }
var saved = Object.prototype.hasOwnProperty;
var calls = 0;
Object.prototype.hasOwnProperty = function (k) { calls++; return 'X' + k; };
for (var i = 0; i < 5; i++) { out.push(f(o, 'a')); }
Object.prototype.hasOwnProperty = saved;
for (var i = 0; i < 5; i++) { out.push(f(o, 'b')); }
calls + '|' + out.join(',');`, "5|true,true,true,true,true,Xa,Xa,Xa,Xa,Xa,false,false,false,false,false"},
		{"ownShadowFunction", `
function f(o, k) { return o.hasOwnProperty(k); }
var o = { a: 1 };
var r = [];
for (var i = 0; i < 5; i++) { r.push(f(o, 'a')); }
o.hasOwnProperty = function (k) { return 'own:' + k; };
for (var i = 0; i < 5; i++) { r.push(f(o, 'a')); }
r.join(',');`, "true,true,true,true,true,own:a,own:a,own:a,own:a,own:a"},
		{"ownShadowNonCallable", `
function f(o, k) { return o.hasOwnProperty(k); }
var o = { a: 1 };
for (var i = 0; i < 5; i++) { f(o, 'a'); }
o.hasOwnProperty = 42;
var r = [];
for (var i = 0; i < 3; i++) {
	try { f(o, 'a'); r.push('no error'); } catch (e) { r.push(e instanceof TypeError); }
}
r.join(',');`, "true,true,true"},
		{"protoGetterMethod", `
function f(o, k) { return o.hasOwnProperty(k); }
var o = { a: 1 };
for (var i = 0; i < 5; i++) { f(o, 'a'); }
var log = '';
var p = {};
Object.defineProperty(p, 'hasOwnProperty', { get: function () { log += 'G'; return function (k) { return 'via:' + k; }; } });
var c = Object.create(p);
var r = [];
for (var i = 0; i < 3; i++) { r.push(f(c, 'a')); }
log + '|' + r.join(',');`, "GGG|via:a,via:a,via:a"},

		// --- receivers that must take the generic path ---
		{"nullProtoReceiver", `
function f(o, k) { return o.hasOwnProperty(k); }
var o = { a: 1 };
for (var i = 0; i < 5; i++) { f(o, 'a'); }
var n = Object.create(null);
n.a = 1;
var r = [];
for (var i = 0; i < 5; i++) {
	try { f(n, 'a'); r.push('no error'); } catch (e) { r.push(e instanceof TypeError); }
}
r.join(',');`, "true,true,true,true,true"},
		{"nullishReceiver", `
function f(o, k) { return o.hasOwnProperty(k); }
var o = { a: 1 };
for (var i = 0; i < 5; i++) { f(o, 'a'); }
var r = [];
var recvs = [undefined, null];
for (var j = 0; j < recvs.length; j++) {
	for (var i = 0; i < 2; i++) {
		try { f(recvs[j], 'a'); r.push('no error'); } catch (e) { r.push(e instanceof TypeError); }
	}
}
r.join(',');`, "true,true,true,true"},
		{"stringReceiver", `
function f(o, k) { return o.hasOwnProperty(k); }
var o = { a: 1 };
for (var i = 0; i < 5; i++) { f(o, 'a'); }
var r = '';
for (var i = 0; i < 5; i++) {
	r = f('abc', 0) + '|' + f('abc', 'length') + '|' + f('abc', 3) + '|' + f('abc', 'x');
}
r;`, "true|true|false|false"},
		{"arrayReceiver", `
function f(o, k) { return o.hasOwnProperty(k); }
var a = [10, 20];
var r = '';
for (var i = 0; i < 5; i++) { r = f(a, 1) + '|' + f(a, 2) + '|' + f(a, 'length') + '|' + f(a, '0'); }
r;`, "true|false|true|true"},
		{"proxyReceiver", `
function f(o, k) { return o.hasOwnProperty(k); }
var o = { a: 1 };
for (var i = 0; i < 5; i++) { f(o, 'a'); }
var log = '';
var px = new Proxy({ a: 1 }, {
	getOwnPropertyDescriptor: function (t, k) { log += k; return Reflect.getOwnPropertyDescriptor(t, k); }
});
var r = [];
for (var i = 0; i < 3; i++) { r.push(f(px, 'a')); }
log + '|' + r.join(',');`, "aaa|true,true,true"},

		// --- keys ---
		{"primitiveKeys", `
function f(o, k) { return o.hasOwnProperty(k); }
var s1 = Symbol('a'), s2 = Symbol('b');
var o = {};
o[5] = 1; o[1.5] = 1; o['7'] = 1; o[s1] = 1;
o['true'] = 1; o['null'] = 1; o['undefined'] = 1;
var r = '';
for (var i = 0; i < 5; i++) {
	r = [f(o, 5), f(o, '5'), f(o, 1.5), f(o, '1.5'), f(o, 7), f(o, '7'),
		f(o, s1), f(o, s2), f(o, true), f(o, null), f(o, undefined),
		f(o, 6), f(o, false)].join(',');
}
r;`, "true,true,true,true,true,true,true,false,true,true,true,false,false"},
		{"missingArgument", `
function g(o) { return o.hasOwnProperty(); }
var a = { undefined: 1 }, b = { x: 1 };
var r = '';
for (var i = 0; i < 5; i++) { r = g(a) + '|' + g(b); }
r;`, "true|false"},
		{"objectKeyToString", `
function f(o, k) { return o.hasOwnProperty(k); }
var o = { a: 1, b: 2 };
for (var i = 0; i < 5; i++) { f(o, 'a'); }
var log = '';
var key = {
	toString: function () { log += 't'; return 'a'; },
	valueOf: function () { log += 'v'; return 'zz'; }
};
var r = [];
for (var i = 0; i < 5; i++) { r.push(f(o, key)); }
log + '|' + r.join(',');`, "ttttt|true,true,true,true,true"},
		{"objectKeyValueOf", `
function f(o, k) { return o.hasOwnProperty(k); }
var o = { a: 1, b: 2 };
for (var i = 0; i < 5; i++) { f(o, 'a'); }
var log = '';
var key = { toString: null, valueOf: function () { log += 'v'; return 'b'; } };
var r = [];
for (var i = 0; i < 5; i++) { r.push(f(o, key)); }
log + '|' + r.join(',');`, "vvvvv|true,true,true,true,true"},
		{"objectKeyMutatesReceiver", `
function f(o, k) { return o.hasOwnProperty(k); }
var o = { a: 1 };
for (var i = 0; i < 5; i++) { f(o, 'a'); }
var key = { toString: function () { o.late = 1; return 'late'; } };
f(o, key);`, "true"},

		// --- receiver and property changes at one site ---
		{"receiverReassigned", `
function run() {
	var a = { x: 1 }, b = { x: 2 };
	delete b.x;
	var k = 'x';
	var o;
	var r = [];
	for (var i = 0; i < 8; i++) { o = (i % 2) ? b : a; r.push(o.hasOwnProperty(k)); }
	return r.join(',');
}
run();`, "true,false,true,false,true,false,true,false"},
		{"deleteBetweenCalls", `
function run() {
	var o = { x: 1, y: 2 };
	var r = [];
	for (var i = 0; i < 6; i++) {
		r.push(o.hasOwnProperty('x'));
		if (i === 2) { delete o.x; }
		if (i === 4) { o.x = 3; }
	}
	return r.join(',');
}
run();`, "true,true,true,false,false,true"},
		{"dictionaryMode", `
function run() {
	var o = {};
	for (var i = 0; i < 200; i++) { o['k' + i] = i; }
	for (var i = 0; i < 190; i++) { delete o['k' + i]; }
	var r = [];
	for (var j = 0; j < 5; j++) {
		r.push(o.hasOwnProperty('k195') + '/' + o.hasOwnProperty('k5') + '/' + o.hasOwnProperty('toString'));
	}
	return r.join(',');
}
run();`, "true/false/false,true/false/false,true/false/false,true/false/false,true/false/false"},
		{"protoMutation", `
function run() {
	var log = '';
	var proto = {};
	Object.defineProperty(proto, 'g', { get: function () { log += 'g'; return 1; } });
	var o = Object.create(proto);
	o.a = 1;
	var r = [];
	for (var i = 0; i < 4; i++) {
		r.push(o.hasOwnProperty('a') + '/' + o.hasOwnProperty('g') + '/' + o.hasOwnProperty('q'));
	}
	proto.q = 5;
	for (var i = 0; i < 4; i++) { r.push(o.hasOwnProperty('q')); }
	Object.prototype.q2 = 1;
	r.push(o.hasOwnProperty('q2'));
	delete Object.prototype.q2;
	o.q = 6;
	for (var i = 0; i < 4; i++) { r.push(o.hasOwnProperty('q')); }
	return log + '|' + r.join(',');
}
run();`, "|true/false/false,true/false/false,true/false/false,true/false/false,false,false,false,false,false,true,true,true,true"},
		{"setPrototypeOf", `
function run() {
	var o = { a: 1 };
	var r = [];
	for (var i = 0; i < 4; i++) { r.push(o.hasOwnProperty('a')); }
	Object.setPrototypeOf(o, { hasOwnProperty: function (k) { return 'p:' + k; } });
	for (var i = 0; i < 2; i++) { r.push(o.hasOwnProperty('a')); }
	return r.join(',');
}
run();`, "true,true,true,true,p:a,p:a"},

		// --- temporal dead zone ---
		{"tdzReceiver", `
function run() {
	try {
		(function () {
			for (var i = 0; i < 1; i++) { x.hasOwnProperty('a'); }
			let x = {};
		})();
		return 'no error';
	} catch (e) {
		return e instanceof ReferenceError;
	}
}
run();`, "true"},
		{"tdzArgument", `
function run() {
	try {
		(function () {
			var o = { a: 1 };
			for (var i = 0; i < 1; i++) { o.hasOwnProperty(k); }
			let k = 'a';
		})();
		return 'no error';
	} catch (e) {
		return e instanceof ReferenceError;
	}
}
run();`, "true"},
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
