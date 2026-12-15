package tests

import (
	"testing"
)

// Semantics pinned for the lazy "length"/"name" representation of
// function objects (Issue #147, step S2): the two properties are served
// from plain fields until they are redefined or deleted, so every
// observable path (descriptors, key order, assignment failure, delete,
// seal/freeze, prototype-chain writes, enumeration) must behave exactly
// as with the eagerly installed properties.

func TestLazyLenNameDescriptorsAllKinds(t *testing.T) {
	runTPKScript(t, `(function () {
		function foo(a, b) {}
		var arrow = (x, y, z) => x;
		async function af(a) {}
		function* gf(a, b, c, d) {}
		var o = { m(a, b) { return a; } };
		class C { constructor(a) {} }
		var bf = foo.bind(null, 1);
		function dl(f) {
			var d = Object.getOwnPropertyDescriptor(f, "length");
			var n = Object.getOwnPropertyDescriptor(f, "name");
			return [d.value, d.writable, d.enumerable, d.configurable,
				n.value, n.writable, n.enumerable, n.configurable].join("/");
		}
		return [dl(foo), dl(arrow), dl(af), dl(gf), dl(o.m), dl(C), dl(bf),
			dl(Math.max), dl(parseInt)].join("|");
	})()`, "2/false/false/true/foo/false/false/true" +
		"|3/false/false/true/arrow/false/false/true" +
		"|1/false/false/true/af/false/false/true" +
		"|4/false/false/true/gf/false/false/true" +
		"|2/false/false/true/m/false/false/true" +
		"|1/false/false/true/C/false/false/true" +
		"|1/false/false/true/bound foo/false/false/true" +
		"|2/false/false/true/max/false/false/true" +
		"|2/false/false/true/parseInt/false/false/true")
}

func TestLazyLenNameOwnNamesOrderAllKinds(t *testing.T) {
	runTPKScript(t, `(function () {
		var arrow = (x) => x;
		async function af() {}
		function* gf() {}
		var o = { m() { return 1; } };
		class C {}
		var bf = arrow.bind(null);
		function names(f) { return Object.getOwnPropertyNames(f).join(","); }
		return [names(arrow), names(af), names(gf), names(o.m), names(C),
			names(bf), names(Math.max),
			Reflect.ownKeys(arrow).join(",")].join("|");
	})()`, "length,name|length,name|length,name,prototype|length,name" +
		"|length,name,prototype|length,name|length,name|length,name")
}

func TestLazyLenNameOrderAfterCustomPropFirst(t *testing.T) {
	// A custom property added before length/name are ever touched must
	// still enumerate after them: they are created first by definition.
	runTPKScript(t, `(function () {
		function foo(a) {}
		foo.extra = 1;
		foo.other = 2;
		var names = Object.getOwnPropertyNames(foo).join(",");
		var keys = Object.keys(foo).join(",");
		var seen = [];
		for (var k in foo) { seen.push(k); }
		return names + "|" + keys + "|" + seen.join(",");
	})()`, "prototype,length,name,extra,other|extra,other|extra,other")
}

func TestLazyLenNameAssignFails(t *testing.T) {
	// length/name are non-writable: sloppy assignment is a no-op,
	// strict assignment throws, and no own property is created on a
	// receiver inheriting from the function.
	runTPKScript(t, `(function () {
		function foo(a, b) {}
		foo.length = 9;
		foo.name = "zz";
		var res = [foo.length, foo.name];
		var o = Object.create(foo);
		o.length = 5;
		o.name = "q";
		res.push(o.hasOwnProperty("length"), o.hasOwnProperty("name"),
			o.length, o.name);
		var threw = "";
		try {
			(function () { "use strict"; foo.length = 1; })();
		} catch (e) { threw = e.constructor.name; }
		res.push(threw);
		return res.join(",");
	})()`, "2,foo,false,false,2,foo,TypeError")
}

func TestLazyLenNameDeleteThenAssignCreatesNormalProp(t *testing.T) {
	// After deletion, a plain assignment still fails: Function.prototype
	// has its own non-writable "length", which blocks [[Set]] exactly as
	// in other engines. Only defineProperty can install a fresh own
	// property under the same name, appended at the end of the key order.
	runTPKScript(t, `(function () {
		function foo(a) {}
		delete foo.length;
		foo.length = 7;
		var res = [foo.length, foo.hasOwnProperty("length")];
		Object.defineProperty(foo, "length",
			{value: 7, writable: true, enumerable: true, configurable: true});
		var d = Object.getOwnPropertyDescriptor(foo, "length");
		res.push(foo.length, d.writable, d.enumerable, d.configurable,
			foo.hasOwnProperty("length"), foo.hasOwnProperty("name"));
		res.push(Object.getOwnPropertyNames(foo).join(","));
		return res.join(",");
	})()`, "0,false,7,true,true,true,true,true,prototype,name,length")
}

func TestLazyLenNameSealFreeze(t *testing.T) {
	runTPKScript(t, `(function () {
		function foo(a) {}
		Object.seal(foo);
		var d = Object.getOwnPropertyDescriptor(foo, "length");
		var res = [d.configurable, Object.isSealed(foo), delete foo.length,
			foo.length];
		function bar(a) {}
		Object.freeze(bar);
		var threw = "";
		try {
			Object.defineProperty(bar, "length", {value: 5});
		} catch (e) { threw = e.constructor.name; }
		Object.defineProperty(bar, "length", {value: 1});
		res.push(Object.isFrozen(bar), threw, bar.length);
		return res.join(",");
	})()`, "false,true,false,1,true,TypeError,1")
}

func TestLazyLenNameDescriptorsObject(t *testing.T) {
	runTPKScript(t, `(function () {
		function foo(a, b) {}
		foo.extra = "e";
		var ds = Object.getOwnPropertyDescriptors(foo);
		var keys = Object.keys(ds).join(",");
		var dl = ds.length, dn = ds.name;
		var assign = Object.assign({}, foo);
		var spread = { ...foo };
		return [keys, dl.value, dl.configurable, dn.value,
			Object.keys(assign).join(","), Object.keys(spread).join(","),
			assign.extra, spread.extra].join("|");
	})()`, "length,name,extra,prototype|2|true|foo|extra|extra|e|e")
}

func TestLazyLenNameBoundInfinityLength(t *testing.T) {
	runTPKScript(t, `(function () {
		function foo(a) {}
		Object.defineProperty(foo, "length", {value: Infinity});
		var bf = foo.bind(null);
		var d = Object.getOwnPropertyDescriptor(bf, "length");
		return [bf.length === Infinity, d.writable, d.configurable,
			bf.name].join(",");
	})()`, "true,false,true,bound foo")
}

func TestLazyLenNameDefineAccessorThenDelete(t *testing.T) {
	runTPKScript(t, `(function () {
		function foo(a) {}
		Object.defineProperty(foo, "name", {
			get: function () { return "G"; },
			configurable: true
		});
		var res = [foo.name, foo.hasOwnProperty("name")];
		res.push(delete foo.name, foo.hasOwnProperty("name"), foo.name);
		res.push(delete foo.name);
		return res.join(",");
	})()`, "G,true,true,false,,true")
}

func TestLazyLenNameDefineConfigurableFalse(t *testing.T) {
	runTPKScript(t, `(function () {
		function foo(a) {}
		Object.defineProperty(foo, "length", {configurable: false});
		var res = [delete foo.length, foo.length];
		var threw = "";
		try {
			Object.defineProperty(foo, "length", {value: 3});
		} catch (e) { threw = e.constructor.name; }
		res.push(threw, Object.getOwnPropertyNames(foo).join(","));
		return res.join(",");
	})()`, "false,1,TypeError,prototype,length,name")
}

func TestLazyLenNameClassAndGeneratorPrototype(t *testing.T) {
	// Classes and generators install a real "prototype" at creation;
	// length/name ordering and descriptors must be unaffected.
	runTPKScript(t, `(function () {
		class C { constructor(a, b) {} }
		function* gf(a) {}
		var res = [Object.getOwnPropertyNames(C).join(","),
			Object.getOwnPropertyNames(gf).join(","),
			C.length, C.name, gf.length, gf.name,
			typeof C.prototype, typeof gf.prototype];
		return res.join("|");
	})()`, "length,name,prototype|length,name,prototype|2|C|1|gf|object|object")
}

func TestLazyLenNameOrderWithIndexKeys(t *testing.T) {
	// Array-index keys sort before all string keys in
	// [[OwnPropertyKeys]], including the (virtual) length and name,
	// which are only the first *string* properties of the class
	// constructor. Regression test for the Test262 failure in
	// computed-property-names/class/static/method-number-order.js.
	runTPKScript(t, `(function () {
		class C {
			static a() { return 'A'; }
			static [1]() { return 'B'; }
			static c() { return 'C'; }
			static [2]() { return 'D'; }
		}
		return Object.getOwnPropertyNames(C).join(",");
	})()`, "1,2,length,name,prototype,a,c")
}
