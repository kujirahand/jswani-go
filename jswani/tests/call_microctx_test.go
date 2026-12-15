package tests

import (
	"testing"
)

// Semantics pinned for the micro context path (Issue #147, step S5):
// direct calls to noNumSlots callees skip saving the fused numeric
// state when the caller has no live try frame of its own. Exception
// unwinding, numeric capture and the inherited newTarget must behave
// exactly as on the slim/full context paths.

func TestMicroCtxThrowCaughtByCaller(t *testing.T) {
	// The caller has a live try frame, so the direct call must not use
	// a micro context; the catch must observe restored state and the
	// caller must keep computing correctly afterwards.
	runTPKScript(t, `(function () {
		function boom(x) { throw new Error("e" + x); }
		function id(x) { return x + 1; }
		var out = [];
		for (var i = 0; i < 3; i++) {
			try {
				boom(i);
				out.push("no");
			} catch (e) {
				out.push(e.message);
			}
			out.push(id(i));
		}
		return out.join(",");
	})()`, "e0,1,e1,2,e2,3")
}

func TestMicroCtxThrowThroughFrames(t *testing.T) {
	// The throw crosses a micro-eligible frame (mid has no try) and a
	// plain frame before reaching the catch: unwinding must restore
	// the catching activation exactly.
	runTPKScript(t, `(function () {
		function leaf(x) { if (x > 1) { throw new RangeError("deep"); } return x * 10; }
		function mid(x) { return leaf(x) + 1; }
		function top(x) {
			try { return "v" + mid(x); }
			catch (e) { return "caught:" + e.constructor.name; }
		}
		return [top(1), top(2), top(0)].join(",");
	})()`, "v11,caught:RangeError,v1")
}

func TestMicroCtxNestedTryInsideCallee(t *testing.T) {
	// A micro-eligible callee that itself uses try/catch: calls made
	// from inside its try block take the non-micro path, and its own
	// catch keeps working.
	runTPKScript(t, `(function () {
		function fail(x) { throw new Error("f" + x); }
		function worker(x) {
			var r = 0;
			try { r = fail(x); } catch (e) { r = e.message; }
			return r + ":" + (x * 2);
		}
		return [worker(1), worker(2)].join(",");
	})()`, "f1:2,f2:4")
}

func TestMicroCtxNumericCapture(t *testing.T) {
	// A stashless callee used from numeric expressions: the pending
	// numeric capture armed by the caller for the call must survive
	// the micro context round trip.
	runTPKScript(t, `(function () {
		function id(x) { return x; }
		function sq(x) { return x * x; }
		var s = 0;
		for (var i = 0; i < 100; i++) {
			s += id(i) * 2 + sq(i % 7);
		}
		return "" + s;
	})()`, "11175")
}

func TestMicroCtxNewTargetInherited(t *testing.T) {
	// A plain function called from a constructor observes the
	// inherited newTarget on every context path (the engine's current
	// behaviour, unchanged by the micro path), and undefined when
	// called plainly.
	runTPKScript(t, `(function () {
		function plain() { return new.target ? new.target.name : "undef"; }
		function C() { this.v = plain(); }
		var c = new C();
		return [c.v, plain()].join(",");
	})()`, "C,undef")
}

func TestMicroCtxNestedNewAndClosures(t *testing.T) {
	// Micro-eligible callees that construct objects and create
	// closures: the nested constructor's newTarget handling and the
	// captured bindings must be unaffected.
	runTPKScript(t, `(function () {
		function Point(x) { this.x = x; }
		function make(x) {
			var p = new Point(x * 2);
			return function () { return p.x; };
		}
		var f1 = make(3), f2 = make(10);
		return [f1(), f2(), f1()].join(",");
	})()`, "6,20,6")
}

func TestMicroCtxFinallyAndIterators(t *testing.T) {
	// finally blocks and iterator closing (which calls back into user
	// code) around direct calls.
	runTPKScript(t, `(function () {
		function id(x) { return x; }
		var log = [];
		function body() {
			try {
				return id(5);
			} finally {
				log.push("fin");
			}
		}
		var v = body();
		var sum = 0;
		var iterable = {};
		iterable[Symbol.iterator] = function () {
			var i = 0;
			return {
				next: function () {
					i++;
					return i <= 3 ? { value: id(i), done: false }
						: { value: 0, done: true };
				},
				return: function () { log.push("ret"); return {}; }
			};
		};
		for (var x of iterable) {
			sum += x;
			if (x === 2) { break; }
		}
		return [v, sum, log.join("+")].join(",");
	})()`, "5,3,fin+ret")
}
