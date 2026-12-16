package tests

import (
	"testing"
)

// Semantics pinned for the _newCall micro context path (Issue #166):
// constructions of noNumSlots plain constructors may enter through
// pushCtxMicro under the same conditions as a direct call. Exception
// unwinding across the construction frame, the constructor
// return-value rule, new.target and the prototype resolution must
// behave exactly as on the slim/full context paths.

func TestNewMicroCtxBasicAndReturnRule(t *testing.T) {
	// A constructor returning a primitive yields the created instance;
	// one returning an object yields that object.
	runTPKScript(t, `(function () {
		function A(x) { this.x = x; }
		function B(x) { this.x = x; return {x: x + 100}; }
		function C(x) { this.x = x; return 42; }
		var a = new A(1), b = new B(2), c = new C(3);
		return [a.x, b.x, c.x, a instanceof A, b instanceof B, c instanceof C].join(",");
	})()`, "1,102,3,true,false,true")
}

func TestNewMicroCtxCallerNumericState(t *testing.T) {
	// The caller accumulates in a numeric loop around constructions:
	// the fused numeric state must be intact after every new.
	runTPKScript(t, `(function () {
		function Node(l, r) { this.l = l; this.r = r; }
		var s = 0;
		for (var i = 0; i < 50; i++) {
			var n = new Node(i, i * 2);
			s += n.l + n.r + i * 3;
		}
		return "" + s;
	})()`, "7350")
}

func TestNewMicroCtxCtorOwnTryCatch(t *testing.T) {
	// A micro-eligible constructor that catches its own throw: the
	// catch runs inside the construction frame and the instance is
	// completed normally.
	runTPKScript(t, `(function () {
		function W(x) {
			this.x = x;
			try { throw new Error("inner" + x); }
			catch (e) { this.msg = e.message; }
			this.y = x * 2;
		}
		var w = new W(7);
		return [w.x, w.msg, w.y].join(",");
	})()`, "7,inner7,14")
}

func TestNewMicroCtxCtorThrowsToCallerCatch(t *testing.T) {
	// The caller has a live try frame, so the construction must not
	// take the micro path; the catch observes the error and the
	// caller's numeric state is restored.
	runTPKScript(t, `(function () {
		function Boom(x) { this.x = x; throw new RangeError("bad" + x); }
		var out = [];
		var s = 0;
		for (var i = 0; i < 3; i++) {
			try {
				var b = new Boom(i);
				out.push("no");
			} catch (e) {
				out.push(e.message);
			}
			s += i * 10;
		}
		return out.join(",") + "|" + s;
	})()`, "bad0,bad1,bad2|30")
}

func TestNewMicroCtxThrowThroughConstruction(t *testing.T) {
	// A throw from a helper called by the constructor crosses the
	// construction frame and is caught outside; state afterwards is
	// exact. The construction goes through mid, which has no try
	// frame of its own, so the construction frame itself is entered
	// through the micro path (under top's try alone it would be
	// refused, as the path-selection test pins).
	runTPKScript(t, `(function () {
		function fail(x) { throw new Error("f" + x); }
		function M(x) { this.a = x; this.b = fail(x); }
		function mid(x) { return new M(x); }
		function top(x) {
			try { mid(x); return "no"; }
			catch (e) { return e.message; }
		}
		var s = 0;
		for (var i = 0; i < 10; i++) { s += i; }
		return [top(1), top(2), s].join(",");
	})()`, "f1,f2,45")
}

func TestNewMicroCtxNestedConstruction(t *testing.T) {
	// Constructors constructing other objects, recursively.
	runTPKScript(t, `(function () {
		function Leaf(v) { this.v = v; }
		function Tree(d) {
			if (d > 0) {
				this.l = new Tree(d - 1);
				this.r = new Tree(d - 1);
				this.v = 0;
			} else {
				this.l = null;
				this.r = null;
				this.v = 1;
			}
		}
		function count(t) {
			if (t.l === null) { return t.v; }
			return count(t.l) + count(t.r);
		}
		return "" + count(new Tree(4));
	})()`, "16")
}

func TestNewMicroCtxNewTarget(t *testing.T) {
	// new.target inside the constructor is the constructor itself,
	// also when the construction is subclassed through Reflect.
	runTPKScript(t, `(function () {
		function T() { this.nt = new.target === T; }
		function Sub() {}
		Object.setPrototypeOf(Sub, T);
		var a = new T();
		var b = Reflect.construct(T, [], Sub);
		// An outer constructor's new.target must still be its own
		// after a nested construction completes.
		function Inner() { this.nt = new.target === Inner; }
		function Outer() {
			var i = new Inner();
			this.ok = i.nt && (new.target === Outer);
		}
		var o = new Outer();
		return [a.nt, b instanceof Sub, b instanceof T, o.ok].join(",");
	})()`, "true,true,false,true")
}

func TestNewMicroCtxDefaultParamsCtor(t *testing.T) {
	// A constructor with default parameters (some closing over the
	// parameters) enters through the plain enter instruction rather
	// than a directEnter fast path; construction results are exact.
	runTPKScript(t, `(function () {
		function F1(a = 1, b = () => a, c = b() + 10) { this.a = a; this.c = c; }
		var x = new F1(5);
		var y = new F1();
		return [x.a, x.c, y.a, y.c].join(",");
	})()`, "5,15,1,11")
}

func TestNewMicroCtxNumSlotsCtor(t *testing.T) {
	// A constructor that uses numeric slots takes the non-micro
	// paths; its results and the caller's state stay exact, mixed
	// with micro-eligible constructions.
	runTPKScript(t, `(function () {
		function Plain(x) { this.x = x; }
		function Num(x) {
			var acc = 0;
			for (var i = 0; i < x; i++) { acc += i * 1.5; }
			this.acc = acc;
		}
		var s = 0;
		for (var i = 0; i < 5; i++) {
			var p = new Plain(i);
			var n = new Num(i + 1);
			s += p.x + n.acc;
		}
		return "" + s;
	})()`, "40")
}

func TestNewMicroCtxPrototypeVariations(t *testing.T) {
	// Prototype resolution is unchanged: reassignment between
	// constructions and non-object prototype values behave as on
	// the generic path. (A plain function's "prototype" is a
	// non-configurable data property, so it cannot be turned into
	// an accessor at all.)
	runTPKScript(t, `(function () {
		function F() {}
		var p1 = {tag: "p1"}, p2 = {tag: "p2"};
		F.prototype = p1;
		var a = new F();
		F.prototype = p2;
		var b = new F();
		F.prototype = 42;
		var c = new F();
		F.prototype = null;
		var d = new F();
		return [a.tag, b.tag, Object.getPrototypeOf(c) === Object.prototype, Object.getPrototypeOf(d) === Object.prototype].join(",");
	})()`, "p1,p2,true,true")
}

func TestNewMicroCtxFinallyAndRecursion(t *testing.T) {
	// finally blocks around constructions and a self-constructing
	// (recursive) constructor keep exact behaviour.
	runTPKScript(t, `(function () {
		function R(n) {
			this.n = n;
			if (n > 0) { this.child = new R(n - 1); }
		}
		var seq = [];
		try {
			var r = new R(3);
			seq.push(r.child.child.n);
		} finally {
			seq.push("fin");
		}
		return seq.join(",");
	})()`, "1,fin")
}
