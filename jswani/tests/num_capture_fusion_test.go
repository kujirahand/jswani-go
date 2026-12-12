package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestNumCaptureFusion checks the semantics of the numeric capture
// fusion (Issue #5 candidate 2): an element/property load in numeric
// expression mode is captured straight into a numeric tmp
// (getElemLocalNum / getElemNum / getPropNum), absorbing _toNum. The
// load and the later generic conversion must behave exactly as the
// unfused getElem/getProp + _toNum sequence: non-numeric values are
// converted by the arithmetic operator (valueOf called once, after the
// load), getters run, and exceptions propagate. Bodies run inside
// functions so the variables are real locals, and expressions use
// compound assignment / multi-operator trees so numeric mode applies.
func TestNumCaptureFusion(t *testing.T) {
	tests := []struct {
		name, body, want string
	}{
		{"string element", `var a=["3"]; var s=0; s += a[0] * 2; return s;`, "6"},
		{"bool element", `var a=[true]; var s=0; s += a[0] * 2; return s;`, "2"},
		{"null element", `var a=[null]; var s=0; s += a[0] * 2; return s;`, "0"},
		{"undefined element", `var a=[undefined]; var s=0; s += a[0] * 2; return "" + s;`, "NaN"},
		{"hole element", `var a=[]; a[3]=1; var s=0; s += a[0] * 2; return "" + s;`, "NaN"},
		{"infinity element", `var a=[Infinity]; var s=0; s += a[0] * 2; return "" + s;`, "Infinity"},
		{"nan element", `var a=[NaN]; var s=0; s += a[0] * 2; return "" + s;`, "NaN"},
		{"valueOf element once", `var calls=0; var a=[{valueOf:function(){calls++; return 3;}}]; var i=0; var s=0; s += a[i] * 2; return s + ":" + calls;`, "6:1"},
		{"valueOf order", `var log=""; var a=[{valueOf:function(){log+="v"; return 3;}}]; var o={get x(){ log+="g"; return a; }}; var i=0; var s=0; s += o.x[i] * 2; return s + ":" + log;`, "6:gv"},
		{"getter element", `var a={}; Object.defineProperty(a,"0",{get:function(){return "4";}}); var i=0; var s=0; s += a[i] * 2; return s;`, "8"},
		{"getter element throws", `var a={}; Object.defineProperty(a,"0",{get:function(){throw new Error("boom");}}); var i=0; var s=0; try { s += a[i] * 2; return "no-throw"; } catch(e) { return e.message; }`, "boom"},
		{"stack receiver element", `function mk(){ return ["5"]; } var i=0; var s=0; s += mk()[i] * 2; return s;`, "10"},
		{"string property", `var o={x:"3"}; var s=0; s += o.x * 2; return s;`, "6"},
		{"bool property", `var o={x:true}; var s=0; s += o.x * 2; return s;`, "2"},
		{"null property", `var o={x:null}; var s=0; s += o.x * 2; return s;`, "0"},
		{"valueOf property once", `var calls=0; var o={x:{valueOf:function(){calls++; return 4;}}}; var s=0; s += o.x * 2; return s + ":" + calls;`, "8:1"},
		{"getter property", `var o={}; Object.defineProperty(o,"x",{get:function(){return "4";}}); var s=0; s += o.x * 2; return s;`, "8"},
		{"getter property throws", `var o={}; Object.defineProperty(o,"x",{get:function(){throw new Error("pboom");}}); var s=0; try { s += o.x * 2; return "no-throw"; } catch(e) { return e.message; }`, "pboom"},
		{"undefined receiver element", `var a=undefined; var i=0; var s=0; try { s += a[i] * 2; return "no-throw"; } catch(e) { return e.constructor.name; }`, "TypeError"},
		{"undefined receiver property", `var o=undefined; var s=0; try { s += o.x * 2; return "no-throw"; } catch(e) { return e.constructor.name; }`, "TypeError"},
		{"call result", `function A(x){ return x * 3; } var s=0; s += A(2) * 2; return s;`, "12"},
		{"call result string", `function A(){ return "4"; } var s=0; s += A() * 2; return s;`, "8"},
		{"call result valueOf once", `var calls=0; function A(){ return {valueOf:function(){calls++; return 5;}}; } var s=0; s += A() * 2; return s + ":" + calls;`, "10:1"},
		{"native call result", `var s=0; s += Math.sqrt(16) * 2; return s;`, "8"},
		{"recursive call result", `function fib(n){ return n < 2 ? n : fib(n-1) + fib(n-2); } var s=0; s += fib(10) * 2; return s;`, "110"},
		{"call throws caught", `function A(){ throw new Error("cboom"); } var s=0; try { s += A() * 2; return "no-throw"; } catch(e) { return e.message + ":" + s; }`, "cboom:0"},
		{"call throws deep caught outside", `function B(){ throw new Error("deep"); } function A(){ return B() * 2; } var s=0; try { s += A() * 3; return "no-throw"; } catch(e) { return e.message; }`, "deep"},
		{"non-callable", `var A=42; var s=0; try { s += A() * 2; return "no-throw"; } catch(e) { return e.constructor.name; }`, "TypeError"},
		{"call result after catch reuse", `function A(){ return 3; } var s=0; try { throw new Error("x"); } catch(e) { s += A() * 2; } return s;`, "6"},
		{"async call result is promise", `async function A(){ return 3; } var s=0; var p = A(); return p instanceof Promise ? "promise" : "other";`, "promise"},
		{"let in numeric expr", `let x = 3; var s = 0; s += x * 2 + x; return s;`, "9"},
		{"const in numeric expr", `const x = 4; var s = 0; s += x * 2 + x; return s;`, "12"},
		{"block var numeric", `var x = 3; var s = 0; { s += x * 2 + x; } return s;`, "9"},
		{"for let numeric", `var s = 0; for (let i = 0; i < 3; i++) { s += i * 2 + i; } return s;`, "9"},
		{"closure arg capture", `function outer(a, b) { function inner() { return a * b + a; } return inner(); } return outer(3, 4);`, "15"},
		{"closure var capture numeric", `var x = 5; function inner() { var s = 0; s += x * 2; return s; } return inner();`, "10"},
		{"nested function element capture", `function outer() { var v = [7]; function inner() { var i = 0; var s = 0; s += v[i] * 3; return s; } return inner(); } return outer();`, "21"},
		{"capture in array literal arg", `function outer(a) { function inner() { var arr = [a * 2 + 1, 5]; return arr[0] * 100 + arr[1]; } return inner(); } return outer(3);`, "705"},
		{"capture in array literal call", `function A(x){ return x + 1; } var arr = [A(1) * 2 + 1, 5]; return arr[0] * 100 + arr[1];`, "505"},
		{"capture in array literal stack elem", `function mk(){ return [10]; } var i = 0; var arr = [mk()[i] * 2 + 1, 5]; return arr[0] * 100 + arr[1];`, "2105"},
		{"capture in array literal local elem", `var v = [10]; var i = 0; var arr = [v[i] * 2 + 1, 5]; return arr[0] * 100 + arr[1];`, "2105"},
		{"capture in array literal prop", `var o = {x: 3}; var arr = [o.x * 2 + 1, 5]; return arr[0] * 100 + arr[1];`, "705"},
		{"string concat preserved", `var a=["x"]; var i=0; var s=0; s += a[i] * 2 + 1; return "" + s;`, "NaN"},
		{"plus keeps string semantics", `var a=["3"]; var i=0; var r = (a[i] + 1) * 2; return r;`, "62"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := jswani.New()
			v, err := r.RunString("function f() { " + tt.body + " } f();")
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if got := v.String(); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
