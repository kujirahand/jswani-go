package jswani

import (
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkRegOpsLoopEnd runs a loop whose condition stays on the fast path
// ("number") and one that never can ("boolean": `i < true`), so the cost of
// the fallback through regLoopJump is measured too (review of PR #93).
func BenchmarkRegOpsLoopEnd(b *testing.B) {
	for _, c := range []struct{ name, n string }{{"number", "1"}, {"boolean", "true"}} {
		src := `(function (p, n) {
			var i = p;
			for (; i < n; i--) {
				if (i === -500000) break;
			}
			return i;
		})(0, ` + c.n + `)`
		b.Run(c.name, func(b *testing.B) {
			p, err := Compile("loop.js", src, false)
			if err != nil {
				b.Fatal(err)
			}
			r := New()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := r.RunProgram(p); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkNumSpec compares the specialised numeric instructions with the
// generic ones (Issue #90 round 23). "float" stays on the fast path.
// "mixed" has numeric-string operands, so x * y and y / x fall back but
// the operations on their numeric results stay on the fast path.
// "fallback" (s = x * y * y) reads a string in both of its operations, so
// every specialised instruction falls back (review of PR #94). "compile"
// compiles every benchmark program.
func BenchmarkNumSpec(b *testing.B) {
	loopExpr := func(expr, x, y string) string {
		return `(function (x0, y0) {
			var x = x0, y = y0, s = 0;
			for (var i = 0; i < 100000; i++) { s = ` + expr + `; }
			return s;
		})(` + x + `, ` + y + `)`
	}
	loop := func(x, y string) string { return loopExpr("x * y + s * 0.5 - y / x", x, y) }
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
	cases := []struct {
		name string
		run  func(b *testing.B) func()
	}{
		{"float", func(b *testing.B) func() { return runCompiled(b, loop("1.5", "2.25")) }},
		{"mixed", func(b *testing.B) func() { return runCompiled(b, loop(`"1.5"`, `"2.25"`)) }},
		{"fallback", func(b *testing.B) func() { return runCompiled(b, loopExpr("x * y * y", `"1.5"`, `"2.25"`)) }},
		{"compile", func(b *testing.B) func() {
			return func() {
				for _, src := range corpus {
					if _, err := Compile("x.js", src, false); err != nil {
						b.Fatal(err)
					}
				}
			}
		}},
	}
	for _, c := range cases {
		for _, on := range []bool{false, true} {
			b.Run(c.name+"/"+map[bool]string{false: "off", true: "on"}[on], func(b *testing.B) {
				defer func(old bool) { enableNumSpecialize = old }(enableNumSpecialize)
				enableNumSpecialize = on
				f := c.run(b)
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					f()
				}
			})
		}
	}
}

// runCompiled compiles src once and returns a function that runs it.
func runCompiled(b *testing.B, src string) func() {
	p, err := Compile("bench.js", src, false)
	if err != nil {
		b.Fatal(err)
	}
	r := New()
	return func() {
		if _, err := r.RunProgram(p); err != nil {
			b.Fatal(err)
		}
	}
}
