package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestRegArithSetPropSemantics pins the `o.n += rhs` / `o.n -= rhs`
// statement semantics that the Issue #215 fusion (regArithSetProp, its
// batches and the read CSE inside them) must preserve. The fused path
// fires only for shape-mode data properties read and written through
// warm inline caches and number operands; everything else (getters,
// setters, Proxy, dictionary mode, strings, BigInt, valueOf, frozen
// objects, TDZ) must behave exactly as the generic sequence. Every
// interesting case is reached after a warming loop, so the caches are
// hot when it runs. These cases run against the plain engine semantics,
// so they must pass with the fusion on or off.
func TestRegArithSetPropSemantics(t *testing.T) {
	tests := []struct{ name, src, want string }{
		// --- the fused shapes ---
		{"basic", `
function f() {
	var o = { a: 1, b: 100 };
	for (var i = 0; i < 10; i++) { o.a += 2; o.b -= o.a; }
	return o.a + '|' + o.b;
}
f();`, "21|-20"},
		{"numericTreeRHS", `
function f() {
	var o = { v: 0, m: 2 };
	var d = 3, g = 0.5;
	for (var i = 0; i < 4; i++) { o.v -= d * o.m * g; }
	return o.v;
}
f();`, "-12"},
		{"stackRHS", `
function f(dt) {
	var b = { x: 1, vx: 2 };
	for (var i = 0; i < 5; i++) { b.x += dt * b.vx; }
	return b.x;
}
f(3);`, "31"},
		{"thisReceiver", `
function P(x, v) { this.x = x; this.v = v; }
P.prototype.step = function () { this.x += this.v; this.v -= 1; };
var p = new P(0, 3);
for (var i = 0; i < 5; i++) { p.step(); }
p.x + '|' + p.v;`, "5|-2"},
		{"strictClass", `
class C {
	constructor() { this.a = 0; this.b = 10; }
	tick(k) { this.a += k; this.b -= this.a; }
}
var c = new C();
for (var i = 1; i <= 4; i++) { c.tick(i); }
c.a + '|' + c.b;`, "10|-10"},
		{"nbodyStep", `
function Body(x, y, z, vx, vy, vz, mass) {
	this.x = x; this.y = y; this.z = z;
	this.vx = vx; this.vy = vy; this.vz = vz;
	this.mass = mass;
}
function advance(bodies, dt) {
	var n = bodies.length;
	for (var i = 0; i < n; i++) {
		var bi = bodies[i];
		for (var j = i + 1; j < n; j++) {
			var bj = bodies[j];
			var dx = bi.x - bj.x;
			var dy = bi.y - bj.y;
			var dz = bi.z - bj.z;
			var dist2 = dx * dx + dy * dy + dz * dz;
			var mag = dt / (dist2 * Math.sqrt(dist2));
			bi.vx -= dx * bj.mass * mag;
			bi.vy -= dy * bj.mass * mag;
			bi.vz -= dz * bj.mass * mag;
			bj.vx += dx * bi.mass * mag;
			bj.vy += dy * bi.mass * mag;
			bj.vz += dz * bi.mass * mag;
		}
	}
	for (var k = 0; k < n; k++) {
		var b = bodies[k];
		b.x += dt * b.vx;
		b.y += dt * b.vy;
		b.z += dt * b.vz;
	}
}
var r;
for (var rep = 0; rep < 5; rep++) {
	var bs = [new Body(0, 0, 0, 0, 0, 0, 2), new Body(3, 4, 0, 0, 0, 0, 1)];
	advance(bs, 1);
	r = [bs[0].vx, bs[0].vy, bs[1].vx, bs[1].vy, bs[0].x, bs[1].y].map(function (v) { return v.toFixed(6); }).join(',');
}
r;`, "0.024000,0.032000,-0.048000,-0.064000,0.024000,3.936000"},

		// --- number edge values ---
		{"nanFlow", `
function f() {
	var o = { a: 1, b: 1 };
	var z = 0;
	for (var i = 0; i < 5; i++) { o.a += z / z * 2 * 1; o.b -= 1; }
	return o.a + '|' + o.b;
}
f();`, "NaN|-4"},
		{"negativeZero", `
function f() {
	var o = { a: -0, b: 0, c: -0, d: 0 };
	var nz = -0;
	for (var i = 0; i < 5; i++) { o.a += nz * 1 * 1; o.b -= 0; o.c -= 0; o.d += nz; }
	return Object.is(o.a, -0) + '|' + Object.is(o.b, 0) + '|' + Object.is(o.c, -0) + '|' + Object.is(o.d, 0);
}
f();`, "true|true|true|true"},
		{"int32Overflow", `
function f() {
	var o = { a: 2147483646 };
	for (var i = 0; i < 3; i++) { o.a += 1; }
	return o.a;
}
f();`, "2147483649"},
		{"undefinedProperty", `
function f() {
	var objs = [{ x: 1 }, { x: 1 }, { x: 1 }];
	var r = [];
	for (var i = 0; i < 3; i++) {
		var o = objs[i];
		o.n += 1;
		r.push(String(o.n));
		o.n = 5;
		o.n += 1;
		r.push(o.n);
	}
	return r.join(',');
}
f();`, "NaN,6,NaN,6,NaN,6"},

		// --- non-number operands take the generic path ---
		{"stringOld", `
function f() {
	var o = { a: 1 };
	var out = [];
	for (var i = 0; i < 6; i++) {
		o.a += 1;
		if (i === 2) { o.a = 'n'; }
		out.push(o.a);
	}
	return out.join(',');
}
f();`, "2,3,n,n1,n11,n111"},
		{"stringRHS", `
function f() {
	var o = { t: 1, s: 'x' };
	for (var i = 0; i < 3; i++) { o.t += o.s; }
	return o.t;
}
f();`, "1xxx"},
		{"bigintMixError", `
function f() {
	var o = { a: 1 };
	var r = [];
	for (var i = 0; i < 6; i++) {
		if (i === 3) { o.a = 10n; }
		try { o.a += 1; r.push(String(o.a)); } catch (e) { r.push(e.name); }
	}
	return r.join(',');
}
f();`, "2,3,4,TypeError,TypeError,TypeError"},
		{"bigintBoth", `
function f() {
	var o = { b: 1n };
	for (var i = 0; i < 3; i++) { o.b += 2n; }
	return String(o.b);
}
f();`, "7"},
		{"valueOfOrder", `
function f() {
	var log = '';
	var o = { a: 1, b: 2 };
	for (var i = 0; i < 3; i++) { o.a += o.b; }
	o.a = { valueOf: function () { log += 'A'; return 1; } };
	o.b = { valueOf: function () { log += 'B'; return 2; } };
	o.a += o.b;
	return log + '|' + o.a;
}
f();`, "AB|3"},

		// --- receivers and properties the caches do not serve ---
		{"getterSetter", `
function f() {
	var o = { a: 1 };
	for (var i = 0; i < 3; i++) { o.a += 1; }
	var gets = 0, sets = [];
	var store = o.a;
	Object.defineProperty(o, 'a', {
		get: function () { gets++; return store; },
		set: function (v) { sets.push(v); store = v; },
		configurable: true
	});
	for (var i = 0; i < 3; i++) { o.a += 10; }
	return gets + '|' + sets.join(',') + '|' + store;
}
f();`, "3|14,24,34|34"},
		{"rhsGetterMutatesTarget", `
function f() {
	var o = { a: 1, b: 1 };
	for (var i = 0; i < 3; i++) { o.a += o.b; }
	Object.defineProperty(o, 'b', { get: function () { o.a = 100; return 1; }, configurable: true });
	o.a += o.b;
	return o.a;
}
f();`, "5"},
		{"rhsCallMutatesTarget", `
var o = { a: 1 };
function g() { o.a = 50; return 1; }
function f() { for (var i = 0; i < 3; i++) { o.a += 1; } o.a += g(); return o.a; }
f();`, "5"},
		{"proxyReceiver", `
function bump(o) { o.a += 1; }
var log = [];
var plain = { a: 1 };
var px = new Proxy({ a: 10 }, {
	get: function (t, k) { log.push('get:' + String(k)); return t[k]; },
	set: function (t, k, v) { log.push('set:' + String(k) + '=' + v); t[k] = v; return true; }
});
for (var i = 0; i < 3; i++) { bump(plain); bump(px); }
plain.a + '|' + log.join(',');`, "4|get:a,set:a=11,get:a,set:a=12,get:a,set:a=13"},
		{"dictionaryMode", `
function f() {
	var o = { a: 1, b: 2, c: 3 };
	var r = [];
	for (var i = 0; i < 6; i++) {
		if (i === 3) { delete o.b; }
		o.a += 1; o.c -= 1;
		r.push(o.a + ':' + o.c);
	}
	return r.join(',');
}
f();`, "2:2,3:1,4:0,5:-1,6:-2,7:-3"},
		{"protoDataProperty", `
function f() {
	var proto = { a: 1 };
	var r = [];
	for (var i = 0; i < 3; i++) {
		var o = Object.create(proto);
		o.a += 1;
		r.push(o.a + ':' + proto.a + ':' + Object.prototype.hasOwnProperty.call(o, 'a'));
	}
	return r.join(',');
}
f();`, "2:1:true,2:1:true,2:1:true"},
		{"frozenSloppy", `
function f() {
	var o = { a: 1 };
	for (var i = 0; i < 3; i++) { o.a += 1; }
	Object.freeze(o);
	o.a += 1;
	return o.a;
}
f();`, "4"},
		{"frozenStrict", `
function g() {
	'use strict';
	var o = { a: 1 };
	for (var i = 0; i < 3; i++) { o.a += 1; }
	Object.freeze(o);
	try { o.a += 1; return 'no'; } catch (e) { return e.name + '|' + o.a; }
}
g();`, "TypeError|4"},
		{"nonWritable", `
function f() {
	var o = { a: 1, b: 1 };
	for (var i = 0; i < 3; i++) { o.a += 1; o.b += 1; }
	Object.defineProperty(o, 'a', { writable: false });
	for (var i = 0; i < 3; i++) { o.a += 1; o.b += 1; }
	return o.a + '|' + o.b;
}
f();`, "4|7"},
		{"arrayLength", `
function f() {
	var a = [1, 2, 3, 4, 5];
	for (var i = 0; i < 3; i++) { a.length -= 1; }
	return a.join(',');
}
f();`, "1,2"},
		{"nullReceiver", `
function f() {
	var o = { a: 1 };
	for (var i = 0; i < 3; i++) { o.a += 1; }
	o = null;
	try { o.a += 1; return 'no'; } catch (e) { return e.name; }
}
f();`, "TypeError"},
		{"tdzInRHS", `
function f() {
	var o = { a: 1 };
	for (var i = 0; i < 3; i++) { o.a += 1; }
	try { o.a += z; } catch (e) { return e.name + '|' + o.a; }
	let z = 1;
	return 'no';
}
f();`, "ReferenceError|4"},

		// --- batches and the read CSE ---
		{"aliasedReceivers", `
function f(p, q) {
	for (var i = 0; i < 3; i++) {
		p.x += q.m;
		q.m += 1;
		p.y += q.m;
	}
	return p.x + '|' + p.y + '|' + q.m;
}
var a = { x: 0, y: 0, m: 1 };
var b = { x: 0, y: 0, m: 1 };
f(a, b) + '/' + f(a, a);`, "6|9|4/12|18|4"},
		{"batchMemberFallsBack", `
function f(o, p) { o.a += 1; p.b += o.a; o.c -= p.b; }
var log = [];
var o = { a: 0, c: 0 };
var plain = { b: 0 };
var px = new Proxy({ b: 0 }, {
	get: function (t, k) { log.push('g' + String(k)); return t[k]; },
	set: function (t, k, v) { log.push('s' + String(k)); t[k] = v; return true; }
});
for (var i = 0; i < 3; i++) { f(o, plain); }
var mid = o.a + ':' + o.c + ':' + plain.b;
f(o, px); f(o, px);
mid + '|' + o.a + ':' + o.c + ':' + px.b + '|' + log.join(',');`, "3:-10:6|5:-23:9|gb,sb,gb,gb,sb,gb,gb"},
		{"cachedReadAfterOwnStore", `
function f() {
	var o = { a: 1, b: 0 };
	for (var i = 0; i < 4; i++) { o.b += o.a; o.a += 1; o.b += o.a; }
	return o.a + '|' + o.b;
}
f();`, "5|24"},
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
