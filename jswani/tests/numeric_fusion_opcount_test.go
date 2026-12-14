//go:build jswani_opcount

package tests

import (
	"strings"
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestNumericFusionOpCounts proves the fused instructions actually
// execute (Issue #52, the lesson of #34: equivalence tests alone do
// not show the new path is taken). It runs a Mandelbrot-shaped loop
// built from function-local vars and checks the op counters: _nOp3
// and _nCmp3 must fire, and they must have absorbed most of the
// loadNumSlot/storeNumSlot traffic the unfused code would produce.
//
// Run with: go test -tags jswani_opcount -run TestNumericFusionOpCounts ./jswani/tests/
func TestNumericFusionOpCounts(t *testing.T) {
	r := jswani.New()
	jswani.ResetOpCounts()
	_, err := r.RunString(`
		function esc(cr, ci) {
			var zr = 0, zi = 0, n = 0, lim = 4.0;
			while (zr*zr + zi*zi <= lim && n < 50) {
				var tr = zr*zr - zi*zi + cr;
				zi = 2*zr*zi + ci;
				zr = tr;
				n++;
			}
			return n;
		}
		var total = 0;
		for (var i = 0; i < 20; i++) {
			total += esc(-0.5, 0.1);
		}
		// Single-operator expressions intentionally keep exercising the legacy
		// fused instructions even when larger trees become numeric blocks.
		function smallStep(x, n) {
			var value=x, limit=n;
			while (value*value<limit) {value=value*1.1;}
			return value;
		}
		total+=smallStep(1,4);
		total;
	`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	counts := jswani.OpCounts()
	// _nOp3/_nCmp3 run as their specialised forms (_nOp3AddSST and so
	// on, Issue #90 round 23), so count every type with the prefix.
	var nOp3, nCmp3 uint64
	for name, n := range counts {
		switch {
		case strings.HasPrefix(name, "jswani._nOp3"):
			nOp3 += n
		case strings.HasPrefix(name, "jswani._nCmp3"):
			nCmp3 += n
		}
	}
	loads := counts["jswani.loadNumSlot"]
	stores := counts["jswani.storeNumSlot"]
	t.Logf("_nOp3=%d _nCmp3=%d loadNumSlot=%d storeNumSlot=%d", nOp3, nCmp3, loads, stores)
	if nOp3 == 0 {
		t.Fatal("_nOp3 never executed: numeric fusion is not in effect")
	}
	if nCmp3 == 0 {
		t.Fatal("_nCmp3 never executed: fused comparison is not in effect")
	}
	// Each esc() call runs the inner loop 50 times (the point is
	// inside the Mandelbrot set), and every iteration fuses several
	// sequences, so fused ops must outnumber the remaining slot loads.
	if nOp3 <= loads {
		t.Fatalf("fused ops (%d) did not absorb the loadNumSlot traffic (%d)", nOp3, loads)
	}
}
