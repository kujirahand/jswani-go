//go:build jswani_opcount

package jswani

import (
	"os"
	"testing"
)

func TestIssue91P0Counts(t *testing.T) {
	defer ResetOpCounts()
	for _, c := range []struct {
		name, file string
		build      func(bool) (*Program, *p0Frame, int)
	}{
		{"Mandelbrot", "mandelbrot.js", p0Mandelbrot}, {"NSieve", "nsieve.js", p0NSieve},
	} {
		src, err := os.ReadFile("../benchmarks/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		for _, mode := range []string{"Current", "Value", "Raw"} {
			ResetOpCounts()
			r := New()
			if mode == "Current" {
				p := MustCompile(c.file, string(src), false)
				if _, err := r.RunProgram(p); err != nil {
					t.Fatal(err)
				}
			} else {
				p, _, _ := c.build(mode == "Raw")
				r.vm.prg = p
				r.vm.pc = 0
				r.vm.run()
			}
			var total uint64
			for _, n := range OpCounts() {
				total += n
			}
			t.Logf("%s/%s instructions=%d", c.name, mode, total)
		}
	}
}
