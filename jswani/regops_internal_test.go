package jswani

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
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

// firstDiffLine returns the first line (1-based) at which a and b differ,
// with that line of each.
func firstDiffLine(a, b string) (int, string, string) {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < len(al) || i < len(bl); i++ {
		var x, y string
		if i < len(al) {
			x = al[i]
		}
		if i < len(bl) {
			y = bl[i]
		}
		if x != y {
			return i + 1, x, y
		}
	}
	return 0, "", ""
}

// Every script must behave identically with and without the fused
// instructions, including values, exceptions and their positions.
func TestRegOpsDifferential(t *testing.T) {
	// Operands cover ints, floats, -0, NaN, infinities, the int limits,
	// strings, booleans, nullish values, BigInt and an object with an
	// observable valueOf.
	operands := []string{"0", "-0", "1", "-1", "2", "7", "1.5", "-2.5", "NaN",
		"Infinity", "-Infinity", "9007199254740991", "-9007199254740991",
		"4294967296", `""`, `"3"`, `"a"`, "true", "false", "null", "undefined",
		"10n", `{valueOf: function () { log += "v"; return 3; }}`}
	values := "[" + strings.Join(operands, ", ") + "]"
	quoted, err := json.Marshal(operands)
	if err != nil {
		t.Fatal(err)
	}
	names := string(quoted)
	var scripts []string
	for _, op := range []string{"+", "-", "*", "%", "<", "<=", ">", ">=", "===", "!=="} {
		for _, decl := range []string{"var", "let"} {
			scripts = append(scripts, fmt.Sprintf(`
			var log = "";
			(function () {
				var vs = %s, names = %s;
				function show(r) { return Object.is(r, -0) ? "-0" : typeof r + " " + r; }
				function pushed(a, b) { return a %[3]s b; }
				function stored(a, b) { %[4]s x = 0; x = a %[3]s b; return x; }
				function konst(a) { return [a %[3]s 2, 2 %[3]s a, a %[3]s 1.5, a %[3]s "s"]; }
				function branch(a, b) { if (a %[3]s b) { return "T"; } return "F"; }
				function loop(a, b) { %[4]s n = 0; do { n++; } while (a %[3]s b && n < 3); return n; }
				var out = [];
				// One labelled line per call, so the first differing line
				// identifies the function and its operands.
				function attempt(f, i, j) {
					var label = f.name + "(" + names[i] + (j === undefined ? "" : ", " + names[j]) + "): ";
					try {
						var r = j === undefined ? f(vs[i]) : f(vs[i], vs[j]);
						out.push(label + (Array.isArray(r) ? r.map(show) : show(r)));
					} catch (e) { out.push(label + e.name + " " + e.message); }
				}
				for (var i = 0; i < vs.length; i++) {
					attempt(konst, i);
					for (var j = 0; j < vs.length; j++) {
						attempt(pushed, i, j);
						attempt(stored, i, j);
						attempt(branch, i, j);
						attempt(loop, i, j);
					}
				}
				return out.join("\n") + "\nvalueOf calls: " + log;
			})()`, values, names, op, decl))
		}
	}
	for _, decl := range []string{"var", "let"} {
		scripts = append(scripts, fmt.Sprintf(`
		var log = "";
		(function () {
			var vs = %s, names = %s;
			var out = [];
			for (var i = 0; i < vs.length; i++) {
				try {
					out.push("incdec(" + names[i] + "): " + (function (p) {
						%[3]s a = vs[i]; %[3]s b = vs[i];
						a++; b--; p++;
						return [String(a), typeof a, String(b), typeof b, String(p)];
					})(vs[i]));
				} catch (e) { out.push("incdec(" + names[i] + "): " + e.name + " " + e.message); }
			}
			return out.join("\n") + "\nvalueOf calls: " + log;
		})()`, values, names, decl))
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
		// Loop ends: break, continue, nesting, do-while, for(;;), and a
		// condition that leaves the fast path part way through.
		`(function () { var i = 0, r = []; while (i < 6) { i++; if (i === 2) continue; if (i === 5) break; r.push(i); } return r.join() + " " + i; })()`,
		`(function () { var r = []; for (var i = 0; i < 4; i++) { for (let j = 3; j > i; j--) { r.push(i + "" + j); } } return r.join(); })()`,
		`(function () { var i = 0; do { i++; } while (i !== 5); return i; })()`,
		`(function () { var i = 0; for (;;) { if (i >= 3) break; i++; } return i; })()`,
		`(function () { var log = "", n = 4; for (var i = 0; i < n; i++) { log += i + " "; if (i === 1) n = {valueOf: function () { log += "v "; return 3; }}; } return log; })()`,
		`(function () { var r = []; for (var i = 0; i < 6; i++) { r.push(typeof i + i); if (i === 2) i = 2.5; if (i > 4) i = "5"; } return r.join(); })()`,
		`(function () { var n = 0; for (var s = "a"; s !== "aaaa"; s = s + "a") { n++; } return n; })()`,
		`(function () { var i = 0; while (i < x) { i++; } let x = 3; })()`,
		`(function () { var r = 0; for (let i = 0; i < 3; i++) { r += (function () { return i; })(); } return r; })()`,
		// Direct eval keeps bindings dynamic.
		`(function () { var i = 0; eval("i++; i = i + 1"); return i; })()`,
	)

	for i, src := range scripts {
		off, on := regOpsRun(t, src, false), regOpsRun(t, src, true)
		if off != on {
			line, a, b := firstDiffLine(off, on)
			t.Errorf("script %d differs at line %d:\noff: %s\non:  %s\nscript:\n%s", i, line, a, b, src)
		}
	}
}

// A condition comparing a slot with an int constant (regCmpJumpK) and the
// fused call preamble behave as the plain instructions do, for every kind
// of value in the slot (Issue #90 round 24).
func TestRegOpsIntCompareAndCall(t *testing.T) {
	const values = `[0, -0, 1, 2, 3, -1, 1.5, 2.0, NaN, Infinity, -Infinity,
		9007199254740993, "", "2", "a", true, false, null, undefined, 2n,
		{valueOf: function () { log += "v"; return 2; }}]`
	var scripts []string
	for _, op := range []string{"<", "<=", ">", ">=", "===", "!=="} {
		for _, k := range []string{"0", "2", "-1"} {
			scripts = append(scripts, fmt.Sprintf(`
			var log = "";
			(function () {
				var vs = %s;
				function arg(a) { if (a %[2]s %[3]s) { return "T"; } return "F"; }
				function local(a) { var v = a; if (v %[2]s %[3]s) { return "T"; } return "F"; }
				function loop(a) { var v = a, n = 0; while (v %[2]s %[3]s && n < 3) { n++; } return n; }
				var out = [arg()];
				for (var i = 0; i < vs.length; i++) {
					[arg, local, loop].forEach(function (f) {
						try { out.push(i + " " + f.name + " " + f(vs[i])); }
						catch (e) { out.push(i + " " + f.name + " " + e.name); }
					});
				}
				return out.join("\n") + log;
			})()`, values, op, k))
		}
	}
	scripts = append(scripts,
		// The callee is read from an enclosing scope before it is assigned
		// (undefined) and before it is initialised (TDZ).
		`(function () { var r; function g() { return f(1); } try { r = g(); } catch (e) { r = e.name; } var f = function (x) { return x; }; return r + " " + g(); })()`,
		`(function () { var r; function g() { return f(1); } try { r = g(); } catch (e) { r = e.name; } let f = function (x) { return x; }; return r + " " + g(); })()`,
		`(function () { let f = function () { return typeof this; }; function g() { "use strict"; return f(); } return g(); })()`,
	)
	for i, src := range scripts {
		off, on := regOpsRun(t, src, false), regOpsRun(t, src, true)
		if off != on {
			line, a, b := firstDiffLine(off, on)
			t.Errorf("script %d differs at line %d:\noff: %s\non:  %s\nscript:\n%s", i, line, a, b, src)
		}
	}
}

func TestRegOpsCallPathEmitted(t *testing.T) {
	p, err := Compile("regops.js", `
	(function () {
		function fib(n) { if (n < 2) { return 1; } return fib(n - 2) + fib(n - 1); }
		var i = 0;
		while (i < 3) { i++; }
		return fib(i);
	})()`, false)
	if err != nil {
		t.Fatal(err)
	}
	var cmps, calls, loops int
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			if _, ok := ins.(*regCmpJumpK); ok {
				cmps++
			}
			if _, ok := ins.(*regUndefStash); ok {
				calls++
			}
			if _, ok := ins.(*regLoopJump); ok {
				loops++
			}
		}
	})
	// The loop's condition is a regCmpJumpK too, and its back edge must
	// still be threaded onto it.
	if cmps != 2 || calls != 3 || loops != 1 {
		t.Fatalf("regCmpJumpK=%d, regUndefStash=%d, regLoopJump=%d", cmps, calls, loops)
	}
}

// newCtx hands out stale frames, so saveCtx and the callers of newCtx must
// assign every field of context. Adding a field fails here until they do.
func TestContextFieldsAllSaved(t *testing.T) {
	if n := reflect.TypeOf(context{}).NumField(); n != 13 {
		t.Fatalf("context has %d fields: assign the new one in saveCtx (or in both newCtx callers), then update this count", n)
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
	var bin, stored, jumps, incs, loops, incLoops int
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
			if _, ok := ins.(*regCmpJumpK); ok {
				jumps++
			}
			if r, ok := ins.(*regIncDec); ok {
				incs++
				if r.loop != nil {
					incLoops++
				}
			}
			if _, ok := ins.(*regLoopJump); ok {
				loops++
			}
		}
	})
	if jumps != 3 || incs != 3 || stored < 1 || bin < 2 {
		t.Fatalf("regBin=%d (stored %d), regCmpJump=%d, regIncDec=%d", bin, stored, jumps, incs)
	}
	// Three back edges, plus the jump into the condition that the let loop
	// emits before its first test.
	if loops != 4 || incLoops != 3 {
		t.Fatalf("regLoopJump=%d, regIncDec with a loop condition=%d", loops, incLoops)
	}
}

// BenchmarkRegOpsCompile measures what the fusion pass adds to compilation,
// which the programs in benchmarks/ exclude by compiling before the timer.
// "short" is a RunString-style compile-and-run of a small script; "corpus"
// compiles every benchmark program.
func BenchmarkRegOpsCompile(b *testing.B) {
	const short = `(function () {
		var s = 0, t = "";
		for (var i = 0; i < 10; i++) { if (i % 2 === 0) { t = t + "x"; } s = s + i; }
		return s + t;
	})()`
	files, err := filepath.Glob("../benchmarks/*.js")
	if err != nil || len(files) == 0 {
		b.Fatalf("no benchmark programs: %v", err)
	}
	var corpus []string
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			b.Fatal(err)
		}
		corpus = append(corpus, string(src))
	}
	for _, on := range []bool{false, true} {
		name := map[bool]string{false: "off", true: "on"}[on]
		run := func(kind string, body func(b *testing.B)) {
			b.Run(kind+"/"+name, func(b *testing.B) {
				defer func(old bool) { enableRegOps = old }(enableRegOps)
				enableRegOps = on
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					body(b)
				}
			})
		}
		run("short", func(b *testing.B) {
			if _, err := New().RunString(short); err != nil {
				b.Fatal(err)
			}
		})
		run("corpus", func(b *testing.B) {
			for _, src := range corpus {
				if _, err := Compile("x.js", src, false); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
