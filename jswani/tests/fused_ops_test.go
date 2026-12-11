package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestFusedOps checks the semantics of the fused multiply-add
// superinstructions (_mulAdd, _mulSub, _mulAddMul, _mulSubMul) and of
// the numeric fast paths in _add/_sub/_mul/_div. The pattern cases run
// inside a function on purpose: fusion only applies to function-local
// var/parameter slots and literals, so a top-level script (whose vars
// live on the global object) would silently test the generic path.
func TestFusedOps(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		{"mulAdd", "var a=2,b=3,c=4; return String(a*b+c)", "10"},
		{"mulSub", "var a=2,b=3,c=4; return String(a*b-c)", "2"},
		{"mulAddMul", "var a=2,b=3,c=4,d=5; return String(a*b+c*d)", "26"},
		{"mulSubMul", "var a=2,b=3,c=4,d=5; return String(a*b-c*d)", "-14"},
		{"float", "var a=1.5,b=2,c=0.25; return String(a*b+c)", "3.25"},
		{"floatSub", "var a=1.5,b=2,c=0.25; return String(a*b-c)", "2.75"},
		{"floatMulMul", "var a=1.5,b=2,c=0.5,d=3; return String(a*b+c*d)", "4.5"},
		{"mixed", "var a=2,b=1.5,c=3,d=0.5; return String(a*b-c*d)", "1.5"},
		{"negzero1", "var a=0,b=-1,c=0; return String(Object.is(-0, a*b+c))", "false"},
		{"negzero2", "var a=0,b=-1,c=-0; return String(Object.is(-0, a*b+c))", "true"},
		{"negzero3", "var a=0,b=-1,c=0; return String(Object.is(-0, a*b-c))", "true"},
		{"negzeroFloat", "var a=0.0,b=-1,c=0; return String(Object.is(-0, a*b-c))", "true"},
		{"overflow", "var a=9007199254740991,b=2,c=1; var x=a*b+c; var m=a*b; var y=m+c; return String(x===y)", "true"},
		{"overflowSub", "var a=9007199254740991,b=2,c=1; var m=a*b; return String(a*b-c === m-c)", "true"},
		{"overflowMulMul", "var a=9007199254740991,b=2,c=9007199254740991,d=2; var x=a*b+c*d; var m1=a*b; var m2=c*d; return String(x === m1+m2)", "true"},
		{"bigint", "var a=2n,b=3n,c=4n; return String(a*b+c)", "10"},
		{"bigintMulMul", "var a=2n,b=3n,c=4n,d=5n; return String(a*b-c*d)", "-14"},
		{"bigintMix", "var a=2n,b=3n,c=4; try { a*b+c; return 'no' } catch (e) { return e instanceof TypeError ? 'TypeError' : 'other' }", "TypeError"},
		{"bigintMixMul", "var a=2n,b=3,c=4,d=5; try { a*b+c*d; return 'no' } catch (e) { return e instanceof TypeError ? 'TypeError' : 'other' }", "TypeError"},
		{"stringConcat", "var a=2,b=3; return String(a*b+'x')", "6x"},
		{"stringObj", "var a=2,b=3,c={valueOf(){return 'y'}}; return String(a*b+c)", "6y"},
		{"stringSub", "var a=2,b=3,c='1'; return String(a*b-c)", "5"},
		{"valueOfOrder", `var log=[];
			function o(n,v){return {valueOf(){log.push(n);return v}}}
			var a=o('a',2),b=o('b',3),c=o('c',4);
			var r=a*b+c; return log.join('')+r`, "abc10"},
		{"valueOfOrderMul", `var log=[];
			function o(n,v){return {valueOf(){log.push(n);return v}}}
			var a=o('a',2),b=o('b',3),c=o('c',4),d=o('d',5);
			var r=a*b-c*d; return log.join('')+r`, "abcd-14"},
		{"genericOrder", `var log=[];
			function o(n,v){return {valueOf(){log.push(n);return v}}}
			var a=o('a',2),b=o('b',3),c=o('c',4);
			var r=a+b*c; return log.join('')+r`, "bca14"},
		{"orderWithCall", `var log=[];
			function o(n,v){return {valueOf(){log.push(n);return v}}}
			function f(){log.push('f');return 4}
			var a=o('a',2),b=o('b',3);
			var r=a*b+f(); return log.join('')+r`, "abf10"},
		{"orderWithCallMul", `var log=[];
			function o(n,v){return {valueOf(){log.push(n);return v}}}
			function f(){log.push('f');return 4}
			var a=o('a',2),b=o('b',3),c=2;
			var r=a*b+c*f(); return log.join('')+r`, "abf14"},
		{"nested", "var a=2,b=3,c=4,d=5; return String((a*b+c)*d)", "50"},
		{"nestedInner", "var a=2,b=3,c=4,d=5; return String(a*b+c*d+a*b)", "32"},
		{"discarded", "var a=2,b=3,c=4; a*b+c; return 'ok'", "ok"},
		{"divFastPath", "var a=7,b=2; return String(a/b)", "3.5"},
		{"divByZeroFloat", "var a=1.5,b=0; return String(a/b)", "Infinity"},
		{"subFastPath", "var a=1.5,b=0.25; return String(a-b)", "1.25"},
		{"nanProp", "var a=NaN,b=2,c=1; return String(a*b+c)", "NaN"},
		{"infProp", "var a=Infinity,b=2,c=1; return String(a*b+c)", "Infinity"},
		// Regression: a valueOf that mutates the trailing variable must
		// be observed, because the trailing operand is read after the
		// multiplication's conversions (generic order). A reviewer
		// counterexample; Node returns 106.
		{"valueOfMutatesTrailing", `var c=1;
			var a={valueOf(){ c=100; return 2 }};
			var b=3; return String(a*b+c)`, "106"},
		{"valueOfMutatesTrailingMul", `var d=1;
			var a={valueOf(){ d=10; return 2 }};
			var b=3,c=4; return String(a*b+c*d)`, "46"},
		// A call in the trailing operand runs in a fresh activation:
		// its own fused patterns must not clobber the in-flight tmp,
		// and its side effects on the trailing variable are observed.
		{"callInTrailing", `var c=1;
			function g(){ var x=5,y=6,z=7; c=50; return x*y+z }
			var a=2,b=3; return String(a*b+g())`, "43"},
		{"recursionInTrailing", `function rec(n){ if (n<=0) return 100; var a=2,b=3; return a*b + rec(n-1) }
			return String(rec(2))`, "112"},
		// Direct eval in the trailing operand gets a fresh tmp slice
		// via pushCtx and must not disturb the in-flight product.
		{"evalInTrailing", `var a=2,b=3;
			return String(a*b + eval("var x=4,y=5,z=6; x*y+z"))`, "32"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString("function f(){" + tc.body + "} f();")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if v.String() != tc.want {
				t.Fatalf("got %q, want %q", v.String(), tc.want)
			}
		})
	}

	// Parameters are fused-operand slots too (isArg).
	t.Run("argsFused", func(t *testing.T) {
		r := jswani.New()
		v, err := r.RunString("function f(p,q,r){ return String(p*q+r) } f(2,3,4);")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if v.String() != "10" {
			t.Fatalf("got %q, want %q", v.String(), "10")
		}
	})

	// Literal-only patterns fuse even at script level.
	t.Run("stringConcatLiteral", func(t *testing.T) {
		r := jswani.New()
		v, err := r.RunString("(2*3)+'x'")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if v.String() != "6x" {
			t.Fatalf("got %q, want %q", v.String(), "6x")
		}
	})
}

// TestFusedOpsSuspension checks that a fused pattern spanning a
// yield or an await keeps its in-flight product: suspension saves the
// vm context (including the fused tmp slice) and resume restores it.
func TestFusedOpsSuspension(t *testing.T) {
	t.Run("yieldInTrailing", func(t *testing.T) {
		r := jswani.New()
		v, err := r.RunString(`
function* g() {
  var a = 2, b = 3;
  var r = a * b + (yield 10);
  return r;
}
var it = g();
var first = it.next();
var second = it.next(100);
String(first.value) + "/" + String(second.value);`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if v.String() != "10/106" {
			t.Fatalf("got %q, want %q", v.String(), "10/106")
		}
	})

	t.Run("awaitInTrailing", func(t *testing.T) {
		r := jswani.New()
		_, err := r.RunString(`
var out = "pending";
async function f() {
  var a = 2, b = 3;
  var r = a * b + await Promise.resolve(100);
  out = String(r);
}
f();
// While f is suspended, run other fused patterns in this activation
// (and recycle the tmp spare) to try to disturb f's in-flight tmp.
var x = 5, y = 6, z = 7;
var dummy = x * y + z;
out;`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		// The job queue runs when the script's stack empties, so a
		// second script on the same runtime observes the final value.
		v, err := r.RunString("out")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if v.String() != "106" {
			t.Fatalf("got %q, want %q", v.String(), "106")
		}
	})
}
