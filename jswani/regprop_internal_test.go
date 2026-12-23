package jswani

import (
	"fmt"
	"testing"
)

// regPropScripts exercise named property reads with a register receiver
// (Issue #90 round 26) for every kind of receiver that leaves the fast
// path: accessors (own and inherited), proxies, primitives, nullish
// values, dictionary-mode objects, arrays and array-likes, shape changes
// between reads, and an uninitialised let binding.
var regPropScripts = []string{
	// The integration loop of n-body: getPropNum, _dup + getProp and
	// getProp on locals, with the inline cache warm.
	`(function () {
		function B(x, v, m) { this.x = x; this.vx = v; this.mass = m; }
		function step(bs, dt) {
			var n = bs.length;
			for (var i = 0; i < n; i++) {
				var bi = bs[i];
				for (var j = i + 1; j < n; j++) {
					var bj = bs[j];
					var dx = bi.x - bj.x;
					bi.vx -= dx * bj.mass * dt;
					bj.vx += dx * bi.mass * dt;
				}
			}
			for (var k = 0; k < n; k++) { var b = bs[k]; b.x += dt * b.vx; }
		}
		var bs = [new B(0, 1, 2), new B(1.5, -0.5, 1), new B(-2, 0.25, 3)];
		for (var s = 0; s < 200; s++) { step(bs, 0.01); }
		return bs.map(function (b) { return b.x.toFixed(9) + "," + b.vx.toFixed(9); }).join(" ");
	})()`,
	// this as the receiver, in a method, a constructor and a plain
	// (sloppy) call where this is the global object.
	`(function () {
		function P(x) { this.x = x; }
		P.prototype.get = function () { return this.x + this.x * 1.5; };
		P.prototype.inc = function () { this.x += 1; return this.x; };
		var p = new P(2), out = [];
		for (var i = 0; i < 3; i++) { out.push(p.get(), p.inc()); }
		// With arguments, this (stack[sb]) and the last argument
		// (stack[sb+args]) are different slots.
		P.prototype.add = function (d, e) { return this.x + d + e; };
		P.prototype.addNum = function (d, e) { return this.x * 1.5 + d * e; };
		P.prototype.pick = function (q) { return this.x + "/" + q.x + "/" + this.x * 2; };
		out.push(p.add(10, 20), p.addNum(3, 4), p.pick(new P(100)), p.pick(new P(200)));
		globalThis.gx = 7;
		function g() { return this.gx; }
		out.push(g());
		return out.join();
	})()`,
	// A shape change after the cache warmed up, and a property moved
	// behind an accessor.
	`(function () {
		var log = "";
		function rd(o) { return o.x; }
		function rdNum(o) { return o.x * 2; }
		function upd(o) { o.x += 1; return o.x; }
		var a = {x: 1}, out = [];
		for (var i = 0; i < 5; i++) { out.push(rd(a), rdNum(a), upd(a)); }
		a.y = 2; out.push(rd(a), rdNum(a), upd(a));
		delete a.y; out.push(rd(a), rdNum(a), upd(a));
		Object.defineProperty(a, "x", {get: function () { log += "g"; return 10; }, set: function (v) { log += "s" + v; }});
		out.push(rd(a), rdNum(a), upd(a));
		return out.join() + " " + log;
	})()`,
	// A let receiver read before initialisation.
	`(function () {
		function f() { try { return o.x; } catch (e) { return e.name; } let o = {x: 1}; }
		function g() { try { o.x += 1; } catch (e) { return e.name; } let o = {x: 1}; }
		function h() { try { return o.x * 2; } catch (e) { return e.name; } let o = {x: 1}; }
		return f() + g() + h();
	})()`,
	// Array length changing under the loop, and length on a subclass.
	`(function () {
		var a = [1, 2, 3], s = 0;
		for (var i = 0; i < a.length; i++) { s += a[i]; if (i === 1) { a.push(10); } }
		class A extends Array {}
		var b = new A(); b.push(1, 2);
		var c = [1, 2, 3, 4]; c.length = 2;
		var d = []; d[100] = 1;
		var lengths = [b.length, c.length, d.length, a.length * 1.5];
		return s + " " + lengths.join();
	})()`,
}

func init() {
	recvs := []string{
		`{x: 1.5, length: 4}`, `{x: "s", length: "4"}`,
		`Object.create({x: 2, length: 3})`,
		`Object.create(Object.create({x: 3, length: 9}))`,
		`(function () { var o = {}; for (var i = 0; i < 100; i++) { o["k" + i] = i; } for (var i = 0; i < 90; i++) { delete o["k" + i]; } o.x = 4; o.length = 5; return o; })()`,
		`{get x() { log += "gx"; return 5; }, get length() { log += "gl"; return 6; }}`,
		`Object.create({get x() { log += "px"; return 6; }, get length() { log += "pl"; return 7; }})`,
		`new Proxy({x: 7, length: 8}, {get: function (t, k) { log += "P" + String(k); return t[k]; }})`,
		`[1, 2, 3]`, `[1, , 3]`, `new Array(5)`, `new Array(200000)`, `Object.freeze([1, 2])`,
		`(function () { var a = []; for (var i = 0; i < 3000; i++) { a.push(i); } a.length = 2500; return a; })()`,
		`(function () { var a = [1, 2]; a.x = 9; return a; })()`,
		`(function () { return arguments; })(1, 2, 3)`,
		`new Int8Array(4)`, `"abcd"`, `42`, `true`, `Symbol("s")`, `10n`,
		`function (a, b) {}`, `null`, `undefined`,
		`{x: {valueOf: function () { log += "v"; return 8; }}, length: {valueOf: function () { log += "w"; return 9; }}}`,
	}
	props := []string{"x", "length"}
	for _, r := range recvs {
		for _, p := range props {
			regPropScripts = append(regPropScripts, fmt.Sprintf(`
			var log = "";
			(function () {
				function rd(o) { return o.%[2]s; }
				function rdNum(o) { return o.%[2]s * 1.5; }
				function upd(o) { o.%[2]s += 1; return o.%[2]s; }
				function updStrict(o) { "use strict"; o.%[2]s -= 1; return o.%[2]s; }
				var out = [];
				[rd, rdNum, upd, updStrict].forEach(function (f) {
					var o = %[1]s;
					for (var i = 0; i < 3; i++) {
						try { out.push(f.name + " " + String(f(o))); }
						catch (e) { out.push(f.name + " " + e.name); }
					}
				});
				return out.join("\n") + "\n" + log;
			})()`, r, p))
		}
	}
}

func regPropRun(t *testing.T, src string, on bool) string {
	t.Helper()
	defer func(a, b bool) { enableRegProp, enableArrayLengthFast = a, b }(enableRegProp, enableArrayLengthFast)
	enableRegProp, enableArrayLengthFast = on, on
	return regOpsRun(t, src, true)
}

// Every script must give the same result with and without the fused
// reads and the array length fast path.
func TestRegPropDifferential(t *testing.T) {
	for i, src := range regPropScripts {
		off, on := regPropRun(t, src, false), regPropRun(t, src, true)
		if off != on {
			line, a, b := firstDiffLine(off, on)
			t.Errorf("script %d differs at line %d:\noff: %s\non:  %s\nscript:\n%s", i, line, a, b, src)
		}
	}
}

func TestRegPropEmitted(t *testing.T) {
	p, err := Compile("prop.js", `(function () {
		function P(x) { this.x = x; }
		P.prototype.f = function (o) {
			var a = o.x;          // regGetProp (argument receiver)
			var b = this.x;       // regGetProp (this)
			o.x += 1;             // regArithSetProp (head: regGetPropDup)
			var c = a * o.x;      // regGetPropNum
			return a + b + c + o.length; // regGetPropNum
		};
		return new P(1).f({x: 2}); // P.prototype: regGetProp
	})()`, false)
	if err != nil {
		t.Fatal(err)
	}
	// This is an instruction-shape test, not a semantic one. Since Issue
	// #215, `o.x += 1` as a statement matches `R dup getProp <rhs> add
	// setPropP` and fuseRegArithSetProps replaces R with regArithSetProp
	// before the register fusions run, so no regGetPropDup is left in the
	// code. The regGetPropDup still exists as the fused instruction's
	// decline head (orig), which is what the statement used to compile to.
	var plain, dup, num, rmw int
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			if _, ok := ins.(*regGetProp); ok {
				plain++
			}
			if _, ok := ins.(*regGetPropDup); ok {
				dup++
			}
			if _, ok := ins.(*regGetPropNum); ok {
				num++
			}
			if f, ok := ins.(*regArithSetProp); ok {
				rmw++
				if _, ok := f.orig.(*regGetPropDup); !ok {
					t.Fatalf("regArithSetProp.orig = %T, want *regGetPropDup", f.orig)
				}
			}
		}
	})
	if plain != 3 || dup != 0 || num != 2 || rmw != 1 {
		t.Fatalf("regGetProp=%d (want 3), regGetPropDup=%d (want 0), regGetPropNum=%d (want 2), regArithSetProp=%d (want 1)", plain, dup, num, rmw)
	}
}
