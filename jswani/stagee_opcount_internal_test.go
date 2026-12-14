//go:build jswani_opcount

package jswani

import (
	"os"
	"testing"
)

func TestStageEMandelbrot(t *testing.T) {
	// Isolate Stage E from the newer whole-expression numeric block pass.
	oldBlocks := enableNumericBlocks
	enableNumericBlocks = false
	t.Cleanup(func() { enableNumericBlocks = oldBlocks })
	setStageEMode(t, false, true)
	src, err := os.ReadFile("../benchmarks/mandelbrot.js")
	if err != nil {
		t.Fatal(err)
	}
	total := [2]uint64{}
	for i, stageE := range []bool{false, true} {
		enableStageE = stageE
		prog := MustCompile("mandelbrot.js", string(src), false)
		if n, _ := stageECompiled(prog); (n > 0) != stageE {
			t.Fatalf("stage E=%v: unexpected immediate op count %d", stageE, n)
		}
		ResetOpCounts()
		t.Cleanup(ResetOpCounts)
		vm := New()
		if _, err := vm.RunProgram(prog); err != nil {
			t.Fatal(err)
		}
		if got := vm.Get("__result").String(); got != "mandelbrot(400) checksum = 274590562" {
			t.Fatal(got)
		}

		counts := OpCounts()
		for _, n := range counts {
			total[i] += n
		}
		if got := counts["jswani.stageEImmediate"]; (got > 0) != stageE {
			t.Fatalf("stage E=%v executed immediate ops: %d", stageE, got)
		}
		t.Logf("stage E=%v: %d instructions, %d stage E ops", stageE, total[i], counts["jswani.stageEImmediate"])
	}
	if total[1] >= total[0] {
		t.Fatalf("Stage E did not reduce Mandelbrot dispatches: %d -> %d", total[0], total[1])
	}
}
