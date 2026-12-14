//go:build jswani_opcount

package jswani

import (
	"os"
	"testing"
)

func TestNumericBlockCounts(t *testing.T) {
	old := enableNumericBlocks
	defer func() { enableNumericBlocks = old; ResetOpCounts() }()
	for _, name := range []string{"mandelbrot", "partial-sums", "n-body"} {
		src, err := os.ReadFile("../benchmarks/" + name + ".js")
		if err != nil {
			t.Fatal(err)
		}
		var want string
		for _, on := range []bool{false, true} {
			enableNumericBlocks = on
			p := MustCompile(name+".js", string(src), false)
			r := New()
			ResetOpCounts()
			if _, err := r.RunProgram(p); err != nil {
				t.Fatal(err)
			}
			got := r.Get("__result").String()
			if on {
				if got != want {
					t.Fatal("result differs")
				}
			} else {
				want = got
			}
			var total uint64
			counts := OpCounts()
			for _, n := range counts {
				total += n
			}
			if on && counts["jswani.numericBlock"] == 0 {
				t.Fatal("no blocks executed")
			}
			t.Logf("%s on=%v total=%d numericBlock=%d", name, on, total, counts["jswani.numericBlock"])
		}
	}
}
