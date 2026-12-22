package tests

import (
	"fmt"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// evalJS runs src and converts a Go panic into an error so that a crashing
// shape is reported as a test failure instead of killing the test binary.
func evalJS(r *jswani.Runtime, src string) (val jswani.Value, err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("panic: %v", rec)
		}
	}()
	return r.RunString(src)
}

// Issue #203: an arrow function has no own "arguments" binding; the name
// must resolve to the arguments object of the nearest enclosing non-arrow
// function. Before the fix this was shape-dependent: undefined in some
// shapes, a runtime panic in others, and the arrow's own empty arguments
// object in doubly nested arrows.
func TestArrowArgumentsResolution(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want interface{} // int64 or string or bool, compared via Export()
	}{
		{
			name: "single arrow reads enclosing length",
			src:  `function outer() { const f = () => arguments.length; return f(); } outer(1, 2);`,
			want: int64(2),
		},
		{
			name: "typeof arguments in arrow (was panic)",
			src:  `function outer() { const f = () => typeof arguments; return f(); } outer(1);`,
			want: "object",
		},
		{
			name: "doubly nested arrow reads enclosing length",
			src:  `function outer() { const g = () => () => arguments.length; return g()(); } outer(1, 2, 3);`,
			want: int64(3),
		},
		{
			name: "triply nested arrow",
			src:  `function outer() { const g = () => () => () => arguments[1]; return g()()(); } outer("a", "b");`,
			want: "b",
		},
		{
			name: "arrow via call",
			src:  `function outer() { const f = () => arguments.length; return f.call(null); } outer(1, 2);`,
			want: int64(2),
		},
		{
			name: "arrow via apply",
			src:  `function outer() { const f = () => arguments.length; return f.apply(null, []); } outer(1, 2, 3, 4);`,
			want: int64(4),
		},
		{
			name: "arrow identity with enclosing arguments",
			src:  `function outer() { const f = () => arguments; return f() === arguments; } outer(1);`,
			want: true,
		},
		{
			name: "arrow in method",
			src:  `const o = { m(a, b) { const f = () => arguments.length; return f(); } }; o.m(1, 2);`,
			want: int64(2),
		},
		{
			name: "arrow in class method",
			src:  `class C { m() { const f = () => arguments.length; return f(); } } new C().m(1, 2, 3);`,
			want: int64(3),
		},
		{
			name: "arrow in getter-free object method via callback",
			src:  `function invoke(cb) { return cb("x", "y"); } invoke(function() { const f = () => arguments.length; return f(); });`,
			want: int64(2),
		},
		{
			name: "normal function nested in arrow keeps own arguments",
			src:  `function outer() { const f = () => { function inner() { return arguments.length; } return inner(9, 9, 9, 9); }; return f(); } outer(1);`,
			want: int64(4),
		},
		{
			name: "arrow nested in normal function nested in arrow",
			src:  `function outer() { const a = () => { function mid() { const b = () => arguments.length; return b(); } return mid(7, 8); }; return a(); } outer(1, 2, 3);`,
			want: int64(2),
		},
		{
			name: "arrow parameter named arguments shadows",
			src:  `function outer() { const f = (arguments) => arguments; return f(42); } outer(1);`,
			want: int64(42),
		},
		{
			name: "arrow returned and called later",
			src:  `function outer() { return () => arguments.length; } const g = outer(1, 2); g();`,
			want: int64(2),
		},
		{
			name: "arrow arguments element access",
			src:  `function outer() { const f = () => arguments[0] + arguments[1]; return f(); } outer(10, 20);`,
			want: int64(30),
		},
		{
			name: "arrow in default parameter of normal function",
			src:  `function outer(a, b = (() => arguments.length)()) { return b; } outer(1, undefined);`,
			want: int64(2),
		},
		{
			name: "plain function arguments unaffected",
			src:  `function outer() { return arguments.length; } outer(1, 2, 3);`,
			want: int64(3),
		},
		{
			name: "outer uses arguments directly and arrow too",
			src:  `function outer() { const direct = arguments.length; const f = () => arguments.length; return direct * 10 + f(); } outer(1, 2);`,
			want: int64(22),
		},
		{
			name: "arrow in block scope",
			src:  `function outer() { let r; { const f = () => arguments.length; r = f(); } return r; } outer(1, 2, 3);`,
			want: int64(3),
		},
		{
			name: "arrow in async function",
			src:  `async function outer() { const f = () => arguments.length; return f(); } outer(1, 2).then ? "skip" : "skip";`,
			want: "skip",
		},
		{
			name: "async function arrow arguments value",
			src:  `let out; async function outer() { const f = () => arguments.length; out = f(); } outer(1, 2, 3); out;`,
			want: int64(3),
		},
		{
			name: "arrow in generator function",
			src:  `function* outer() { const f = () => arguments.length; yield f(); } outer(1, 2).next().value;`,
			want: int64(2),
		},
		{
			name: "arrow does not see arguments of sibling call frame",
			src:  `function outer() { const f = () => arguments.length; return f(); } function other() { return outer(1); } other(1, 2, 3, 4, 5);`,
			want: int64(1),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := jswani.New()
			v, err := evalJS(r, c.src)
			if err != nil {
				t.Fatalf("eval: %v", err)
			}
			if got := v.Export(); got != c.want {
				t.Errorf("got %#v (%T), want %#v (%T)", got, got, c.want, c.want)
			}
		})
	}
}

// The WPT shape from asagao-browser: a normal-function callback receives two
// arguments, and a step callback written as an arrow reads them.
func TestArrowArgumentsWPTShape(t *testing.T) {
	r := jswani.New()
	v, err := evalJS(r, `
		function step(fn) { return fn(); }
		function callback(records, observer) {
			return step(() => arguments.length);
		}
		callback([], {});
	`)
	if err != nil {
		t.Fatalf("eval: %v", err)
	}
	if got := v.Export(); got != int64(2) {
		t.Errorf("got %#v, want 2", got)
	}
}
