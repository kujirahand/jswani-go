// Issue #78 PR1: verify that the direct-enter call fast path (callDirect,
// callNum and _newCall resuming at pc 1) preserves the semantics of the
// generic vmCall path.
//
// The tests only pin semantics through the public API. Whether the fast
// path is actually taken is verified separately with the jswani_opcount
// build tag, via jswani.CallPathCounts (callDirect is always 0 without it).
package tests

import (
	"strings"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

func TestIssue78DirectCallSemantics(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "reassignedCallee",
			body: `function f(){ return 1; }
f = function(){ return 2; };
return String(f());`,
			want: "2",
		},
		{
			name: "calleeSwappedToArrow",
			body: `var f = function(){ return 1; };
var a = f();
f = () => 2;
return a + "/" + f();`,
			want: "1/2",
		},
		{
			name: "calleeSwappedToBound",
			body: `function g(){ return this.v; }
var f = function(){ return 1; };
f = g.bind({v: 5});
return String(f());`,
			want: "5",
		},
		{
			name: "calleeSwappedToNative",
			body: `var f = function(){ return 1; };
f = Math.max;
return String(f(1, 3, 2));`,
			want: "3",
		},
		{
			name: "calleeSwappedToClass",
			body: `var f = function(){ return 1; };
f();
f = class A {};
try { f(); } catch (e) { return e.name + ": " + e.message; }
return "no error";`,
			want: "TypeError: Class constructor cannot be invoked without 'new'",
		},
		{
			name: "calleeSwappedToGenerator",
			body: `var f = function(){ return 1; };
f = function*(){ yield 7; };
return String(f().next().value);`,
			want: "7",
		},
		{
			name: "calleeSwappedToProxy",
			body: `var f = function(){ return 1; };
f = new Proxy(function(){ return 1; }, {
	apply: function(){ return 9; }
});
return String(f());`,
			want: "9",
		},
		{
			name: "calleeNotCallable",
			body: `var f = function(){ return 1; };
f();
f = 42;
try { f(); } catch (e) { return e.name; }
return "no error";`,
			want: "TypeError",
		},
		{
			name: "missingArgs",
			body: `function f(a, b){ return String(a) + "," + String(b); }
return f(1);`,
			want: "1,undefined",
		},
		{
			name: "extraArgs",
			body: `function f(a, b){ return a + b + arguments.length; }
return String(f(1, 2, 3));`,
			want: "6",
		},
		{
			name: "extraArgsKeepLocals",
			body: `function f(a){ var x = 10; var y = 20; return a + x + y; }
return String(f(1, 2, 3, 4));`,
			want: "31",
		},
		{
			name: "sloppyThis",
			body: `function f(){ return this === globalThis; }
return String(f());`,
			want: "true",
		},
		{
			name: "strictThis",
			body: `function f(){ "use strict"; return this === undefined; }
return String(f());`,
			want: "true",
		},
		{
			name: "newTargetInPlainCall",
			body: `function f(){ return new.target === undefined; }
return String(f());`,
			want: "true",
		},
		{
			name: "defaultParams",
			body: `function f(a, b = a + 1){ return a + b; }
return String(f(1)) + "/" + String(f(1, 5));`,
			want: "3/6",
		},
		{
			name: "restParams",
			body: `function f(a, ...r){ return a + ":" + r.length; }
return f(1) + "/" + f(1, 2, 3);`,
			want: "1:0/1:2",
		},
		{
			name: "destructuredParams",
			body: `function f({a, b}, [c, d]){ return a + b + c + d; }
return String(f({a: 1, b: 2}, [3, 4]));`,
			want: "10",
		},
		{
			name: "calleeInsideGenerator",
			body: `function add(a, b){ return a + b; }
function* gen(){
	var x = add(1, 2);
	yield x;
	var y = add(x, 10);
	yield y;
}
var it = gen();
var a = it.next().value;
var b = it.next().value;
return a + "/" + b;`,
			want: "3/13",
		},
		{
			name: "numericContext",
			body: `function f(a){ return a * 2; }
var x = 1 + f(2);
return String(x);`,
			want: "5",
		},
		{
			name: "numericContextThrow",
			body: `function f(a){ throw new Error("boom" + a); }
var x = 0;
try { x = 1 + f(2); } catch (e) { return e.message + "/" + x; }
return "no error";`,
			want: "boom2/0",
		},
		{
			name: "numericContextInLoop",
			body: `function sq(a){ return a * a; }
var s = 0;
for (var i = 0; i < 5; i++) { s = s + sq(i) * 2; }
return String(s);`,
			want: "60",
		},
		{
			name: "numericContextNonFunctionFallback",
			body: `var f = function(a){ return a; };
var x = 1 + f(2);
f = Math.abs;
var y = 1 + f(-2);
return x + "/" + y;`,
			want: "3/3",
		},
		{
			name: "newPlainConstructor",
			body: `function C(a){ this.a = a; this.b = a + 1; }
var o = new C(1);
return o.a + "/" + o.b + "/" + (o instanceof C);`,
			want: "1/2/true",
		},
		{
			name: "newMissingArgs",
			body: `function C(a, b){ this.a = String(a); this.b = String(b); }
var o = new C(1);
return o.a + "/" + o.b;`,
			want: "1/undefined",
		},
		{
			name: "newReturnsObject",
			body: `function C(){ this.x = 1; return {y: 2}; }
var o = new C();
return String(o.y) + "/" + String(o.x);`,
			want: "2/undefined",
		},
		{
			name: "newReturnsPrimitive",
			body: `function C(){ this.x = 3; return 42; }
var o = new C();
return String(o.x);`,
			want: "3",
		},
		{
			name: "newConstructorWithLocals",
			body: `function C(a, b){
var x = a * 2;
var y = x + b;
var z = y * 10;
this.v = z;
this.w = String(b);
}
var o = new C(3, 4);
var p = new C(5);
return o.v + "/" + o.w + "/" + p.v + "/" + p.w;`,
			want: "100/4/NaN/undefined",
		},
		{
			name: "newTargetInNew",
			body: `function C(){ this.t = new.target === C; }
return String(new C().t);`,
			want: "true",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := runBody(t, tt.body); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIssue78DirectCallStackTrace(t *testing.T) {
	r := jswani.New()
	v, err := r.RunString(`
function inner(){ return new Error("x").stack; }
function outer(){ return inner(); }
outer();
`)
	if err != nil {
		t.Fatalf("RunString() failed: %v", err)
	}
	stack := v.String()
	for _, want := range []string{"inner", "outer"} {
		if !strings.Contains(stack, want) {
			t.Errorf("stack %q does not mention %q", stack, want)
		}
	}
	// Frames carry source positions (line:column) for the call sites.
	if !strings.Contains(stack, ":3:") || !strings.Contains(stack, ":4:") {
		t.Errorf("stack %q lacks call positions on lines 3 and 4", stack)
	}
}

func TestIssue78DirectCallStackOverflow(t *testing.T) {
	r := jswani.New()
	r.SetMaxCallStackSize(50)

	// A StackOverflowError is not catchable from JS; it surfaces as a Go
	// error from RunString and must leave the runtime usable.
	_, err := r.RunString(`function rec(n){ return rec(n + 1) + 1; } rec(0);`)
	if err == nil {
		t.Fatal("expected a stack overflow error")
	}
	if _, ok := err.(*jswani.StackOverflowError); !ok {
		t.Fatalf("got %T (%v), want *StackOverflowError", err, err)
	}

	v, err := r.RunString(`function add(a, b){ return a + b; } add(1, 2) + 1;`)
	if err != nil {
		t.Fatalf("runtime unusable after overflow: %v", err)
	}
	if got := v.String(); got != "4" {
		t.Errorf("got %q, want %q", got, "4")
	}

	// Deep but within-limit recursion still works afterwards.
	v, err = r.RunString(`function d(n){ return n === 0 ? 0 : 1 + d(n - 1); } d(20);`)
	if err != nil {
		t.Fatalf("recursion within limit failed: %v", err)
	}
	if got := v.String(); got != "20" {
		t.Errorf("got %q, want %q", got, "20")
	}
}
