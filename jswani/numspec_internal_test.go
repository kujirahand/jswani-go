package jswani

import (
	"fmt"
	"strings"
	"testing"
)

func numSpecRun(t *testing.T, src string, on bool) string {
	t.Helper()
	defer func(old bool) { enableNumSpecialize = old }(enableNumSpecialize)
	enableNumSpecialize = on
	p, err := Compile("numspec.js", src, false)
	if err != nil {
		t.Fatalf("compile (numSpecialize=%v): %v", on, err)
	}
	v, err := New().RunProgram(p)
	if err != nil {
		return "error: " + err.Error()
	}
	return fmt.Sprintf("%s:%s", v.ExportType(), v.String())
}

// Every script must behave identically with and without the specialised
// numeric instructions (Issue #90 round 23).
func TestNumSpecDifferential(t *testing.T) {
	operands := []string{"0", "-0", "1", "-1", "2.5", "-3.75", "1e308", "-1e308",
		"5e-324", "NaN", "Infinity", "-Infinity", "9007199254740993", `""`, `"4"`,
		`"x"`, "true", "null", "undefined", "10n",
		`{valueOf: function () { log += "v"; return 3; }}`}
	var scripts []string
	for _, a := range operands {
		for _, b := range operands {
			// The numeric expression compiler needs two or more arithmetic
			// operators and var locals; the shapes cover every operand
			// kind (tmp/slot), destination (tmp/slot/slot+push), operator,
			// comparison and constant.
			scripts = append(scripts, fmt.Sprintf(`
			var log = "";
			(function () {
				function show(r) { return Object.is(r, -0) ? "-0" : typeof r + " " + r; }
				function f(a, b) {
					var x = a, y = b, z, w, out = [];
					z = x * y + x;           out.push(show(z));
					z = x * y - y * x;       out.push(show(z));
					w = (x + y) * (x - y);   out.push(show(w));
					w = x / y + y / x;       out.push(show(w));
					z = x * x * y;           out.push(show(z));
					out.push(show((w = x + y * 2) + 0.5));
					z = x - 1.5 * y + 3;     out.push(show(z));
					out.push(x * y < x + y, x + y <= x * y, x * 2 > y - 1, x - y >= y * x);
					var n = 0;
					while (x * x + y * y <= 4.0 && n < 3) { var t = x * x - y * y + 0.25; y = 2 * x * y + 0.5; x = t; n++; }
					out.push(n, show(x), show(y));
					return out.join(",");
				}
				try { return f(%s, %s) + " " + log; } catch (e) { return e.name + ": " + e.message + " " + log; }
			})()`, a, b))
		}
	}
	scripts = append(scripts,
		// An uninitialised numeric slot reads as undefined.
		`(function () { var r = [], i; for (i = 0; i < 2; i++) { var q; r.push(q * 2 + 1); q = i * 3 + 0.5; } return r.join(); })()`,
		// Recursion and closures keep separate numeric slots.
		`(function () { function g(n) { var a = n * 1.5 + 0.25; if (n > 0) { a = a + g(n - 1) * 0.5; } return a * 2 - n; } return g(5); })()`,
		// Generators suspend inside numeric code.
		`(function () { function* g() { var x = 0.5; for (var i = 0; i < 3; i++) { x = x * 2 + 0.25; yield x * x - 1; } } return [...g()].join(); })()`,
	)
	for i, src := range scripts {
		off, on := numSpecRun(t, src, false), numSpecRun(t, src, true)
		if off != on {
			t.Errorf("script %d differs:\noff: %s\non:  %s\nscript:\n%s", i, off, on, src)
		}
	}
}

// The specialised instructions must actually be selected.
func TestNumSpecEmitted(t *testing.T) {
	p, err := Compile("numspec.js", `
	(function () {
		function esc(cr, ci) {
			var zr = 0, zi = 0, n = 0;
			while (zr * zr + zi * zi <= 4.0 && n < 50) {
				var tr = zr * zr - zi * zi + cr;
				zi = 2 * zr * zi + ci;
				zr = tr;
				n++;
			}
			if (zi * 2 < zr) { n = n + 0.5; }
			return n;
		}
		return esc(-0.5, 0.1);
	})()`, false)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	p.walkPrograms(func(q *Program) {
		for _, ins := range q.code {
			name := fmt.Sprintf("%T", ins)
			if strings.Contains(name, "_nOp3") || strings.Contains(name, "_nCmp3") || strings.Contains(name, "_nConstSkip") {
				seen[name]++
			}
		}
	})
	if seen["jswani._nOp3"] != 0 || seen["jswani._nCmp3"] != 0 {
		t.Fatalf("generic forms left: %v", seen)
	}
	var ops, cmps, consts int
	for name, n := range seen {
		switch {
		case strings.HasPrefix(name, "*jswani._nOp3"):
			ops += n
		case strings.HasPrefix(name, "*jswani._nCmp3"):
			cmps += n
		case name == "*jswani._nConstSkip":
			consts += n
		}
	}
	if ops < 3 || cmps < 1 || consts < 1 {
		t.Fatalf("specialised forms: %v", seen)
	}
}
