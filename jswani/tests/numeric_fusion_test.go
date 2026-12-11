package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestNumericFusion checks the semantics of the fused 3-address
// numeric instructions (Issue #52, stage 1): fuseNumericOps rewrites
// loadNumSlot/_n*/storeNumSlot sequences into _nOp3/_nCmp3, which read
// numeric slots directly. Observable semantics — conversion order,
// valueOf side effects, -0, NaN, BigInt errors, assignment values —
// must match the unfused numeric path exactly. All bodies run inside
// a function so the local vars are numeric-slot eligible and the
// fused patterns actually fire (see the opcount test).
func TestNumericFusion(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		// Pattern SS + store: both operands are plain locals.
		{"ssMulAdd", "var a=2,b=3,c=4,x; x = a*b + c; return String(x)", "10"},
		{"ssDivSub", "var a=7,b=2,c=1,x; x = a/b - c; return String(x)", "2.5"},
		{"ssSelfAssign", "var x=3; x = x*x - x; return String(x)", "6"},
		{"varInitTree", "var a=2,b=3,c=4; var x = a*b + c*a; return String(x)", "14"},
		// Pattern TS + store: right operand is a plain local, left is a subtree.
		{"tsRightLeaf", "var a=2,b=3,c=4,x; x = a*b + c; x = x*b - a; return String(x)", "28"},
		// Pattern TT + store: both operands are subtrees.
		{"ttBothSubtrees", "var a=2,b=3,c=4,d=5,x; x = (a*b) * (c+d); return String(x)", "54"},
		{"ttDiv", "var a=20,b=4,c=6,d=3,x; x = (a/b) / (c/d); return String(x)", "2.5"},
		// Unary fusion.
		{"unaryNegLeaf", "var a=2,b=3,c=4,x; x = -a*b + c; return String(x)", "-2"},
		{"unaryNegSubtree", "var a=2,b=3,c=4,x; x = -(a*b) + c; return String(x)", "-2"},
		{"unaryPlusString", "var a='5',b=2,c=3,x; x = +a + b*c; return String(x)", "11"},
		{"unaryNegStore", "var a=5,x; x = -a; return String(x)", "-5"},
		// Compound assignment (target load + tree + op + store).
		{"compoundMul", "var a=2,b=3,x=4; x *= a + b; return String(x)", "20"},
		{"compoundSub", "var a=2,b=3,x=10; x -= a*b; return String(x)", "4"},
		{"compoundDiv", "var a=2,b=4,x=9; x /= a + b; return String(x)", "1.5"},
		{"compoundValueUsed", "var a=2,b=3,x=1,y; y = (x += a*b); return String(x) + ',' + String(y)", "7,7"},
		{"chainedAssign", "var a=2,b=3,c=4,x,y; y = x = a*b + c; return String(x) + ',' + String(y)", "10,10"},
		// Fused comparison (TS form): arithmetic on the left, local on the right.
		{"cmpEscape", "var zr=1.5,zi=0.5,lim=4.0; return String(zr*zr + zi*zi > lim)", "false"},
		{"cmpLoop", `var zr=0, zi=0, cr=-0.5, ci=0.1, n=0;
			while (zr*zr + zi*zi <= 4.0 && n < 100) { var tr = zr*zr - zi*zi + cr; zi = 2*zr*zi + ci; zr = tr; n++; }
			return String(n)`, "100"},
		{"cmpBothTrees", "var a=2,b=3,c=4,d=1; return String(a*b < c*d + 5)", "true"},
		{"cmpNaN", "var a=NaN,b=2,c=1; return String(a*b + c < 10)", "false"},
		// Edge semantics through fused instructions.
		{"negZeroMul", "var a=0,b=-1,c=2,x; x = a*b + c; return String(Object.is(x, 2))", "true"},
		{"negZeroStore", "var a=0,b=-1,x; x = a*b; return String(Object.is(x, -0))", "true"},
		{"nanTree", "var a=NaN,b=2,c=1,x; x = a*b + c; return String(x)", "NaN"},
		{"infTree", "var a=Infinity,b=2,c=1,x; x = a*b - c; return String(x)", "Infinity"},
		{"divByZero", "var a=1.5,b=0,c=2,x; x = a/b + c; return String(x)", "Infinity"},
		{"undefinedVar", "var a,b=2,c=3,x; x = a*b + c; return String(x)", "NaN"},
		{"stringVar", "var s='5',a=2,b=1,x; x = s*a + b; return String(x)", "11"},
		{"boolVar", "var a=true,b=2,c=3,x; x = a*b + c; return String(x)", "5"},
		{"nullVar", "var a=null,b=2,c=3,x; x = a*b + c; return String(x)", "3"},
		// BigInt: pure trees work, mixing throws, /0n throws — also via fused ops.
		{"bigintTree", "var a=2n,b=3n,c=4n,x; x = a*b + c; return String(x)", "10"},
		{"bigintMixThrows", "var a=2n,b=3,c=4,x=0; try { x = a*b + c } catch (e) { return e instanceof TypeError ? 'TypeError' : 'other' } return 'no'", "TypeError"},
		{"bigintDivZeroThrows", "var a=1n,b=0n,c=1n,x=0; try { x = a/b + c } catch (e) { return e instanceof RangeError ? 'RangeError' : 'other' } return 'no'", "RangeError"},
		// valueOf ordering / mutation: conversions happen inside the
		// operator, after both slot operands have been fetched, exactly
		// as after the two loads in the unfused sequence.
		{"valueOfOrder", `var log=[];
			function o(n,v){return {valueOf(){log.push(n);return v}}}
			var a=o('a',2),b=o('b',3),c=o('c',4),x;
			x = a*b + c; return log.join('') + String(x)`, "abc10"},
		{"valueOfMutatesOtherLocal", `var b=3;
			var a={valueOf(){ b=100; return 2 }};
			var c=4,x; x = a*b + c; return String(x)`, "10"},
		{"throwingValueOfKeepsTarget", `var a={valueOf(){ throw new Error('boom') }}, b=2, c=3, x=7;
			try { x = a*b + c } catch (e) { return e.message + '/' + String(x) } return 'no'`, "boom/7"},
		// Loops and control flow around fused sequences: branch targets
		// must never land on a skipped instruction.
		{"loopAccumulate", "var a=2,b=3,s=0; for (var i=0;i<5;i++) { s = s + a*b } return String(s)", "30"},
		{"loopBreakContinue", `var a=2,b=1,s=0;
			for (var i=0;i<10;i++) { if (i == 3) continue; if (i == 6) break; s = s*a + b }
			return String(s)`, "31"},
		{"ternaryBranchAssign", "var a=2,b=3,c=4,x=0,y; y = true ? (x = a*b + c) : 0; return String(x) + ',' + String(y)", "10,10"},
		{"ternaryBranchAssignFalse", "var a=2,b=3,c=4,x=0,y; y = false ? (x = a*b + c) : 9; return String(x) + ',' + String(y)", "0,9"},
		{"switchAssign", `var a=2,b=3,x=0;
			switch (2) { case 1: x = a + b; break; case 2: x = a*b + a; break; default: x = -1 }
			return String(x)`, "8"},
		{"tryCatchAroundTree", `var a=2n,b=3,c=4,s=0;
			for (var i=0;i<3;i++) { try { s = s + a*b } catch (e) { s = s + 10 } }
			return String(s)`, "30"},
		// Mandelbrot-shaped inner loop, exact float results.
		{"mandelbrotStep", `var zr=0.5, zi=0.25, cr=0.1, ci=0.2;
			var tr = zr*zr - zi*zi + cr;
			var ti = 2.0*zr*zi + ci;
			return String(tr) + ',' + String(ti)`, "0.2875,0.45"},
		// Recursion: each activation has its own slots (epoch checks).
		{"recursionTree", `function rec(n){ if (n<=0) return 100; var a=2,b=3,x; x = a*b + rec(n-1) + a; return x }
			return String(rec(2))`, "116"},
		// A call inside the tree: the callee's fused ops use its own frame.
		{"callInTree", `var c=1;
			function g(){ var x=5,y=6,z=7; c=50; return x*y+z }
			var a=2,b=3,x; x = a*b + g() + c; return String(x)`, "93"},
		// Closure over an outer local: captured vars are not slot fused,
		// but the inner function's own locals are.
		{"closureCounter", `function make(){ var n=10; return function(){ var a=2,b=3,x; x = a*b + n; n = x; return x } }
			var f = make(); f(); return String(f())`, "22"},
		// eval makes bindings dynamic: numeric mode (and fusion) must
		// stay off, results unchanged.
		{"evalInFunction", `var a=2,b=3,x; eval(''); x = a*b + a; return String(x)`, "8"},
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

	t.Run("argLeaf", func(t *testing.T) {
		r := jswani.New()
		v, err := r.RunString(`function g(p){ var a=2,b=3,x; x = a*p + b; return x } String(g(5));`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if v.String() != "13" {
			t.Fatalf("got %q, want %q", v.String(), "13")
		}
	})
}
