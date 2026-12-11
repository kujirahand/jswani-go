package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestNumericExpr checks the semantics of numeric expression mode
// (Issue #21, PR-1): arithmetic trees with at least two operators are
// evaluated in tagged tmp slots and boxed only once at the end. The
// observable semantics (evaluation and conversion order, -0, NaN,
// BigInt mixing, string concatenation) must match the generic path.
func TestNumericExpr(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		{"basic", "var a=2,b=3,c=4; return String(a*b+c)", "10"},
		{"deepTree", "var a=2,b=3,c=4,d=5; return String(a*b+c*d-a)", "24"},
		{"divTree", "var a=7,b=2,c=1; return String(a/b+c)", "4.5"},
		{"unaryMinusTree", "var a=2,b=3,c=4; return String(-(a*b)+c)", "-2"},
		{"unaryPlusTree", "var a='5',b=2,c=3; return String(+a+b*c)", "11"},
		{"negZero", "var a=0,b=-1,c=0; return String(Object.is(-0, a*b+c))", "false"},
		{"negZero2", "var a=0,b=-1,c=-0; return String(Object.is(-0, a*b+c))", "true"},
		{"nanTree", "var a=NaN,b=2,c=1; return String(a*b+c)", "NaN"},
		{"infTree", "var a=Infinity,b=2,c=1; return String(a*b-c)", "Infinity"},
		{"infMinusInf", "var a=Infinity,b=1,c=Infinity; return String(a*b-c)", "NaN"},
		{"bigBoundary", "var a=9007199254740991,b=2,c=1; return String(a*b+c)", "18014398509481984"},
		{"divByZero", "var a=1.5,b=0,c=2; return String(a/b+c)", "Infinity"},
		{"divZeroZero", "var a=0,b=0,c=1; return String(a/b+c)", "NaN"},
		{"stringVarConcat", "var a='x',b=2,c=3; return a+b*c", "x6"},
		{"stringNumericString", "var a=2,b=3,c='1'; return String(a*b-c)", "5"},
		{"bigintTree", "var a=2n,b=3n,c=4n; return String(a*b+c)", "10"},
		{"bigintDiv", "var a=7n,b=2n,c=1n; return String(a/b+c)", "4"},
		{"bigintMixThrows", "var a=2n,b=3,c=4; try { return String(a*b+c) } catch (e) { return e instanceof TypeError ? 'TypeError' : 'other' }", "TypeError"},
		{"nullTree", "var a=null,b=2,c=3; return String(a*b+c)", "3"},
		{"undefinedTree", "var a,b=2,c=3; return String(a*b+c)", "NaN"},
		{"boolTree", "var a=true,b=2,c=3; return String(a*b+c)", "5"},
		{"relational", "var a=2,b=3,c=4; return String(a*b>c+1)", "true"},
		{"relationalFloat", "var zr=1.5,zi=0.5,limit=4.0; return String(zr*zr+zi*zi > limit)", "false"},
		{"relationalNaN", "var a=NaN,b=2; return String(a*b > 1)", "false"},
		{"relationalString", "var a='b',b=1; return String(a > 'a'+'')", "true"},
		{"valueOfOrder", `var log=[];
			function o(n,v){return {valueOf(){log.push(n);return v}}}
			var a=o('a',2),b=o('b',3),c=o('c',4),d=o('d',5);
			var r=a*b+c*d; return log.join('')+r`, "abcd26"},
		{"valueOfOrderAddFirst", `var log=[];
			function o(n,v){return {valueOf(){log.push(n);return v}}}
			var a=o('a',2),b=o('b',3),c=o('c',4);
			var r=a+b*c; return log.join('')+r`, "bca14"},
		// A valueOf that mutates a not-yet-evaluated trailing variable
		// must be observed (same regression class as the fused ops).
		{"valueOfMutatesTrailing", `var c=1;
			var a={valueOf(){ c=100; return 2 }};
			var b=3; return String(a*b+c)`, "106"},
		{"valueOfMutatesTrailingMul", `var d=1;
			var a={valueOf(){ d=10; return 2 }};
			var b=3,c=4; return String(a*b+c*d)`, "46"},
		// A fused/numeric pattern inside a leaf (here a call argument)
		// is emitted while the left result is live in tmp[0]; the
		// compiler must move fusedDepth above the tree's slots or the
		// argument's pattern would clobber the live result.
		{"numericPatternInsideLeafArg", `function g(v){ return v }
			var a=2,b=3,c=4,d=5,e=6; return String(a*b + g(c*d+e))`, "32"},
		{"callInTree", `var c=1;
			function g(){ var x=5,y=6,z=7; c=50; return x*y+z }
			var a=2,b=3; return String(a*b+g()+c)`, "93"},
		{"recursionInTree", `function rec(n){ if (n<=0) return 100; var a=2,b=3; return a*b + rec(n-1) + a }
			return String(rec(2))`, "116"},
		{"evalInTree", `var a=2,b=3;
			return String(a*b + eval("var x=4,y=5,z=6; x*y+z") + a)`, "34"},
		{"throwingValueOf", `var a={valueOf(){ throw new Error('boom') }}, b=2, c=3, x=0;
			try { x = a*b+c } catch (e) { return e.message + '/' + x } return 'no'`, "boom/0"},
		{"discarded", "var a=2,b=3,c=4; a*b+c; return 'ok'", "ok"},
		{"mandelbrotStep", `var zr=0.5, zi=0.25, cr=0.1, ci=0.2;
			var tr = zr*zr - zi*zi + cr;
			var ti = 2.0*zr*zi + ci;
			return String(tr) + ',' + String(ti)`, "0.2875,0.45"},
		{"conditionalLeaf", "var a=2,b=3,c=true?4:5; return String(a*b+c)", "10"},
		{"propertyLeaves", "var o={x:1.5,y:2.5}; return String(o.x*o.y+o.x)", "5.25"},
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
}
