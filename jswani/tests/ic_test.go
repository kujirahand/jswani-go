package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestInlineCache checks the semantics of the read inline cache
// (Issue #33 PR-2). Every case first warms a call site with repeated
// reads so the cache is populated, then mutates the object or feeds a
// different receiver through the same site and checks that reads stay
// correct. A cache that stored values instead of slots, or that
// ignored accessors, would fail several of these.
func TestInlineCache(t *testing.T) {
	tests := []struct {
		name, script, want string
	}{
		{"warmThenAssign", `
function read(o) { return o.x; }
var o = {x: 1};
var s = 0; for (var i = 0; i < 5; i++) s += read(o);
o.x = 10;
String(s) + "/" + String(read(o))`, "5/10"},
		{"twoObjectsSameShape", `
function read(o) { return o.x + o.y; }
var a = {x: 1, y: 2}, b = {x: 10, y: 20};
var s = 0; for (var i = 0; i < 5; i++) s += read(a);
String(s) + "/" + String(read(b)) + "/" + String(read(a))`, "15/30/3"},
		{"warmThenDeleteProtoVisible", `
function P() {} P.prototype.x = 42;
function read(o) { return o.x; }
var o = new P(); o.x = 1;
for (var i = 0; i < 5; i++) read(o);
delete o.x;
String(read(o))`, "42"},
		{"warmThenAccessor", `
function read(o) { return o.x; }
var o = {x: 1};
for (var i = 0; i < 5; i++) read(o);
var calls = 0, self = null;
Object.defineProperty(o, "x", {get: function() { calls++; self = this; return 7; }, configurable: true});
var a = read(o), b = read(o);
String(a + b) + "/" + String(calls) + "/" + String(self === o)`, "14/2/true"},
		{"warmThenShapeChange", `
function read(o) { return o.x; }
var o = {x: 1};
for (var i = 0; i < 5; i++) read(o);
o.y = 2;
var p = {x: 100, y: 200, z: 300};
String(read(o)) + "/" + String(read(p)) + "/" + String(read(o))`, "1/100/1"},
		{"missingPropAfterWarm", `
function read(o) { return o.x; }
var a = {x: 5}, b = {y: 9};
for (var i = 0; i < 5; i++) read(a);
String(read(b)) + "/" + String(read(a))`, "undefined/5"},
		{"megamorphicSite", `
function read(o) { return o.v; }
var objs = [];
for (var i = 0; i < 12; i++) {
  var o = {};
  for (var j = 0; j < i; j++) o["p" + j] = j;
  o.v = i * 3;
  objs.push(o);
}
var s = 0;
for (var r = 0; r < 3; r++) for (var k = 0; k < objs.length; k++) s += read(objs[k]);
String(s)`, "594"},
		{"methodSiteReplace", `
function call(o) { return o.m(); }
var o = {n: 1, m: function() { return "A" + this.n; }};
var out = [];
for (var i = 0; i < 5; i++) out.push(call(o));
o.m = function() { return "B" + this.n; };
out.push(call(o));
out.join(",")`, "A1,A1,A1,A1,A1,B1"},
		{"methodSiteProtoNotCached", `
function P() {} P.prototype.m = function() { return "proto"; };
function call(o) { return o.m(); }
var o = new P();
var out = [];
for (var i = 0; i < 5; i++) out.push(call(o));
o.m = function() { return "own"; };
out.push(call(o));
delete o.m;
out.push(call(o));
out.join(",")`, "proto,proto,proto,proto,proto,own,proto"},
		{"arrayReceiverSameSite", `
function read(o) { return o.x; }
var o = {x: 3};
for (var i = 0; i < 5; i++) read(o);
var arr = [1, 2]; arr.x = 9;
String(read(arr)) + "/" + String(read(o))`, "9/3"},
		{"primitiveReceiverSameSite", `
function read(o) { return o.tag; }
var o = {tag: "obj"};
for (var i = 0; i < 5; i++) read(o);
String.prototype.tag = "str";
var r = read("hello");
delete String.prototype.tag;
String(r) + "/" + String(read(o))`, "str/obj"},
		{"nonWritableWarm", `
function read(o) { return o.x; }
var o = {};
Object.defineProperty(o, "x", {value: 4, writable: false, configurable: true});
var s = 0; for (var i = 0; i < 5; i++) s += read(o);
Object.defineProperty(o, "x", {value: 8});
String(s) + "/" + String(read(o))`, "20/8"},
		{"dictModeReceiverSameSite", `
function read(o) { return o.a; }
var o = {a: 1};
for (var i = 0; i < 5; i++) read(o);
var big = {};
for (var i = 0; i < 80; i++) big["k" + i] = i;
big.a = 77;
String(read(big)) + "/" + String(read(o))`, "77/1"},
		{"warmThenDemoteByMiddleDelete", `
function read(o) { return o.b; }
var o = {a: 1, b: 2, c: 3};
for (var i = 0; i < 5; i++) read(o);
delete o.a;
var r1 = read(o);
o.b = 20;
String(r1) + "/" + String(read(o)) + "/" + Object.keys(o).join(",")`, "2/20/b,c"},
		{"nestedWarm", `
function sum(o) { return o.nested.a + o.nested.b; }
var o = {nested: {a: 1, b: 2}};
var s = 0; for (var i = 0; i < 5; i++) s += sum(o);
o.nested = {a: 10, b: 20};
String(s) + "/" + String(sum(o))`, "15/30"},
		{"superReadNotConfused", `
class A { }
A.prototype.x = "protoA";
class B extends A {
  readSuper() { return super.x; }
  readOwn() { return this.x; }
}
var b = new B();
b.x = "ownB";
var out = [];
for (var i = 0; i < 5; i++) out.push(b.readSuper() + "/" + b.readOwn());
A.prototype.x = "protoA2";
out.push(b.readSuper());
out.join(",")`, "protoA/ownB,protoA/ownB,protoA/ownB,protoA/ownB,protoA/ownB,protoA2"},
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

// TestInlineCacheSharedProgram runs one compiled Program from two
// Runtimes concurrently; the per-instruction caches are shared and
// only accessed atomically, so results must stay correct (run with
// -race to also check for data races).
func TestInlineCacheSharedProgram(t *testing.T) {
	prg, err := jswani.Compile("ic-shared", `
function read(o) { return o.x + o.y; }
var a = {x: 1, y: 2}, b = {x: 10, y: 20};
var s = 0;
for (var i = 0; i < 200; i++) { s += read(a); s += read(b); }
s`, false)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	errs := make(chan error, 2)
	for g := 0; g < 2; g++ {
		go func() {
			r := jswani.New()
			v, err := r.RunProgram(prg)
			if err != nil {
				errs <- err
				return
			}
			if got := v.String(); got != "6600" {
				errs <- &testError{msg: "got " + got + ", want 6600"}
				return
			}
			errs <- nil
		}()
	}
	for g := 0; g < 2; g++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}

type testError struct{ msg string }

func (e *testError) Error() string { return e.msg }

// TestInlineCacheSuspension checks that a shape change while a
// generator is suspended does not corrupt reads through a warmed
// site after resumption.
func TestInlineCacheSuspension(t *testing.T) {
	r := jswani.New()
	v, err := r.RunString(`
function read(o) { return o.x; }
var o = {x: 1};
for (var i = 0; i < 5; i++) read(o);
function* g() {
  var a = read(o);
  yield 0;
  var b = read(o);
  return a + "/" + b;
}
var it = g();
it.next();
o.x = 2; o.y = 3;
String(it.next().value)`)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := v.String(); got != "1/2" {
		t.Errorf("got %q, want %q", got, "1/2")
	}
}
