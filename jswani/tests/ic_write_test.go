package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestWriteInlineCache checks the semantics of the write inline
// cache (Issue #33 PR-3). The fast path may only fire for an own
// data property stored as a raw Value; every case warms a write
// site first and then changes the conditions (accessor conversion,
// freeze, prototype setter, redefinition) and checks that writes
// keep behaving exactly as the generic [[Set]] path.
func TestWriteInlineCache(t *testing.T) {
	tests := []struct {
		name, script, want string
	}{
		{"warmWrite", `
function put(o, v) { o.x = v; }
var o = {x: 0};
for (var i = 1; i <= 5; i++) put(o, i);
String(o.x)`, "5"},
		{"warmWriteTwoShapes", `
function put(o, v) { o.x = v; }
var a = {x: 0}, b = {y: 0, x: 0};
for (var i = 0; i < 5; i++) { put(a, 1); put(b, 2); }
put(a, 10); put(b, 20);
String(a.x) + "/" + String(b.x) + "/" + String(b.y)`, "10/20/0"},
		{"warmThenAccessorSetter", `
function put(o, v) { o.x = v; }
var o = {x: 0};
for (var i = 0; i < 5; i++) put(o, i);
var seen = [];
Object.defineProperty(o, "x", {set: function(v) { seen.push(v); }, configurable: true});
put(o, 99);
String(seen.join(",")) + "/" + String(o.x)`, "99/undefined"},
		{"warmThenNonWritableSloppy", `
function put(o, v) { o.x = v; }
var o = {x: 1};
for (var i = 0; i < 5; i++) put(o, 2);
Object.defineProperty(o, "x", {writable: false});
put(o, 3);
String(o.x)`, "2"},
		{"warmThenFreeze", `
function put(o, v) { o.x = v; }
var o = {x: 1, y: 2};
for (var i = 0; i < 5; i++) put(o, 2);
Object.freeze(o);
put(o, 3);
String(o.x) + "/" + String(o.y)`, "2/2"},
		{"protoSetterNotCalledWhenOwnData", `
var calls = [];
var base = {}; Object.defineProperty(base, "x", {set: function(v) { calls.push(v); }, configurable: true});
function P() {} P.prototype = base;
function put(o, v) { o.x = v; }
var o = new P();
Object.defineProperty(o, "x", {value: 0, writable: true, configurable: true, enumerable: true});
for (var i = 1; i <= 5; i++) put(o, i);
String(calls.length) + "/" + String(o.x)`, "0/5"},
		{"protoSetterCalledWhenNoOwn", `
var calls = [];
var base = {}; Object.defineProperty(base, "x", {set: function(v) { calls.push(v); }, configurable: true});
function P() {} P.prototype = base;
function put(o, v) { o.x = v; }
var o = new P();
for (var i = 1; i <= 3; i++) put(o, i);
String(calls.join(",")) + "/" + String(Object.prototype.hasOwnProperty.call(o, "x"))`, "1,2,3/false"},
		{"accessorBackToDataThenWrite", `
function put(o, v) { o.x = v; }
var o = {x: 0};
Object.defineProperty(o, "x", {set: function(v) { this._v = v; }, get: function() { return this._v; }, configurable: true});
put(o, 1);
Object.defineProperty(o, "x", {value: 5, writable: true, configurable: true, enumerable: true});
for (var i = 0; i < 5; i++) put(o, 7);
String(o.x)`, "7"},
		{"superWrite", `
class A { }
class B extends A {
  write(v) { super.x = v; }
  readBoth() { return String(this.x); }
}
var b = new B();
for (var i = 1; i <= 5; i++) b.write(i);
String(b.x) + "/" + String(Object.prototype.hasOwnProperty.call(b, "x")) + "/" + String(A.prototype.x)`, "5/true/undefined"},
		{"newPropViaWarmedSiteOtherObject", `
function put(o, v) { o.x = v; }
var a = {x: 0};
for (var i = 0; i < 5; i++) put(a, 1);
var b = {};
put(b, 42);
var c = {y: 1};
put(c, 43);
String(b.x) + "/" + String(c.x) + "/" + Object.keys(c).join(",")`, "42/43/y,x"},
		{"compoundAssignWarm", `
function bump(o) { o.n += 3; }
var o = {n: 0};
for (var i = 0; i < 5; i++) bump(o);
String(o.n)`, "15"},
		{"protoNonWritableDataBlocks", `
var base = {}; Object.defineProperty(base, "x", {value: 1, writable: false, configurable: true});
function P() {} P.prototype = base;
function put(o, v) { o.x = v; }
var a = {x: 0};
for (var i = 0; i < 5; i++) put(a, 1);
var o = new P();
put(o, 9);
String(o.x) + "/" + String(Object.prototype.hasOwnProperty.call(o, "x"))`, "1/false"},
		{"nonExtensibleNewPropSameSite", `
function put(o, v) { o.x = v; }
var a = {x: 0};
for (var i = 0; i < 5; i++) put(a, 1);
var o = {y: 1};
Object.preventExtensions(o);
put(o, 9);
String(o.x) + "/" + Object.keys(o).join(",")`, "undefined/y"},
		{"dictModeWriteSameSite", `
function put(o, v) { o.x = v; }
var a = {x: 0};
for (var i = 0; i < 5; i++) put(a, 1);
var big = {};
for (var i = 0; i < 80; i++) big["k" + i] = i;
big.x = 0;
put(big, 55);
String(big.x) + "/" + String(a.x)`, "55/1"},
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

// TestWriteInlineCacheStrict checks that a warmed write site still
// throws for a read-only property in strict mode.
func TestWriteInlineCacheStrict(t *testing.T) {
	r := jswani.New()
	_, err := r.RunString(`
"use strict";
function put(o, v) { o.x = v; }
var o = {x: 1};
for (var i = 0; i < 5; i++) put(o, 2);
Object.defineProperty(o, "x", {writable: false});
put(o, 3)`)
	if err == nil {
		t.Fatal("expected a TypeError for a read-only property in strict mode")
	}

	r2 := jswani.New()
	_, err = r2.RunString(`
"use strict";
function put(o, v) { o.x = v; }
var a = {x: 1};
for (var i = 0; i < 5; i++) put(a, 2);
var o = {};
Object.defineProperty(o, "x", {get: function() { return 1; }, configurable: true});
put(o, 3)`)
	if err == nil {
		t.Fatal("expected a TypeError for a getter-only property in strict mode")
	}
}
