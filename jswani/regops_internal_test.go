package jswani

import (
	"fmt"
	"testing"
)

// regOpsRun compiles and runs src with register-operand fusion switched
// on or off and returns a description of the outcome.
func regOpsRun(t *testing.T, src string, on bool) string {
	t.Helper()
	defer func(old bool) { enableRegOps = old }(enableRegOps)
	enableRegOps = on
	p, err := Compile("regops.js", src, false)
	if err != nil {
		t.Fatalf("compile (regOps=%v): %v", on, err)
	}
	v, err := New().RunProgram(p)
	if err != nil {
		return "error: " + err.Error()
	}
	return fmt.Sprintf("%s:%s", v.ExportType(), v.String())
}

// Every script must behave identically with and without the fused
// instructions, including values, exceptions and their positions.
func TestRegOpsDifferential(t *testing.T) {
	// Operands cover ints, floats, -0, NaN, infinities, the int limits,
	// strings, booleans, nullish values, BigInt and an object with an
	// observable valueOf.
	const values = `[0, -0, 1, -1, 2, 7, 1.5, -2.5, NaN, Infinity, -Infinity,
		9007199254740991, -9007199254740991, 4294967296, "", "3", "a", true,
		false, null, undefined, 10n, {valueOf: function () { log += "v"; return 3; }}]`

	var scripts []string
	for _, op := range []string{"+", "-", "*", "%", "<", "<=", ">", ">=", "===", "!=="} {
		for _, decl := range []string{"var", "let"} {
			scripts = append(scripts, fmt.Sprintf(`
			var log = "";
			(function () {
				var vs = %s;
				function show(r) { return Object.is(r, -0) ? "-0" : typeof r + " " + r; }
				function pushed(a, b) { return a %[2]s b; }
				function stored(a, b) { %[3]s x = 0; x = a %[2]s b; return x; }
				function konst(a) { return [a %[2]s 2, 2 %[2]s a, a %[2]s 1.5, a %[2]s "s"]; }
				function branch(a, b) { if (a %[2]s b) { return "T"; } return "F"; }
				function loop(a, b) { %[3]s n = 0; do { n++; } while (a %[2]s b && n < 3); return n; }
				var out = [];
				function attempt(f, a, b) {
					try { var r = f(a, b); out.push(Array.isArray(r) ? r.map(show) : show(r)); }
					catch (e) { out.push(e.name + " " + e.message); }
				}
				for (var i = 0; i < vs.length; i++) {
					attempt(konst, vs[i]);
					for (var j = 0; j < vs.length; j++) {
						attempt(pushed, vs[i], vs[j]);
						attempt(stored, vs[i], vs[j]);
						attempt(branch, vs[i], vs[j]);
						attempt(loop, vs[i], vs[j]);
					}
				}
				return out.join(";") + log;
			})()`, values, op, decl))
		}
	}
	for _, decl := range []string{"var", "let"} {
		scripts = append(scripts, fmt.Sprintf(`
		var log = "";
		(function () {
			var vs = %s;
			var out = [];
			for (var i = 0; i < vs.length; i++) {
				try {
					out.push((function (p) {
						%[2]s a = vs[i]; %[2]s b = vs[i];
						a++; b--; p++;
						return [String(a), typeof a, String(b), typeof b, String(p)];
					})(vs[i]));
				} catch (e) { out.push(e.name + " " + e.message); }
			}
			return out.join(";") + log;
		})()`, values, decl))
	}
	scripts = append(scripts,
		// TDZ: every operand position and every store form.
		`(function () { return x + 1; let x = 2; })()`,
		`(function () { var a = 1; return a < x; let x = 2; })()`,
		`(function () { var a = 1; if (x < a) {} let x = 2; })()`,
		`(function () { var a = 1; x = a + 1; let x; })()`,
		`(function () { x++; let x = 2; })()`,
		`(function () { var r = []; try { x--; } catch (e) { r.push(e.name); } let x = 2; return r.join(); })()`,
		// const bindings still reject assignment.
		`(function () { const c = 1; var a = 2; c = a + 1; })()`,
		`(function () { const c = 1; c++; })()`,
		// Missing and extra arguments.
		`(function () { function f(a, b) { b++; return [a + b, b, a < b]; } return String([f(1), f(1, 2, 3)]); })()`,
		// Evaluation order around calls is untouched.
		`(function () { var a = 1; function f() { a = 10; return 1; } return [a + f(), f() + a].join(); })()`,
		// Arguments kept in the stash (loadStack1 forms).
		`(function () { function f(p) { var i = 0, s = 0; while (i < 5) { s = s + i; i++; } return function () { return p; }() + s; } return f(1); })()`,
		// Generators resume inside fused loops.
		`(function () { function* g(n) { for (let i = 0; i < n; i++) { yield i * 2; } } var s = []; for (var v of g(4)) s.push(v); return s.join(); })()`,
		// Direct eval keeps bindings dynamic.
		`(function () { var i = 0; eval("i++; i = i + 1"); return i; })()`,
	)

	for i, src := range scripts {
		off, on := regOpsRun(t, src, false), regOpsRun(t, src, true)
		if off != on {
			t.Errorf("script %d differs:\n%s\noff: %.400s\non:  %.400s", i, src, off, on)
		}
	}
}

// The fused instructions must actually be selected, in nested functions
// too (Issue #34 measured a new path that never ran).
func TestRegOpsEmitted(t *testing.T) {
	p, err := Compile("regops.js", `
	(function () {
		function f(n) {
			var s = 0;
			for (var i = 0; i < n; i++) { s = s + i; }
			for (let j = 0; j < n; j++) { s = s - 1; }
			var t = "";
			for (var k = 0; k < n; k++) { t = t + "x"; }
			return [n + s, t];
		}
		class C { m(a) { return a * 2; } }
		return f(3) + new C().m(1);
	})()`, false)
	if err != nil {
		t.Fatal(err)
	}
	var bin, stored, jumps, incs int
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			if b, ok := ins.(*regBin); ok {
				bin++
				if b.store {
					stored++
				}
			}
			if _, ok := ins.(*regCmpJump); ok {
				jumps++
			}
			if _, ok := ins.(*regIncDec); ok {
				incs++
			}
		}
	})
	if jumps != 3 || incs != 3 || stored < 1 || bin < 2 {
		t.Fatalf("regBin=%d (stored %d), regCmpJump=%d, regIncDec=%d", bin, stored, jumps, incs)
	}
}
