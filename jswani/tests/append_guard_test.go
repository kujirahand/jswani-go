package tests

import (
	"sync"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// Each case runs in its own Runtime, so polluting the prototypes is isolated.

func TestAppendGuardArrayProtoSetter(t *testing.T) {
	runTPKScript(t, `(function () {
		var res = [];
		Object.defineProperty(Array.prototype, "3", {set: function(v){ this.__log = v; }, configurable: true});
		var a = [];
		a[3] = 42;
		res.push(a.__log, a.hasOwnProperty("3"), a.length);
		delete Array.prototype[3];
		var b = [];
		b[3] = 7;
		res.push(b.hasOwnProperty("3"), b.length, b[3]);
		return res.join(",");
	})()`, "42,false,0,true,4,7")
}

func TestAppendGuardObjectProtoSetter(t *testing.T) {
	runTPKScript(t, `(function () {
		Object.defineProperty(Object.prototype, "3", {set: function(v){ this.__log = v; }, configurable: true});
		var a = [];
		a[3] = 42;
		var o = {};
		o[3] = 5;
		var res = [a.__log, a.hasOwnProperty("3"), a.length, o.__log, o.hasOwnProperty("3")];
		delete Object.prototype[3];
		return res.join(",");
	})()`, "42,false,0,5,false")
}

func TestAppendGuardIntermediateProto(t *testing.T) {
	runTPKScript(t, `(function () {
		var mid = {};
		Object.defineProperty(mid, "2", {set: function(v){ this.__log = v; }, configurable: true});
		var a = [];
		Object.setPrototypeOf(a, mid);
		a[2] = "x";
		return [a.__log, a.hasOwnProperty("2"), a.length].join(",");
	})()`, "x,false,0")
}

func TestAppendGuardReadOnlyDataProp(t *testing.T) {
	runTPKScript(t, `(function () {
		"use strict";
		Object.defineProperty(Array.prototype, "5", {value: 9, writable: false, configurable: true});
		var a = [];
		var threw = false;
		try { a[5] = 1; } catch (e) { threw = e instanceof TypeError; }
		var res = [threw, a.hasOwnProperty("5"), a.length];
		delete Array.prototype[5];
		return res.join(",");
	})()`, "true,false,0")
}

func TestAppendGuardGetterOnly(t *testing.T) {
	runTPKScript(t, `(function () {
		"use strict";
		Object.defineProperty(Array.prototype, "1", {get: function(){ return "g"; }, configurable: true});
		var a = [];
		var threw = false;
		try { a[1] = 1; } catch (e) { threw = e instanceof TypeError; }
		var res = [threw, a.hasOwnProperty("1"), a[1]];
		delete Array.prototype[1];
		return res.join(",");
	})()`, "true,false,g")
}

func TestAppendGuardHoleReadsProto(t *testing.T) {
	runTPKScript(t, `(function () {
		Array.prototype[1] = "p";
		var r = [0, , 2][1] === "p";
		delete Array.prototype[1];
		return r + "," + ([0, , 2][1] === undefined);
	})()`, "true,true")
}

func TestAppendGuardWarmupThenSetter(t *testing.T) {
	runTPKScript(t, `(function () {
		function fill(n) { var a = []; for (var i = 0; i < n; i++) a[i] = i; return a; }
		for (var w = 0; w < 10; w++) fill(5);
		var calls = 0;
		Object.defineProperty(Array.prototype, "2", {set: function(v){ calls++; }, configurable: true});
		var a = fill(5);
		var res = [calls, a.hasOwnProperty("2")];
		delete Array.prototype[2];
		calls = 0;
		var b = fill(5);
		res.push(calls, b.hasOwnProperty("2"), b.length);
		return res.join(",");
	})()`, "1,false,0,true,5")
}

func TestAppendGuardWarmupThenSetProto(t *testing.T) {
	runTPKScript(t, `(function () {
		function fill(a, n) { for (var i = 0; i < n; i++) a[i] = i; return a; }
		for (var w = 0; w < 10; w++) fill([], 5);
		var p = {};
		var calls = 0;
		Object.defineProperty(p, "1", {set: function(v){ calls++; }, configurable: true});
		var a = [];
		Object.setPrototypeOf(a, p);
		fill(a, 3);
		var b = [];
		b.__proto__ = p;
		fill(b, 3);
		return [calls, a.hasOwnProperty("1"), b.hasOwnProperty("1")].join(",");
	})()`, "2,false,false")
}

func TestAppendGuardProxyProto(t *testing.T) {
	runTPKScript(t, `(function () {
		var log = [];
		var p = new Proxy({}, {set: function(t, k, v, recv) { log.push(k + "=" + v); return true; }});
		var a = [];
		Object.setPrototypeOf(a, p);
		a[0] = "x";
		a[1] = "y";
		return log.join(";") + "|" + a.hasOwnProperty("0") + "," + a.length;
	})()`, "0=x;1=y|false,0")
}

func TestAppendGuardArrayAsProto(t *testing.T) {
	runTPKScript(t, `(function () {
		var proto = [99, 98];
		var a = [];
		Object.setPrototypeOf(a, proto);
		a[0] = 1;
		a[5] = 2;
		return [proto[0], proto[1], proto.length, a.hasOwnProperty("0"), a.hasOwnProperty("5"),
			a[0], a[1], a[5]].join(",");
	})()`, "99,98,2,true,true,1,98,2")
}

func TestAppendGuardFrozenAndNonExtensible(t *testing.T) {
	runTPKScript(t, `(function () {
		"use strict";
		var res = [];
		var f = Object.freeze([1]);
		try { f[1] = 2; res.push("no"); } catch (e) { res.push(e instanceof TypeError); }
		var n = [1];
		Object.preventExtensions(n);
		try { n[1] = 2; res.push("no"); } catch (e) { res.push(e instanceof TypeError); }
		res.push(f.length, n.length);
		var calls = 0;
		Object.defineProperty(Array.prototype, "1", {set: function(v){ calls++; }, configurable: true});
		try { f[1] = 2; } catch (e) { res.push("threw"); }
		try { n[1] = 2; } catch (e) { res.push("threw"); }
		res.push(calls);
		delete Array.prototype[1];
		return res.join(",");
	})()`, "true,true,1,1,2")
}

func TestAppendGuardSparseArray(t *testing.T) {
	runTPKScript(t, `(function () {
		var calls = 0;
		Object.defineProperty(Array.prototype, "100000", {set: function(v){ calls++; }, configurable: true});
		var a = [];
		a[100000] = 1;
		a[100001] = 2;
		var res = [calls, a.hasOwnProperty("100000"), a[100001], a.length];
		delete Array.prototype[100000];
		return res.join(",");
	})()`, "1,false,2,100002")
}

func TestAppendGuardLengthShrink(t *testing.T) {
	runTPKScript(t, `(function () {
		var a = [];
		for (var i = 0; i < 10; i++) a[i] = i;
		a.length = 3;
		a[a.length] = "x";
		a[a.length] = "y";
		return a.join(",") + "|" + a.length;
	})()`, "0,1,2,x,y|5")
}

func TestAppendGuardDictModePrototype(t *testing.T) {
	runTPKScript(t, `(function () {
		var p = {};
		for (var i = 0; i < 200; i++) p["k" + i] = i;
		for (var i = 0; i < 200; i += 3) delete p["k" + i];
		var calls = 0;
		Object.defineProperty(p, "4", {set: function(v){ calls++; }, configurable: true});
		var a = [];
		Object.setPrototypeOf(a, p);
		a[4] = 1;
		return [calls, a.hasOwnProperty("4")].join(",");
	})()`, "1,false")
}

func TestAppendGuardTypedArrayProto(t *testing.T) {
	runTPKScript(t, `(function () {
		var ta = new Uint8Array(4);
		var a = [];
		Object.setPrototypeOf(a, ta);
		var threw = false;
		try { a[0] = 5; a[10] = 6; } catch (e) { threw = true; }
		return [threw, a[0], a.length].join(",");
	})()`, "false,5,1")
}

func TestAppendGuardSharedProgramAcrossRuntimes(t *testing.T) {
	prg, err := jswani.Compile("append-guard-shared", `
		(function () {
			var a = [];
			a[0] = 1;
			return a.hasOwnProperty("0") + "," + (typeof Array.prototype.__polluted);
		})()
	`, false)
	if err != nil {
		t.Fatal(err)
	}
	r1, r2 := jswani.New(), jswani.New()
	// Make r1's Array.prototype intercept index 0.
	if _, err := r1.RunString(`Object.defineProperty(Array.prototype, "0", {set: function(v){}, configurable: true});`); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	res := make([]string, 2)
	for i, r := range []*jswani.Runtime{r1, r2} {
		wg.Add(1)
		go func(i int, r *jswani.Runtime) {
			defer wg.Done()
			v, err := r.RunProgram(prg)
			if err != nil {
				res[i] = "error: " + err.Error()
				return
			}
			res[i] = v.String()
		}(i, r)
	}
	wg.Wait()
	if res[0] != "false,undefined" {
		t.Errorf("r1: got %q, want %q", res[0], "false,undefined")
	}
	if res[1] != "true,undefined" {
		t.Errorf("r2: got %q, want %q", res[1], "true,undefined")
	}
}
