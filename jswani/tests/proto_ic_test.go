package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestProtoInlineCache checks the semantics of the read inline cache for
// properties found on the prototype chain (Issue #42). Every case first warms
// a read site with repeated reads so the cache is populated, then mutates the
// chain or feeds a different receiver through the same site and reads again.
// Which depth gets registered is checked by the internal test
// (proto_ic_internal_test.go); this file only checks results.
func TestProtoInlineCache(t *testing.T) {
	const warm = `for (var w = 0; w < 6; w++) read(o);`
	tests := []struct {
		name, script, want string
	}{
		// 1. depth 1 and 2
		{"depth1Function", `
function read(o) { return o.x; }
function P() {} P.prototype.x = 11;
var o = new P();
` + warm + `
String(read(o))`, "11"},
		{"depth2Class", `
function read(o) { return o.x; }
class A {} A.prototype.x = 22;
class B extends A {}
var o = new B();
` + warm + `
String(read(o))`, "22"},
		{"depth2ObjectCreate", `
function read(o) { return o.x; }
var p1 = {x: 33}, p2 = Object.create(p1), o = Object.create(p2);
` + warm + `
String(read(o))`, "33"},
		{"depth2WithOwnProps", `
function read(o) { return o.x; }
var p1 = {x: 44, a: 1}, p2 = Object.create(p1); p2.b = 2;
var o = Object.create(p2); o.c = 3;
` + warm + `
String(read(o)) + "/" + String(o.c)`, "44/3"},

		// 1b. an empty-shape middle link that later drops to dictionary mode
		// and gains the name must shadow the holder (kills the mutant that
		// drops the values != nil check on chain links in load).
		{"emptyLinkTurnsDictAndShadows", `
function read(o) { return o.x; }
var holder = {x: 55};
var mid = Object.create(holder);
var o = Object.create(mid);
` + warm + `
for (var i = 0; i < 80; i++) mid["k" + i] = i;
mid.x = 66;
String(read(o))`, "66"},

		// 2. depth 5 is not cached but still correct
		{"depth5Correct", `
function read(o) { return o.x; }
var p0 = {x: 1}, p1 = Object.create(p0), p2 = Object.create(p1), p3 = Object.create(p2), p4 = Object.create(p3);
var o = Object.create(p4);
` + warm + `
var a = read(o); p0.x = 2;
String(a) + "/" + String(read(o))`, "1/2"},

		// 3. holder value replaced
		{"holderAssign", `
function read(o) { return o.x; }
function P() {} P.prototype.x = 1;
var o = new P();
` + warm + `
P.prototype.x = 2;
String(read(o))`, "2"},
		{"holderDefineValue", `
function read(o) { return o.x; }
var p = {x: 1}, o = Object.create(p);
` + warm + `
Object.defineProperty(p, "x", {value: 3});
var a = read(o);
Object.defineProperty(p, "x", {value: 4, writable: false});
String(a) + "/" + String(read(o))`, "3/4"},

		// 4. accessor conversion
		{"holderBecomesGetter", `
function read(o) { return o.x; }
function P() {} P.prototype.x = 1;
var o = new P();
` + warm + `
var calls = 0, seen = [];
Object.defineProperty(P.prototype, "x", {get: function() { calls++; seen.push(this); return 5; }, configurable: true});
var a = read(o), b = read(o);
String(a + b) + "/" + String(calls) + "/" + String(seen[0] === o && seen[1] === o)`, "10/2/true"},
		{"getterBackToData", `
function read(o) { return o.x; }
var p = {x: 1}, o = Object.create(p);
` + warm + `
var calls = 0;
Object.defineProperty(p, "x", {get: function() { calls++; return 5; }, configurable: true});
var a = read(o);
Object.defineProperty(p, "x", {value: 9, writable: true, configurable: true});
var b = read(o), c = read(o);
String(a) + "/" + String(b) + "/" + String(c) + "/" + String(calls)`, "5/9/9/1"},
		{"getterThisIsReceiver", `
function read(o) { return o.x; }
var p = {get x() { return this.id; }};
var a = Object.create(p), b = Object.create(p);
a.id = "a"; b.id = "b";
var out = [];
for (var i = 0; i < 4; i++) { out.push(read(a)); out.push(read(b)); }
out.join("")`, "abababab"},

		// 5. deletion
		{"deleteHolderTail", `
function read(o) { return o.x; }
var q = {x: 1}, p = Object.create(q); p.x = 2;
var o = Object.create(p);
` + warm + `
delete p.x;
var a = read(o);
delete q.x;
String(a) + "/" + String(read(o))`, "1/undefined"},
		{"deleteHolderMiddle", `
function read(o) { return o.x; }
var q = {x: 1}, p = Object.create(q); p.a = 0; p.x = 2; p.b = 3;
var o = Object.create(p);
` + warm + `
delete p.x;
var a = read(o);
p.x = 99;
String(a) + "/" + String(read(o)) + "/" + Object.keys(p).join(",")`, "1/99/a,b,x"},
		{"deleteReaddSameValueTail", `
function read(o) { return o.x; }
var p = {x: 1}, o = Object.create(p);
` + warm + `
delete p.x; p.x = 7;
String(read(o))`, "7"},
		{"deleteAllThenUndefined", `
function read(o) { return o.x; }
var p = {x: 1}, o = Object.create(p);
` + warm + `
delete p.x;
String(read(o))`, "undefined"},

		// 6. shadowing
		{"shadowOnReceiver", `
function read(o) { return o.x; }
function P() {} P.prototype.x = "proto";
var o = new P();
` + warm + `
o.x = "own";
var a = read(o);
delete o.x;
String(a) + "/" + String(read(o))`, "own/proto"},
		{"shadowOnMiddle", `
function read(o) { return o.x; }
var p1 = {x: "base"}, p2 = Object.create(p1), o = Object.create(p2);
` + warm + `
p2.x = "mid";
var a = read(o);
delete p2.x;
String(a) + "/" + String(read(o))`, "mid/base"},
		{"shadowOnMiddleWithProps", `
function read(o) { return o.x; }
var p1 = {x: "base"}, p2 = Object.create(p1); p2.k = 1;
var o = Object.create(p2);
` + warm + `
p2.x = "mid";
var a = read(o);
delete p2.x;
String(a) + "/" + String(read(o))`, "mid/base"},

		// 7. setPrototypeOf / __proto__
		{"setProtoDifferentShape", `
function read(o) { return o.x; }
var a1 = {x: 1}, b1 = {y: 0, x: 2}, o = Object.create(a1);
` + warm + `
Object.setPrototypeOf(o, b1);
String(read(o))`, "2"},
		{"setProtoSameShapeOtherValue", `
function read(o) { return o.x; }
var a1 = {x: 1}, b1 = {x: 2}, o = Object.create(a1);
` + warm + `
Object.setPrototypeOf(o, b1);
String(read(o))`, "2"},
		{"setProtoNull", `
function read(o) { return o.x; }
var a1 = {x: 1}, o = Object.create(a1);
` + warm + `
Object.setPrototypeOf(o, null);
String(read(o))`, "undefined"},
		{"middleProtoAssign", `
function read(o) { return o.x; }
var q = {x: 1}, p = Object.create(q), o = Object.create(p);
` + warm + `
var r = {x: 5};
p.__proto__ = r;
var a = read(o);
p.__proto__ = {};
String(a) + "/" + String(read(o))`, "5/undefined"},

		// 8. dictionary mode links
		{"middleToDictByManyProps", `
function read(o) { return o.x; }
var q = {x: 1}, p = Object.create(q), o = Object.create(p);
` + warm + `
for (var i = 0; i < 80; i++) p["k" + i] = i;
var a = read(o);
q.x = 2;
String(a) + "/" + String(read(o))`, "1/2"},
		{"holderToDictByManyProps", `
function read(o) { return o.x; }
var p = {x: 1}, o = Object.create(p);
` + warm + `
for (var i = 0; i < 80; i++) p["k" + i] = i;
var a = read(o);
p.x = 3;
String(a) + "/" + String(read(o))`, "1/3"},
		{"holderToDictByMiddleDelete", `
function read(o) { return o.x; }
var p = {a: 1, x: 2, b: 3}, o = Object.create(p);
` + warm + `
delete p.a;
var r1 = read(o);
p.x = 20;
String(r1) + "/" + String(read(o))`, "2/20"},
		{"receiverToDict", `
function read(o) { return o.x; }
var p = {x: 1}, o = Object.create(p);
` + warm + `
for (var i = 0; i < 80; i++) o["k" + i] = i;
var a = read(o);
o.x = "own";
String(a) + "/" + String(read(o))`, "1/own"},

		// 9. property added later
		{"addedLaterOnProto", `
function read(o) { return o.x; }
function P() {}
var o = new P();
` + warm + `
var a = read(o);
P.prototype.x = 5;
String(a) + "/" + String(read(o))`, "undefined/5"},
		{"addedLaterOnObjectPrototype", `
function read(o) { return o.x; }
var o = {};
` + warm + `
var a = read(o);
Object.prototype.x = 3;
String(a) + "/" + String(read(o))`, "undefined/3"},
		{"addedLaterOnDeeperLink", `
function read(o) { return o.x; }
var p1 = {}, p2 = Object.create(p1), o = Object.create(p2);
` + warm + `
p1.x = 8;
var a = read(o);
p1.x = 9;
String(a) + "/" + String(read(o))`, "8/9"},

		// 10. same shape, different protos
		{"twoReceiversSameProtoShape", `
function read(o) { return o.x; }
var p1 = {x: 1}, p2 = {x: 2};
var a = Object.create(p1), b = Object.create(p2);
var out = [];
for (var i = 0; i < 4; i++) { out.push(read(a)); out.push(read(b)); }
out.join(",")`, "1,2,1,2,1,2,1,2"},
		{"twoReceiversDifferentProtoShape", `
function read(o) { return o.x; }
var p1 = {x: 1}, p2 = {y: 0, x: 2};
var a = Object.create(p1), b = Object.create(p2);
var out = [];
for (var i = 0; i < 4; i++) { out.push(read(a)); out.push(read(b)); }
out.join(",")`, "1,2,1,2,1,2,1,2"},
		{"ownAndInheritedSameSite", `
function read(o) { return o.x; }
var p = {x: "proto"}, a = Object.create(p), b = {x: "own"};
var out = [];
for (var i = 0; i < 3; i++) { out.push(read(a)); out.push(read(b)); }
out.join(",")`, "proto,own,proto,own,proto,own"},
		{"receiversOfDifferentDepth", `
function read(o) { return o.x; }
var p1 = {x: "one"}, p2 = Object.create(p1);
var a = Object.create(p1), b = Object.create(p2);
var out = [];
for (var i = 0; i < 3; i++) { out.push(read(a)); out.push(read(b)); }
out.join(",")`, "one,one,one,one,one,one"},

		// 11. method calls
		{"methodThisBinding", `
function call(o) { return o.get(); }
function P(n) { this.n = n; }
P.prototype.get = function() { return this.n; };
var a = new P(1), b = new P(2);
var s = "";
for (var i = 0; i < 4; i++) { s += call(a); s += call(b); }
s`, "12121212"},
		{"methodReplaced", `
function call(o) { return o.get(); }
function P() { this.n = 5; }
P.prototype.get = function() { return this.n; };
var o = new P(), s = 0;
for (var i = 0; i < 6; i++) s += call(o);
P.prototype.get = function() { return this.n * 10; };
String(s) + "/" + String(call(o))`, "30/50"},
		{"classMethodReplacedAndDeleted", `
function call(o) { return o.m(); }
class A { m() { return "A"; } }
class B extends A {}
var o = new B(), out = [];
for (var i = 0; i < 6; i++) call(o);
out.push(call(o));
A.prototype.m = function() { return "A2"; };
out.push(call(o));
B.prototype.m = function() { return "B"; };
out.push(call(o));
delete B.prototype.m; delete A.prototype.m;
try { call(o); out.push("no error"); } catch (e) { out.push(e instanceof TypeError); }
out.join(",")`, "A,A2,B,true"},
		{"methodViaRecvCallee", `
function P() {} P.prototype.id = function() { return this === o; };
var o = new P();
function call() { return o.id(); }
for (var i = 0; i < 6; i++) call();
String(call()) + "/" + String(P.prototype.id.call({}))`, "true/false"},

		// 12. primitive receivers
		{"primitiveStringMethod", `
function f(s) { return s.charAt(1); }
var out = [];
for (var i = 0; i < 6; i++) out.push(f("abc"));
out.push(f({charAt: function() { return "obj"; }}));
out.push(f("xyz"));
out.join("")`, "bbbbbbobjy"},
		{"primitiveAfterProtoWarm", `
function read(o) { return o.length; }
function P() {} P.prototype.length = "plen";
var o = new P();
for (var i = 0; i < 6; i++) read(o);
String(read("abc")) + "/" + String(read(o)) + "/" + String(read([1, 2]))`, "3/plen/2"},
		{"primitiveNumberMethod", `
function f(n) { return n.toFixed(1); }
var out = [];
for (var i = 0; i < 4; i++) out.push(f(2));
out.push(f({toFixed: function() { return "o"; }}));
out.join(",")`, "2.0,2.0,2.0,2.0,o"},
		{"primitiveReceiverGetterThis", `
function read(v) { return v.me; }
Object.defineProperty(String.prototype, "me", {get: function() { return typeof this; }, configurable: true});
var o = Object.create({me: "plain"});
for (var i = 0; i < 4; i++) read(o);
String(read(o)) + "/" + String(read("s"))`, "plain/object"},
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
