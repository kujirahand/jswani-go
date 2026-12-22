package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// Semantics pinned for deferred stash materialisation (Issue #216): a
// stash created by enterFunc/enterBlock first lives in a vm-owned slot
// and is copied to the heap (sharing the allocation of the first closure
// that captures it) only when something that can outlive the activation
// stores it. The scripts only check observable behaviour, so they pass
// with and without the optimisation.

func runClosureSingleAllocCases(t *testing.T, tests []struct{ name, script, want string }) {
	t.Helper()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString(tc.script)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got := v.String(); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestClosureSingleAllocSharedState(t *testing.T) {
	runClosureSingleAllocCases(t, []struct{ name, script, want string }{
		{"mutableSharedCounter", `
(function () {
	function make() {
		let v = 1;
		const inc = function () { v += 10; return v; };
		v = 5;              // the maker writes after the closure exists
		const a = inc();    // the closure sees it
		const seen = v;     // the maker sees the closure's write
		v++;
		return [a, seen, inc(), v].join(",");
	}
	return make() + "|" + make();
})()`, "15,15,26,26|15,15,26,26"},
		{"returnedCounters", `
(function () {
	function makeCounter(start, step) {
		let val = start;
		return function (delta) { val = val + step + delta; return val; };
	}
	var a = makeCounter(0, 1), b = makeCounter(100, 10);
	var out = [a(0), b(0), a(1), b(1), a(0)];
	return out.join(",");
})()`, "1,110,3,121,4"},
		{"twoClosuresShareOneStash", `
(function () {
	function mk() {
		let n = 0;
		return [function () { return ++n; }, function () { return n; }, function (d) { n += d; }];
	}
	var p = mk(), q = mk();
	p[0](); p[0](); p[2](10); q[0]();
	return [p[1](), q[1]()].join(",");
})()`, "12,1"},
		{"makerContinuesAfterCapture", `
(function () {
	function mk() {
		let total = 0;
		const add = (x) => { total += x; return total; };
		for (let i = 1; i <= 4; i++) { total += i; add(i); }
		let later = 3;
		const mul = function () { return total * later; };
		later = 5;
		return [add(0), mul(), total].join(",");
	}
	return mk();
})()`, "20,100,20"},
		{"nestedPipeline", `
(function () {
	function makePipeline(a) {
		let acc = a;
		return function (b) {
			const scale = (b % 5) + 1;
			return function (c) { acc = acc + b * scale + c; return acc; };
		};
	}
	var s1 = makePipeline(1);
	var s2 = s1(2), s3 = s1(3);
	return [s2(1), s3(1), s2(0)].join(",");
})()`, "8,21,27"},
	})
}

func TestClosureSingleAllocBlocksAndLoops(t *testing.T) {
	runClosureSingleAllocCases(t, []struct{ name, script, want string }{
		{"perIterationLet", `
(function () {
	var fs = [];
	for (let i = 0; i < 4; i++) { fs.push(function () { return i; }); }
	var gs = [];
	for (let j = 0; j < 3; j++) { gs.push(() => j++); }
	return fs.map(f => f()).join(",") + "|" + gs.map(g => g() + ":" + g()).join(",");
})()`, "0,1,2,3|0:1,1:2,2:3"},
		{"blockLetClosures", `
(function () {
	var out = [];
	for (var k = 0; k < 3; k++) {
		let base = k * 100;
		const add = function (x) { base += x; return base; };
		out.push(add(1));
		out.push(add(2));
		{ let inner = base; out.push(function () { return inner + base; }()); }
	}
	return out.join(",");
})()`, "1,3,6,101,103,206,201,203,406"},
		{"blockClosuresOutliveBlock", `
(function () {
	var fns = [];
	for (var k = 0; k < 3; k++) { let v = k; fns.push(function () { return v++; }); }
	return fns.map(f => f() + ":" + f()).join(",");
})()`, "0:1,1:2,2:3"},
		{"twoClosuresInOneBlock", `
(function () {
	var r = [];
	for (var i = 0; i < 3; i++) {
		const k = i + 1;
		let bias = i * 2;
		const f = function (v) { return v * k + bias; };
		const g = function (v) { bias++; return v + k; };
		r.push(f(g(10)));
	}
	return r.join(",");
})()`, "12,27,44"},
		{"uncapturedBlocksBetweenCaptures", `
(function () {
	function g(n) { let a = n; if (n < 0) { return () => a; } { let b = a * 2; if (n < 0) return () => b; return a + b; } }
	let s = 0;
	let keep = () => s;
	for (var i = 0; i < 5; i++) { let t = i; if (i < 0) keep = () => t; s += g(t); }
	return keep();
})()`, "30"},
	})
}

func TestClosureSingleAllocRecursion(t *testing.T) {
	runClosureSingleAllocCases(t, []struct{ name, script, want string }{
		{"recursiveCaptures", `
(function () {
	function fib(n) {
		let m = n;
		const self = function () { return m; };
		if (n < 2) return self();
		return fib(n - 1) + fib(n - 2) + self() - m;
	}
	return String(fib(15));
})()`, "610"},
		{"deepRecursionCapturesThenMutates", `
(function () {
	function rec(n, acc) {
		let v = n;
		acc.push(() => v);
		if (n > 0) rec(n - 1, acc);
		v = v * 2;
		return acc;
	}
	var s = 0;
	rec(300, []).forEach(function (f) { s += f(); });
	return String(s);
})()`, "90300"},
		{"deepUncapturedThenCapture", `
(function () {
	function noCap(n) {
		let a = n;
		if (n < 0) { return () => a; }
		{
			let b = a + 1;
			if (n < 0) return () => b;
			if (n > 0) return noCap(n - 1) + b - a;
			return b - a;
		}
	}
	function outer() {
		let x = 7;
		const r = noCap(200);
		const f = () => x + r;
		x = 8;
		return f();
	}
	return String(outer()) + "," + String(outer());
})()`, "209,209"},
	})
}

func TestClosureSingleAllocExceptions(t *testing.T) {
	runClosureSingleAllocCases(t, []struct{ name, script, want string }{
		{"throwBeforeCapture", `
(function () {
	function risky(throwIt) {
		let v = 1;
		if (throwIt) throw new Error("boom" + v);
		return function () { return ++v; };
	}
	var out = [];
	for (var i = 0; i < 4; i++) {
		try { var f = risky(i % 2 === 1); out.push(f() + f()); }
		catch (e) { out.push(e.message); }
	}
	let mine = 40;
	const g = () => mine + 2;
	out.push(g());
	return out.join(",");
})()`, "5,boom1,5,boom1,42"},
		{"throwFromBlockInsideTry", `
(function () {
	let a = 1;
	let res = [];
	for (var i = 0; i < 3; i++) {
		try { { let b = i; if (i === 1) throw b; res.push(function () { return b + a; }); } }
		catch (e) { a += 10; { let c = e; res.push(function () { return c * 100 + a; }); } }
	}
	return res.map(f => f()).join(",");
})()`, "11,111,13"},
		{"throwThroughFramesWithPendingStashes", `
(function () {
	function leaf(n) { let x = n; if (n < 0) return () => x; throw new RangeError("r" + x); }
	function mid(n) { let y = n * 2; if (n < 0) return () => y; return leaf(y) + y; }
	function top(n) {
		let z = n;
		const get = () => z;
		try { return mid(n); } catch (e) { z += 100; return e.message + ":" + get(); }
	}
	return [top(1), top(2)].join(",");
})()`, "r2:101,r4:102"},
		{"finallyKeepsStash", `
(function () {
	function f() {
		let v = 1;
		var out = [];
		for (var i = 0; i < 2; i++) {
			try { let w = v + i; out.push(() => w); if (i === 0) continue; }
			finally { v += 10; out.push(() => v); }
		}
		return out.map(g => g()).join(",");
	}
	return f();
})()`, "1,21,12,21"},
	})
}

func TestClosureSingleAllocNestedCalls(t *testing.T) {
	runClosureSingleAllocCases(t, []struct{ name, script, want string }{
		{"closureCreatedInNestedCall", `
(function () {
	function outer() {
		let x = 1;
		function inner(y) { let z = y; return function () { return x + z; }; }
		const f = inner(10);
		x = 5;
		const g = inner(20);
		return [f(), g()].join(",");
	}
	return outer();
})()`, "15,25"},
		{"closuresFromNativeCallback", `
(function () {
	function mk() {
		let k = 3;
		var fs = [1, 2, 3].map(function (v) { let w = v * k; return () => w + k; });
		k = 4;
		return fs.map(f => f()).join(",");
	}
	return mk();
})()`, "7,10,13"},
		{"compose", `
(function () {
	function compose(f, g) { return function (x) { return f(g(x)); }; }
	var r = 0;
	for (var i = 0; i < 20; i++) {
		const k = (i % 11) + 1;
		const bias = i % 29;
		const fn = compose(function (v) { return v * k + bias; }, function (v) { return v + k * 3; });
		r += fn(i);
	}
	return String(r);
})()`, "3738"},
		{"constructorAndMethods", `
(function () {
	function Counter(n) { let c = n; this.inc = function () { return ++c; }; this.get = () => c; }
	class Box {
		constructor(v) { let inner = v; this.read = () => inner; this.write = (x) => { inner = x; }; }
		m() { let t = 5; return { f() { return t++; } }; }
	}
	var a = new Counter(1), b = new Box(2);
	a.inc(); b.write(9);
	var o = b.m();
	return [a.get(), b.read(), o.f(), o.f()].join(",");
})()`, "2,9,5,6"},
	})
}

func TestClosureSingleAllocArguments(t *testing.T) {
	runClosureSingleAllocCases(t, []struct{ name, script, want string }{
		{"mappedArgumentsWithClosure", `
(function () {
	function f(a, b) {
		const get = () => a + ":" + b;
		arguments[0] = "A";
		b = "B";
		return get() + "|" + arguments[1] + "|" + arguments.length;
	}
	return [f(1, 2), f(1), f(1, 2, 3)].join(",");
})()`, "A:B|B|2,A:B|undefined|1,A:B|B|3"},
		{"mappedArgumentsOutliveCall", `
(function () {
	function g(a) { var args = arguments; var get = function () { return a; }; return [args, get]; }
	var p = g(1);
	p[0][0] = 9;
	var q = g(2);
	return [p[1](), q[1](), q[0][0]].join(",");
})()`, "9,2,2"},
		{"mappedArgumentsWithoutClosureCreation", `
(function () {
	function h(a) { var args = arguments; if (a < 0) { return () => a; } a = a + 1; return args; }
	var as = h(1);
	var other = h(5);
	function noise(n) { let x = n; if (n < 0) return () => x; let y = x + 1; return y; }
	noise(100); noise(200);
	as[0] = as[0] * 10;
	return [as[0], other[0], as.length].join(",");
})()`, "20,6,1"},
		{"argumentsCalleeRecursion", `
(function () {
	function sum(n, acc) {
		const add = () => acc + n;
		if (n === 0) return acc;
		return arguments.callee(n - 1, add());
	}
	return String(sum(10, 0));
})()`, "55"},
	})
}

func TestClosureSingleAllocGenerators(t *testing.T) {
	runClosureSingleAllocCases(t, []struct{ name, script, want string }{
		{"suspendWithCapturedStash", `
(function () {
	function* g3() { let a = 1; let b = 2; yield a; a += b; yield a; const f = () => a + b; yield f(); }
	function noise(n) { let x = n * 1000; if (n < 0) return () => x; let y = x + 1; return y; }
	var it = g3();
	var out = [];
	out.push(it.next().value);
	out.push(noise(1)); out.push(noise(2));
	out.push(it.next().value);
	out.push(noise(3));
	out.push(it.next().value);
	return out.join(",");
})()`, "1,1001,2001,3,3001,5"},
		{"suspendInsideBlock", `
(function () {
	function* gen() {
		let n = 0;
		const get = () => n;
		while (n < 3) { n++; yield get(); }
		{ let b = n * 10; yield 0; yield (() => b)(); b++; yield b; }
	}
	function noise(n) { let x = n; if (n < 0) return () => x; { let y = x + 1; return y; } }
	var out = [];
	for (var v of gen()) { out.push(v); noise(v); }
	return out.join(",");
})()`, "1,2,3,0,30,31"},
		{"closureCreatedBeforeYieldUsedAfterOtherCalls", `
(function () {
	function* g() { let a = 1; const f = () => a; yield f; a = 7; yield f(); }
	var it = g();
	var f = it.next().value;
	function churn(k) { let z = k; if (k < 0) return () => z; return z + 1; }
	for (var i = 0; i < 10; i++) churn(i);
	var second = it.next().value;
	return [f(), second].join(",");
})()`, "7,7"},
	})
}

func TestClosureSingleAllocAsync(t *testing.T) {
	r := jswani.New()
	_, err := r.RunString(`
var log = [];
async function af(tag) {
	let v = 1;
	await null;
	const f = () => tag + v;
	v = 2;
	await null;
	log.push(f());
	{ let w = v * 10; await null; log.push(tag + w); }
}
function noise(n) { let x = n; if (n < 0) return () => x; { let y = x + 1; return y; } }
af("a"); noise(1); af("b"); noise(2);
`)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	v, err := r.RunString(`log.join(",")`)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got, want := v.String(), "a2,b2,a20,b20"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
