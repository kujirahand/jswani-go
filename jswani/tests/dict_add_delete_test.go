package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestDictAddDeleteSemantics pins the property add/delete semantics that
// the Issue #213 changes must preserve: deleting the second-to-last
// property stays in shape mode by moving the last property into the freed
// slot, and the add inline cache also serves overflow (non-inline) slots.
// Enumeration order, values and attributes must be exactly as before.
func TestDictAddDeleteSemantics(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"s6Pattern", `
function Rec(i) { this.a = i; this.b = i + 1; this.c = i + 2; this.d = i + 3; this.e = i + 4; this.f = i + 5; }
function run() {
	var o = new Rec(1);
	var s = 0, mid = '';
	for (var i = 0; i < 100; i++) {
		o.extra = i;
		o.extra2 = i * 2;
		s += o.extra + o.extra2;
		delete o.extra;
		if (i === 0) { mid = Object.keys(o).join(',') + ':' + o.extra2; }
		delete o.extra2;
	}
	return s + '|' + mid + '|' + Object.keys(o).join(',') + '|' + o.a + o.f + '|' + ('extra' in o) + ('extra2' in o);
}
run();`, "14850|a,b,c,d,e,f,extra2:0|a,b,c,d,e,f|16|falsefalse"},
		{"secondToLastGeneral", `
var o = { a: 1, b: 2, c: 3, d: 4 };
delete o.c;
var r1 = Object.keys(o).join(',') + '=' + o.a + o.b + o.d + '=' + JSON.stringify(o);
delete o.d;
var r2 = Object.keys(o).join(',');
delete o.a;
var r3 = Object.keys(o).join(',') + '=' + o.b + '/' + o.a;
o.x = 9; o.y = 10;
delete o.x;
var r4 = Object.keys(o).join(',') + '=' + o.b + o.y;
r1 + '|' + r2 + '|' + r3 + '|' + r4;`, `a,b,d=124={"a":1,"b":2,"d":4}|a,b|b=2/undefined|b,y=210`},
		{"readdGoesLast", `
var o = { a: 1, b: 2, c: 3 };
delete o.b;
o.b = 20;
Object.keys(o).join(',') + '=' + JSON.stringify(o);`, `a,c,b={"a":1,"c":3,"b":20}`},
		{"movedKeepsAttributes", `
var o = { a: 1, b: 2 };
Object.defineProperty(o, 'h', { value: 7, enumerable: false, writable: false, configurable: true });
delete o.b;
var d = Object.getOwnPropertyDescriptor(o, 'h');
o.h = 8;
var strictErr;
try { (function () { 'use strict'; o.h = 9; })(); strictErr = 'no error'; } catch (e) { strictErr = e instanceof TypeError; }
Object.keys(o).join(',') + '|' + Object.getOwnPropertyNames(o).join(',') + '|' +
	[d.value, d.enumerable, d.writable, d.configurable].join(',') + '|' + o.h + '|' + strictErr;`, "a|a,h|7,false,false,true|7|true"},
		{"movedAccessor", `
var o = { a: 1, b: 2 };
var log = '';
Object.defineProperty(o, 'g', { get: function () { return 'G'; }, set: function (v) { log += v; }, enumerable: true, configurable: true });
delete o.b;
o.g = 'S';
Object.keys(o).join(',') + '|' + o.g + '|' + log + '|' + typeof Object.getOwnPropertyDescriptor(o, 'g').get;`, "a,g|G|S|function"},
		{"constructorLoopChecksum", `
function Rec(i) { this.a = i; this.b = i * 2; this.c = 3; this.d = 4; }
function run() {
	var sum = 0, last = '';
	for (var i = 0; i < 200; i++) {
		var o = new Rec(i);
		o.x = i;
		o.y = 1;
		delete o.x;
		sum += o.a + o.b + o.y + (o.x === undefined ? 1 : 100);
		delete o.d;
		sum += o.c + o.y + Object.keys(o).length;
		last = Object.keys(o).join(',');
	}
	return sum + '|' + last;
}
run();`, "61700|a,b,c,y"},
		{"forInWhileDeleting", `
var o = { a: 1, b: 2, c: 3, d: 4 };
var seen = [];
for (var k in o) { seen.push(k + '=' + o[k]); if (k === 'a') { delete o.c; } }
seen.join(',') + '|' + Object.keys(o).join(',');`, "a=1,b=2,d=4|a,b,d"},
		{"middleDeleteDemotes", `
var o = { a: 1, b: 2, c: 3, d: 4, e: 5 };
delete o.b;
var r1 = Object.keys(o).join(',');
o.f = 6;
delete o.d;
o.g = 7;
var r2 = Object.keys(o).join(',');
var vals = [];
for (var k in o) { vals.push(k + '=' + o[k]); }
o.b = 8;
r1 + '|' + r2 + '|' + vals.join(',') + '|' + Object.keys(o).join(',') + '|' + JSON.stringify(o);`,
			`a,c,d,e|a,c,e,f,g|a=1,c=3,e=5,f=6,g=7|a,c,e,f,g,b|{"a":1,"c":3,"e":5,"f":6,"g":7,"b":8}`},
		{"thirdToLastDelete", `
var o1 = { a: 1, b: 2, c: 3, d: 4 };
delete o1.b;
var r1 = Object.keys(o1).join(',') + '=' + [o1.a, o1.c, o1.d].join(',') + '=' + o1.hasOwnProperty('b') + '/' + o1.b;
var o2 = { a: 1, b: 2, c: 3, d: 4, e: 5 };
delete o2.c;
var r2 = Object.keys(o2).join(',') + '=' + JSON.stringify(o2) + '=' + o2.hasOwnProperty('c') + '/' + o2.c;
o2.f = 6;
delete o2.e;
var r3 = Object.keys(o2).join(',') + '=' + JSON.stringify(o2) + '=' + [o2.a, o2.b, o2.d, o2.f].join(',') + '=' + ('c' in o2) + ('e' in o2);
r1 + '|' + r2 + '|' + r3;`,
			`a,c,d=1,3,4=false/undefined|a,b,d,e={"a":1,"b":2,"d":4,"e":5}=false/undefined|a,b,d,f={"a":1,"b":2,"d":4,"f":6}=1,2,4,6=falsefalse`},
		{"nonConfigurable", `
var o = { a: 1, b: 2, c: 3 };
Object.defineProperty(o, 'b', { configurable: false });
var r1 = delete o.b;
var r2;
try { (function () { 'use strict'; delete o.b; })(); r2 = 'no error'; } catch (e) { r2 = e instanceof TypeError; }
r1 + '|' + r2 + '|' + Object.keys(o).join(',') + '|' + o.b + '|' + (delete o.c) + '|' + Object.keys(o).join(',');`,
			"false|true|a,b,c|2|true|a,b"},
		{"overflowAdds", `
function mk(i) { var o = {}; o.p0 = i; o.p1 = i; o.p2 = i; o.p3 = i; o.p4 = i; o.p5 = i; o.p6 = i; o.p7 = i; o.p8 = i; o.p9 = i; return o; }
var s = 0, last;
for (var i = 0; i < 50; i++) { last = mk(i); for (var k in last) { s += last[k]; } }
s + '|' + Object.keys(last).join(',');`, "12250|p0,p1,p2,p3,p4,p5,p6,p7,p8,p9"},
		{"overflowAddProtoSetter", `
function F() { this.a = 1; this.b = 2; this.c = 3; }
function add(o, v) { o.d = v; }
var r = [];
for (var i = 0; i < 5; i++) { var o = new F(); add(o, i); r.push(o.hasOwnProperty('d') + ':' + o.d); }
var log = '';
Object.defineProperty(F.prototype, 'd', { set: function (v) { log += 'S' + v; }, get: function () { return 'g'; }, configurable: true });
var o2 = new F();
add(o2, 9);
r.join(',') + '|' + log + '|' + o2.hasOwnProperty('d') + '|' + o2.d;`, "true:0,true:1,true:2,true:3,true:4|S9|false|g"},
		{"overflowAddNonExtensible", `
function F() { this.a = 1; this.b = 2; this.c = 3; }
function add(o, v) { o.d = v; }
for (var i = 0; i < 5; i++) { add(new F(), i); }
var o = new F();
Object.preventExtensions(o);
add(o, 1);
var strictErr;
try { (function () { 'use strict'; o.d = 2; })(); strictErr = 'no error'; } catch (e) { strictErr = e instanceof TypeError; }
o.hasOwnProperty('d') + '|' + strictErr + '|' + Object.keys(o).join(',');`, "false|true|a,b,c"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString(tc.src)
			if err != nil {
				t.Fatalf("error: %v\nsrc: %s", err, tc.src)
			}
			if got := v.String(); got != tc.want {
				t.Fatalf("got %q want %q\nsrc: %s", got, tc.want, tc.src)
			}
		})
	}
}
