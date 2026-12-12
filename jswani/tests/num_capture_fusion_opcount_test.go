//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestNumCaptureFusionOpCounts proves the numeric capture instructions
// actually execute and absorb _toNum in a SpectralNorm/NBody-like loop:
// element loads (local receiver+index), stack-receiver element loads and
// property loads inside numeric expressions.
//
// Run with: go test -tags jswani_opcount -run TestNumCaptureFusionOpCounts ./jswani/tests/
func TestNumCaptureFusionOpCounts(t *testing.T) {
	r := jswani.New()
	jswani.ResetOpCounts()
	_, err := r.RunString(`
		function A(x) { return x + 1; }
		function B(a, b) { return a * b + a - b; }
		B(3, 4);
		function work(n) {
			var v = [], o = {x: 2}, i, s = 0;
			for (i = 0; i < n; i++) { v[i] = i; }
			for (i = 0; i < n; i++) { s += v[i] * o.x + A(i) * v[i]; }
			return s;
		}
		work(100);
	`)
	if err != nil {
		t.Fatal(err)
	}
	counts := jswani.OpCounts()
	if counts["jswani.getElemLocalNum"] == 0 {
		t.Errorf("getElemLocalNum never executed; counts=%v", counts)
	}
	if counts["jswani.getPropNum"] == 0 {
		t.Errorf("getPropNum never executed; counts=%v", counts)
	}
	if counts["jswani.callNum"] == 0 {
		t.Errorf("callNum never executed; counts=%v", counts)
	}
	if counts["jswani.captureNum"] == 0 {
		t.Errorf("captureNum never executed; counts=%v", counts)
	}
	// Every numeric-mode leaf in this script is a fused capture, so no
	// standalone _toNum may execute at all.
	if counts["jswani._toNum"] != 0 {
		t.Errorf("_toNum=%d, want 0 (all numeric leaves fused); counts=%v", counts["jswani._toNum"], counts)
	}
}
