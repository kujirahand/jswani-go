// Issue #35: verify that the fast plain-function construct path and slim function
// context path preserve the same JavaScript semantics as the generic call paths.
package tests

import (
	"errors"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

func runBody(t *testing.T, body string) string {
	t.Helper()

	r := jswani.New()
	v, err := r.RunString("(function(){\n" + body + "\n})()")
	if err != nil {
		t.Fatalf("RunString() failed: %v", err)
	}
	return v.String()
}

func TestCallFastPath(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "ctorReturnsObject",
			body: `function C(){ this.x = 1; return {y: 2}; }
var o = new C();
return String(o.y) + "/" + String(o.x);`,
			want: "2/undefined",
		},
		{
			name: "ctorReturnsArray",
			body: `function C(){ return [1,2]; }
return String(new C().length);`,
			want: "2",
		},
		{
			name: "ctorReturnsFunction",
			body: `function C(){ return function(){ return 7; }; }
return String(new C()());`,
			want: "7",
		},
		{
			name: "ctorReturnsPrimitive",
			body: `function C(){ this.x = 3; return 42; }
return String(new C().x);`,
			want: "3",
		},
		{
			name: "ctorReturnsNothing",
			body: `function C(){ this.x = 4; }
return String(new C().x);`,
			want: "4",
		},
		{
			name: "ctorThisAssignments",
			body: `function Node(l, r){ this.left = l; this.right = r; }
var n = new Node(new Node(null, null), null);
return String(n.left.left === null && n.right === null);`,
			want: "true",
		},
		{
			name: "ctorPrototypeReplaced",
			body: `function C(){}
C.prototype = {tag: "custom"};
return String(new C().tag);`,
			want: "custom",
		},
		{
			name: "ctorPrototypeNonObject",
			body: `function C(){}
C.prototype = 42;
return String(Object.getPrototypeOf(new C()) === Object.prototype);`,
			want: "true",
		},
		{
			name: "ctorInstanceof",
			body: `function C(){}
return String(new C() instanceof C);`,
			want: "true",
		},
		{
			name: "ctorNewTarget",
			body: `function C(){ this.ok = (new.target === C); }
return String(new C().ok);`,
			want: "true",
		},
		{
			name: "ctorNewTargetNestedArrow",
			body: `function C(){ var f = () => new.target; this.ok = (f() === C); }
return String(new C().ok);`,
			want: "true",
		},
		{
			name: "ctorThrows",
			body: `function C(){ throw new Error("boom"); }
try { new C(); return "no"; } catch (e) { return e.message + "/" + String(typeof e.stack); }`,
			want: "boom/string",
		},
		{
			name: "ctorArgsExtra",
			body: `function C(a){ this.n = arguments.length; this.a = a; }
var o = new C(1,2,3);
return String(o.n) + "/" + String(o.a);`,
			want: "3/1",
		},
		{
			name: "ctorArgsMissing",
			body: `function C(a, b){ this.a = a; this.b = b; }
var o = new C(1);
return String(o.a) + "/" + String(o.b);`,
			want: "1/undefined",
		},
		{
			name: "ctorCalledNormallyStillWorks",
			body: `function C(){ this.x = 1; }
var o = {};
C.call(o);
return String(o.x);`,
			want: "1",
		},
		{
			name: "classStillWorks",
			body: `class K { constructor(){ this.k = 5; } }
return String(new K().k);`,
			want: "5",
		},
		{
			name: "classExtendsPlain",
			body: `function Base(){ this.b = 1; }
class Sub extends Base { constructor(){ super(); this.s = 2; } }
var o = new Sub();
return String(o.b + o.s);`,
			want: "3",
		},
		{
			name: "generatorNewThrows",
			body: `function* G(){}
try { new G(); return "no"; } catch (e) { return e instanceof TypeError ? "TypeError" : "other"; }`,
			want: "TypeError",
		},
		{
			name: "asyncNewThrows",
			body: `async function A(){}
try { new A(); return "no"; } catch (e) { return e instanceof TypeError ? "TypeError" : "other"; }`,
			want: "TypeError",
		},
		{
			name: "nativeCtor",
			body: `return String(typeof new Number(3)) + "/" + String(new Number(3).valueOf());`,
			want: "object/3",
		},
		{
			name: "boundCtor",
			body: `function C(x){ this.x = x; }
var B = C.bind(null, 9);
return String(new B().x);`,
			want: "9",
		},
		{
			name: "numericCallerCallsPlainCallee",
			body: `function inner(x){ return x + 1; }
function outer(a){ var s = a * 1.5; var t = inner(a) + inner(a + 1); return s + t; }
return String(outer(4));`,
			want: "17",
		},
		{
			name: "plainCallerCallsNumericCallee",
			body: `function inner(a){ var x = a * 2.5; var y = x - a; return y; }
function outer(){ return inner(4) + inner(10); }
return String(outer());`,
			want: "21",
		},
		{
			name: "numericSiblings",
			body: `function leaf(a){ var x = a * 3.0; return x + 1; }
function mid(a){ var y = leaf(a) * 2.0; var z = leaf(a + 1); return y - z; }
return String(mid(2));`,
			want: "4",
		},
		{
			name: "numericRecursion",
			body: `function rec(n){ if (n <= 0) return 0.5; var x = n * 1.5; return x + rec(n - 1); }
return String(rec(3));`,
			want: "9.5",
		},
		{
			name: "exceptionAcrossSlimFrames",
			body: `function inner(){ throw new Error("x"); }
function mid(){ var s = 1.5 * 2; try { inner(); } catch (e) { return s + 1; } return -1; }
return String(mid());`,
			want: "4",
		},
		{
			name: "deepPlainRecursion",
			body: `function f(n){ if (n === 0) return 0; return f(n - 1) + 1; }
return String(f(500));`,
			want: "500",
		},
		{
			name: "ctorWithNumericBody",
			body: `function C(a){ var x = a * 2.5; this.x = x - a; }
return String(new C(4).x);`,
			want: "6",
		},
		{
			name: "ctorRecursion",
			body: `function T(d){ this.d = d; this.kid = d > 0 ? new T(d - 1) : null; }
var t = new T(3);
return String(t.kid.kid.kid.d);`,
			want: "0",
		},
		{
			// A function containing direct eval is dynamic-scope: it
			// must never take the slim context path, because the
			// eval'd code is compiled separately and may use the
			// fusedTmp slot state of the enclosing activation. Here
			// the caller's fused product (a*b) is parked in a tmp slot
			// across the call to f(); if f were slim-pushed, its
			// eval'd numeric code would write into the caller's slot
			// frame and corrupt the parked value (11 -> 8).
			name: "evalKeepsCallerTmpSlots",
			body: `function f(){ var a = 3; eval('var q = a * 2.5;'); return 1; }
function g(){ var a=2,b=3,c=4,x; x = a*b + f() + c; return String(x); }
return g();`,
			want: "11",
		},
		{
			name: "argumentsObjectInCtor",
			body: `function C(){ this.sum = 0; for (var i = 0; i < arguments.length; i++) this.sum += arguments[i]; }
return String(new C(1,2,3,4).sum);`,
			want: "10",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := runBody(t, tt.body); got != tt.want {
				t.Errorf("runBody() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestCallFastPathStackOverflow checks that the overflow guard kept in
// pushCtxSlim still fires: a plain (slim-eligible) function recursing
// past the limit surfaces a *StackOverflowError at the Go level, which
// is this engine's existing behaviour (JS try/catch cannot catch it).
func TestCallFastPathStackOverflow(t *testing.T) {
	r := jswani.New()
	r.SetMaxCallStackSize(200)

	_, err := r.RunString(`(function(){
function f(){ return f(); }
return f();
})()`)
	if err == nil {
		t.Fatal("expected stack overflow error, got none")
	}
	var soErr *jswani.StackOverflowError
	if !errors.As(err, &soErr) {
		t.Fatalf("wrong error type: %T (%v)", err, err)
	}
}
