package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestShapeStorage checks the semantics of the shape/slot property
// storage introduced for Issue #33 PR-1: objects start in shape mode
// (shared name layout + slot array) and demote to dictionary mode on
// mid-list deletes, integer-like keys, more than 64 properties and a
// few other shapes of use. None of that may be observable from JS.
func TestShapeStorage(t *testing.T) {
	tests := []struct {
		name, script, want string
	}{
		{"sameShapeIndependent", `
function mk(x, y) { return {a: x, b: y}; }
var o1 = mk(1, 2), o2 = mk(3, 4);
o1.a = 10;
String(o1.a + "," + o1.b + "," + o2.a + "," + o2.b)`, "10,2,3,4"},
		{"keysOrder", `
var o = {}; o.z = 1; o.a = 2; o.m = 3;
Object.keys(o).join(",")`, "z,a,m"},
		{"deleteLast", `
var o = {a: 1, b: 2, c: 3};
delete o.c;
Object.keys(o).join(",") + "/" + String(o.c)`, "a,b/undefined"},
		{"deleteLastThenReadd", `
var o = {a: 1, b: 2};
delete o.b; o.b = 5; o.c = 6;
Object.keys(o).join(",") + "/" + String(o.b)`, "a,b,c/5"},
		{"deleteMiddle", `
var o = {a: 1, b: 2, c: 3, d: 4};
delete o.b;
Object.keys(o).join(",") + "/" + String(o.b) + "/" + String(o.c + o.d)`, "a,c,d/undefined/7"},
		{"deleteMiddleThenReadd", `
var o = {a: 1, b: 2, c: 3};
delete o.a; o.a = 9;
Object.keys(o).join(",") + "/" + String(o.a)`, "b,c,a/9"},
		{"deleteExposesPrototype", `
function P() {} P.prototype.x = 42;
var o = new P(); o.x = 1;
delete o.x;
String(o.x)`, "42"},
		{"integerKeysOrder", `
var o = {}; o.b = 1; o["2"] = 2; o.a = 3; o["10"] = 4; o["1"] = 5;
Object.keys(o).join(",")`, "1,2,10,b,a"},
		{"integerKeyReadWrite", `
var o = {}; o["3"] = 30; o.x = 1; o["3"] = 31;
String(o["3"]) + "/" + Object.keys(o).join(",")`, "31/3,x"},
		{"manyProps", `
var o = {};
for (var i = 0; i < 100; i++) o["k" + i] = i;
var s = 0; for (var i = 0; i < 100; i++) s += o["k" + i];
String(s) + "/" + String(Object.keys(o).length) + "/" + String(o.k64)`, "4950/100/64"},
		{"manyPropsOrder", `
var o = {};
for (var i = 0; i < 70; i++) o["p" + i] = i;
Object.keys(o).slice(0, 3).join(",") + ".." + Object.keys(o)[69]`, "p0,p1,p2..p69"},
		{"accessorConversion", `
var o = {x: 1};
var calls = 0;
Object.defineProperty(o, "x", {get: function() { calls++; return 7; }});
var a = o.x, b = o.x;
String(a + b) + "/" + String(calls)`, "14/2"},
		{"accessorBackToData", `
var o = {};
Object.defineProperty(o, "x", {get: function() { return 1; }, configurable: true});
Object.defineProperty(o, "x", {value: 5, writable: true, configurable: true});
o.x = 6;
String(o.x)`, "6"},
		{"nonWritable", `
var o = {};
Object.defineProperty(o, "x", {value: 3, writable: false, configurable: true});
o.x = 9;
String(o.x) + "/" + String(Object.getOwnPropertyDescriptor(o, "x").writable)`, "3/false"},
		{"freezeInShapeMode", `
var o = {a: 1, b: 2};
Object.freeze(o);
o.a = 9; o.c = 3;
String(o.a) + "/" + String(o.c) + "/" + Object.keys(o).join(",")`, "1/undefined/a,b"},
		{"sealDelete", `
var o = {a: 1, b: 2};
Object.seal(o);
delete o.a;
String(o.a) + "/" + Object.keys(o).join(",")`, "1/a,b"},
		{"forInOrder", `
var o = {x: 1, y: 2, z: 3};
var s = ""; for (var k in o) s += k;
s`, "xyz"},
		{"spreadAndAssign", `
var src = {a: 1, b: 2};
var cp = Object.assign({}, src, {c: 3});
Object.keys(cp).join(",") + "/" + String(cp.a + cp.b + cp.c)`, "a,b,c/6"},
		{"jsonRoundTrip", `
var o = {name: "n", vals: [1, 2], nested: {p: 1, q: 2}};
JSON.stringify(o)`, `{"name":"n","vals":[1,2],"nested":{"p":1,"q":2}}`},
		{"classFields", `
class C { constructor() { this.x = 1; this.y = 2; } sum() { return this.x + this.y; } }
var c = new C(); c.x = 10;
String(c.sum())`, "12"},
		{"protoChainRead", `
var base = {greet: "hi", n: 5};
var o = Object.create(base); o.n = 6;
String(o.greet) + "/" + String(o.n) + "/" + String(base.n)`, "hi/6/5"},
		{"indexMapPath", `
var o = {};
for (var i = 0; i < 12; i++) o["f" + i] = i * 10;
String(o.f0 + o.f5 + o.f11) + "/" + String(o.f7)`, "160/70"},
		{"sharedShapeIndependence", `
function mk() { return {a: 1, b: 2}; }
var o1 = mk(), o2 = mk();
Object.defineProperty(o1, "a", {value: 9, writable: false, configurable: true});
o2.a = 5;
var d = Object.getOwnPropertyDescriptor(o2, "a");
String(o1.a) + "/" + String(o2.a) + "/" + String(d.writable)`, "9/5/true"},
		{"protoSetterReceivesAssign", `
var calls = [];
var base = {}; Object.defineProperty(base, "x", {set: function(v) { calls.push(v); }, configurable: true});
var o = Object.create(base); o.x = 1; delete o.x; o.x = 2;
String(calls.join(",")) + "/" + String(Object.prototype.hasOwnProperty.call(o, "x"))`, "1,2/false"},
	}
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
