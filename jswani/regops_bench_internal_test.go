package jswani

import "testing"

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
