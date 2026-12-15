package tests

import (
	"testing"
)

// Tests for the Issue #147 closure fast paths: the direct shape
// transition used to install "length"/"name" on fresh function objects,
// and the direct enter for stashing functions (callDirect / _newCall
// running enterFunc inline). The scripts pin the observable semantics
// both paths must preserve.

func TestFuncInitLengthNameDescriptors(t *testing.T) {
	runTPKScript(t, `(function () {
		function foo(a, b) {}
		var d1 = Object.getOwnPropertyDescriptor(foo, "length");
		var d2 = Object.getOwnPropertyDescriptor(foo, "name");
		return [d1.value, d1.writable, d1.enumerable, d1.configurable,
			d2.value, d2.writable, d2.enumerable, d2.configurable].join(",");
	})()`, "2,false,false,true,foo,false,false,true")
}

func TestFuncInitOwnNamesOrderAndGrowth(t *testing.T) {
	// The direct shape has exactly [length, name]. The not yet
	// materialised "prototype" is reported first (the pre-existing
	// stringKeys behaviour, unchanged by the fast init); once the
	// prototype is materialised it takes its slot position after
	// length and name, and later additions follow in order.
	runTPKScript(t, `(function () {
		function foo(a) {}
		var before = Object.getOwnPropertyNames(foo).join(",");
		foo.extra = 1;
		var after = Object.getOwnPropertyNames(foo).join(",");
		return before + "|" + after + "|" + foo.extra;
	})()`, "prototype,length,name|prototype,length,name,extra|1")

	runTPKScript(t, `(function () {
		function foo(a) {}
		var p = foo.prototype;
		foo.extra = 1;
		return Object.getOwnPropertyNames(foo).join(",") + "|" + (p === foo.prototype);
	})()`, "length,name,prototype,extra|true")
}

func TestFuncInitPrototypeLazySemantics(t *testing.T) {
	runTPKScript(t, `(function () {
		function foo() {}
		var d = Object.getOwnPropertyDescriptor(foo, "prototype");
		var res = [typeof d.value, d.writable, d.enumerable, d.configurable,
			foo.prototype.constructor === foo, foo.hasOwnProperty("prototype")];
		foo.prototype = {marker: 7};
		res.push(foo.prototype.marker);
		return res.join(",");
	})()`, "object,true,false,false,true,true,7")
}

func TestFuncInitArrowAndMethodHaveNoPrototype(t *testing.T) {
	runTPKScript(t, `(function () {
		var arrow = (x) => x;
		var o = { m(a) { return a; } };
		return [arrow.hasOwnProperty("prototype"), arrow.length, arrow.name,
			o.m.hasOwnProperty("prototype"), o.m.name, o.m.length].join(",");
	})()`, "false,1,arrow,false,m,1")
}

func TestFuncInitRedefineLengthName(t *testing.T) {
	runTPKScript(t, `(function () {
		function foo(a) {}
		Object.defineProperty(foo, "length", {value: 9});
		Object.defineProperty(foo, "name", {value: "bar"});
		var res = [foo.length, foo.name];
		foo.length = 3;
		foo.name = "baz";
		res.push(foo.length, foo.name);
		return res.join(",");
	})()`, "9,bar,9,bar")
}

func TestStashDirectEnterCounterFactory(t *testing.T) {
	// makeCounter's activation creates a stash (val is captured), so
	// calls to it take the direct-enter path for enterFunc programs.
	runTPKScript(t, `(function () {
		function makeCounter(start, step) {
			let val = start;
			return function (delta) {
				val = val + step + delta;
				return val;
			};
		}
		var a = makeCounter(10, 2);
		var b = makeCounter(100, 5);
		return [a(1), a(2), b(3), a(0)].join(",");
	})()`, "13,17,108,19")
}

func TestStashDirectEnterArgCounts(t *testing.T) {
	// Missing and extra arguments on a stashing callee.
	runTPKScript(t, `(function () {
		function make(a, b) {
			let c = a;
			return function () { return c + ":" + b; };
		}
		var f1 = make(1);
		var f2 = make(2, "x", "ignored");
		return f1() + "|" + f2();
	})()`, "1:undefined|2:x")
}

func TestStashDirectEnterArgumentsObject(t *testing.T) {
	runTPKScript(t, `(function () {
		function make(a) {
			let n = arguments.length;
			let sum = a;
			return function () { return n + ":" + sum; };
		}
		return make(5)() + "|" + make(5, 6, 7)();
	})()`, "1:5|3:5")
}

func TestStashDirectEnterEval(t *testing.T) {
	// Dynamic scope (direct eval) forces the extensible enterFunc
	// variant; the direct path must observe the same mutation.
	runTPKScript(t, `(function () {
		function make() {
			var x = 1;
			eval("x = 41");
			return function () { return x + 1; };
		}
		return "" + make()();
	})()`, "42")
}

func TestStashDirectEnterRecursion(t *testing.T) {
	runTPKScript(t, `(function () {
		function outer(n) {
			let acc = 0;
			function rec(k) {
				if (k <= 0) { return acc; }
				acc += k;
				return rec(k - 1);
			}
			return rec(n);
		}
		return "" + outer(10);
	})()`, "55")
}

func TestStashDirectEnterNewCall(t *testing.T) {
	// _newCall with a stashing constructor: the direct enter must run
	// and the instance must use the (lazily created) prototype.
	runTPKScript(t, `(function () {
		function C(a) {
			let x = a * 2;
			this.get = function () { return x; };
		}
		C.prototype.tag = "P";
		var inst = new C(21);
		return [inst.get(), inst.tag, inst instanceof C,
			C.prototype.constructor === C].join(",");
	})()`, "42,P,true,true")
}

func TestFuncInitDeleteLengthName(t *testing.T) {
	// length/name are configurable: deleting them after the direct
	// shape init must behave exactly as after a generic _put (the
	// Function.prototype defaults, length 0 and name "", show through
	// once the own properties are gone), and an accessor can be
	// installed under the same name afterwards.
	runTPKScript(t, `(function () {
		function foo(a) {}
		var res = [delete foo.length, delete foo.name, foo.length, foo.name];
		Object.defineProperty(foo, "name", {get: function () { return "G"; }});
		res.push(foo.name);
		return res.join(",");
	})()`, "true,true,0,,G")
}

func TestStashDirectEnterNewTarget(t *testing.T) {
	// new.target must be visible inside a stashing constructor that
	// was entered through the _newCall direct path.
	runTPKScript(t, `(function () {
		function C(a) {
			let x = a * 3;
			this.get = function () { return x; };
			this.ntIsC = (new.target === C);
			this.ntName = new.target ? new.target.name : "none";
		}
		var inst = new C(5);
		return [inst.get(), inst.ntIsC, inst.ntName].join(",");
	})()`, "15,true,C")
}

func TestStashDirectEnterNewCallThrowRecovery(t *testing.T) {
	// A stashing constructor entered directly by _newCall throws:
	// the caller's try/catch must observe the exception and the VM
	// state (sb/sp/stash) must be fully restored, so later direct
	// enters, plain and via new, behave normally.
	runTPKScript(t, `(function () {
		function C(a) {
			let x = a;
			this.get = function () { return x; };
			if (a < 0) { throw new Error("neg"); }
		}
		var out = [];
		try {
			new C(-1);
			out.push("no-throw");
		} catch (e) {
			out.push("caught:" + e.message);
		}
		var ok = new C(9);
		out.push(ok.get());
		function make(v) {
			let y = v;
			return function () { return y; };
		}
		out.push(make(4)());
		return out.join(",");
	})()`, "caught:neg,9,4")
}

func TestClosurePerIterationBindings(t *testing.T) {
	runTPKScript(t, `(function () {
		var fns = [];
		for (let i = 0; i < 3; i++) {
			fns.push(function () { return i; });
		}
		var res = fns.map(function (f) { return f(); });
		var gns = [];
		for (var j = 0; j < 3; j++) {
			gns.push(function () { return j; });
		}
		res.push(gns[0](), gns[2]());
		return res.join(",");
	})()`, "0,1,2,3,3")
}

func TestStashDirectEnterDefaultsAndRest(t *testing.T) {
	runTPKScript(t, `(function () {
		function make(a, b = a * 2, ...rest) {
			let c = b + rest.length;
			return function () { return c; };
		}
		return [make(3)(), make(3, 10, 1, 2)()].join(",");
	})()`, "6,12")
}
