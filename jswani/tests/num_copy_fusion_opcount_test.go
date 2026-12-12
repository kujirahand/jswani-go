//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestNumCopyFusionOpCounts proves numeric local-variable copies execute as
// copyNumSlot instructions in a Mandelbrot-like inner loop.
//
// Run with: go test -tags jswani_opcount -run TestNumCopyFusionOpCounts ./jswani/tests/
func TestNumCopyFusionOpCounts(t *testing.T) {
	r := jswani.New()
	jswani.ResetOpCounts()
	_, err := r.RunString(`
		function mandelbrot(n) {
			var zr = 0, zi = 0, cr = -0.5, ci = 0.1, i = 0;
			while (i < n) {
				var tr = zr*zr - zi*zi + cr;
				var ti = 2*zr*zi + ci;
				zr = tr;
				zi = ti;
				i++;
			}
			return zr + zi;
		}
		mandelbrot(100);
	`)
	if err != nil {
		t.Fatal(err)
	}
	counts := jswani.OpCounts()
	if counts["jswani.copyNumSlot"] == 0 {
		t.Errorf("copyNumSlot never executed; counts=%v", counts)
	}
	// Every plain numeric local-variable copy in this script is fused.
	if counts["jswani.storeNumSlot"] != 0 {
		t.Errorf("storeNumSlot=%d, want 0 (all copies fused); counts=%v", counts["jswani.storeNumSlot"], counts)
	}
}
