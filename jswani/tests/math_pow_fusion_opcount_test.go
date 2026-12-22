//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestMathPowFusionOpCount proves the stackMathCall fusion actually
// fires for a Math call whose argument is `slot - c` in its generic
// loadSlotBoxed/loadVal/_sub form (Issue #206 stage 1b). The snippet
// is the full PartialSums body: in a smaller function the compiler
// emits `k - 1` as a regBin, which the older absorption already
// handled, so it would not exercise the new path. The fused calls
// are counted by MathCallCount; the unfused sequence would run the
// generic call path instead. This also guards the slot-count
// accounting of the three-instruction argument absorption, which a
// purely semantic test cannot detect (a miscount silently disables
// the fusion and the results stay correct).
//
// Run with: go test -tags jswani_opcount -run TestMathPowFusionOpCount ./jswani/tests/
func TestMathPowFusionOpCount(t *testing.T) {
	r := jswani.New()
	before := jswani.MathCallCount()
	_, err := r.RunString(`
function partial(n) {
	var a1 = 0.0; var a2 = 0.0; var a3 = 0.0; var a4 = 0.0; var a5 = 0.0;
	var a6 = 0.0; var a7 = 0.0; var a8 = 0.0; var a9 = 0.0;
	var twothirds = 2.0 / 3.0;
	var alt = -1.0;
	for (var k = 1; k <= n; k++) {
		var k2 = k * k;
		var k3 = k2 * k;
		var sk = Math.sin(k);
		var ck = Math.cos(k);
		alt = -alt;
		a1 += Math.pow(twothirds, k - 1);
		a2 += 1.0 / Math.sqrt(k);
		a3 += 1.0 / (k * (k + 1.0));
		a4 += 1.0 / (k3 * sk * sk);
		a5 += 1.0 / (k3 * ck * ck);
		a6 += 1.0 / k;
		a7 += 1.0 / k2;
		a8 += alt / (2.0 * k - 1.0);
		a9 += alt / k;
	}
	return a1;
}
partial(50);
`)
	if err != nil {
		t.Fatal(err)
	}
	// 4 fused Math calls per iteration (sin, cos, pow, sqrt) over 50
	// iterations, minus one generic warmup call per call site while
	// its global-load cache is cold: 4*50 - 4 = 196.
	if n := jswani.MathCallCount() - before; n != 196 {
		t.Fatalf("MathCallCount delta = %d, want 196 (4 fused Math calls per iteration after warmup)", n)
	}
}
