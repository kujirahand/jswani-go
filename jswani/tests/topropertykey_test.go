package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// runTPKScript runs src and compares the string form of its completion value with want.
func runTPKScript(t *testing.T, src, want string) {
	t.Helper()
	vm := jswani.New()
	v, err := vm.RunString(src)
	if err != nil {
		t.Fatalf("script failed: %v", err)
	}
	if got := v.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestToPropertyKeySmallIntegers(t *testing.T) {
	runTPKScript(t, `(function () {
		var o = {};
		o[1] = "a";
		o[2] = "b";
		var a = [];
		a[0] = 10;
		a[5] = 50;
		return [o[1], o[2], o["1"], a[0], a[5], a.length].join(",");
	})()`, "a,b,a,10,50,6")
}

func TestToPropertyKeyLargeIntegers(t *testing.T) {
	runTPKScript(t, `(function () {
		var a = [];
		for (var i = 1000; i < 1100; i++) a[i] = i * 2;
		var ok = true;
		for (var i = 1000; i < 1100; i++) if (a[i] !== i * 2) ok = false;
		a[100000] = "big";
		var r = [ok, a[1024], a["1024"], a[100000], a["100000"], a.length];
		a["1024"] = "s";
		r.push(a[1024]);
		a[1024] = "t";
		r.push(a["1024"]);
		var o = {};
		o[5000] = "x";
		r.push(o["5000"], Object.keys(o).join("|"));
		return r.join(",");
	})()`, "true,2048,2048,big,big,100001,s,t,x,5000")
}

func TestToPropertyKeyArrayIndexBoundary(t *testing.T) {
	runTPKScript(t, `(function () {
		var a = [];
		a[4294967294] = "x";
		var l1 = a.length;
		a[4294967295] = "y";
		return [l1, a.length, a[4294967294], a[4294967295], a["4294967295"],
			Object.keys(a).join("|")].join(",");
	})()`, "4294967295,4294967295,x,y,y,4294967294|4294967295")
}

func TestToPropertyKeyFloats(t *testing.T) {
	runTPKScript(t, `(function () {
		var a = [];
		a[1.0] = "one";
		a[1.5] = "frac";
		a[-0] = "zero";
		return [a[1], a["1"], a[1.5], a["1.5"], a[0], a["0"], a.length].join(",");
	})()`, "one,one,frac,frac,zero,zero,2")
}

func TestToPropertyKeySymbols(t *testing.T) {
	runTPKScript(t, `(function () {
		var s1 = Symbol("k"), s2 = Symbol("k");
		var o = {};
		o[s1] = 1;
		o[s2] = 2;
		return [o[s1], o[s2], Object.getOwnPropertySymbols(o).length,
			String(o[Symbol("k")]), Object.keys(o).length].join(",");
	})()`, "1,2,2,undefined,0")
}

func TestToPropertyKeyBigInt(t *testing.T) {
	runTPKScript(t, `(function () {
		var o = {};
		o[10n] = "v";
		var a = [];
		a[10n] = "w";
		return [o["10"], o[10], o[10n], a[10], a["10"], a.length,
			Object.keys(o).join("|")].join(",");
	})()`, "v,v,v,w,w,11,10")
}

func TestToPropertyKeyStrings(t *testing.T) {
	runTPKScript(t, `(function () {
		var o = {};
		o["abc"] = 1;
		o["日本語"] = 2;
		o["é"] = 3;
		o["x" + "日"] = 4;
		o["k".repeat(2000) + "z"] = 5;
		var long = "k".repeat(2000);
		return [o.abc, o["日本語"], o["é"], o["x日"], o[long + "z"],
			Object.keys(o).length].join(",");
	})()`, "1,2,3,4,5,5")
}

func TestToPropertyKeyBoolNullUndefined(t *testing.T) {
	runTPKScript(t, `(function () {
		var o = {};
		o[true] = 1;
		o[null] = 2;
		o[undefined] = 3;
		return [o["true"], o["null"], o["undefined"], o[true], o[null], o[undefined],
			Object.keys(o).join("|")].join(",");
	})()`, "1,2,3,1,2,3,true|null|undefined")
}

func TestToPropertyKeyObjectKeys(t *testing.T) {
	runTPKScript(t, `(function () {
		var log = [];
		var k1 = {
			toString: function () { log.push("ts"); return "kk"; },
			valueOf: function () { log.push("vo"); return "vv"; }
		};
		var o = {};
		o[k1] = 1;
		var k2 = {};
		k2[Symbol.toPrimitive] = function (hint) { log.push("tp:" + hint); return "pp"; };
		o[k2] = 2;
		var k3 = {};
		k3[Symbol.toPrimitive] = function () { return Symbol.for("sy"); };
		o[k3] = 3;
		return [log.join("/"), o.kk, o.pp, o[Symbol.for("sy")], Object.keys(o).join("|")].join(";");
	})()`, "ts/tp:string;1;2;3;kk|pp")
}

func TestToPropertyKeyReflectAndDefine(t *testing.T) {
	runTPKScript(t, `(function () {
		var o = {};
		Reflect.set(o, 1025, "r");
		var a = [];
		Reflect.set(a, 2000, "z");
		Object.defineProperty(o, 2048, { value: "d", enumerable: true });
		var d = Reflect.defineProperty(a, 3000, { value: 1, writable: true, enumerable: true, configurable: true });
		return [Reflect.get(o, 1025), Reflect.get(o, "1025"), Reflect.get(a, 2000),
			o.hasOwnProperty(2048), Object.prototype.hasOwnProperty.call(o, "2048"),
			o.hasOwnProperty(2049), Reflect.has(o, 1025),
			Object.getOwnPropertyDescriptor(o, 2048).value, d, a.length].join(",");
	})()`, "r,r,z,true,true,false,true,d,true,3001")
}

func TestToPropertyKeyComputedKeys(t *testing.T) {
	runTPKScript(t, `(function () {
		var o = { [1025]: "x", [1.5]: "f" };
		class C {
			static [2048]() { return "m"; }
			[4096]() { return "i"; }
			static ["k" + 1]() { return "s"; }
		}
		return [o[1025], o["1025"], o["1.5"], C[2048](), new C()[4096](), C.k1(),
			Object.keys(o).join("|")].join(",");
	})()`, "x,x,f,m,i,s,1025|1.5")
}
