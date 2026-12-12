//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestElemLocalFusionOpCounts proves the fused element instructions
// actually execute (equivalence tests alone do not show the new path is
// taken). A function-local loop reads and writes a[i] with both a and i
// plain locals; getElemLocal/setElemLocal must fire and absorb the
// unfused _getElem/_setElem traffic.
//
// Run with: go test -tags jswani_opcount -run TestElemLocalFusionOpCounts ./jswani/tests/
func TestElemLocalFusionOpCounts(t *testing.T) {
	r := jswani.New()
	jswani.ResetOpCounts()
	_, err := r.RunString(`
		function work(n) {
			var a = [], i, s = 0;
			for (i = 0; i < n; i++) { a[i] = i; }
			for (i = 0; i < n; i++) { a[i] = a[i] + 1; }
			for (i = 0; i < n; i++) { s += a[i]; }
			return s;
		}
		work(1000);
	`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	counts := jswani.OpCounts()
	gets := counts["jswani.getElemLocal"]
	sets := counts["jswani.setElemLocal"]
	unfusedGets := counts["jswani._getElem"]
	unfusedSets := counts["jswani._setElem"] + counts["jswani._setElemP"] +
		counts["jswani._setElemStrict"] + counts["jswani._setElemStrictP"]
	t.Logf("getElemLocal=%d setElemLocal=%d _getElem=%d _setElem*=%d", gets, sets, unfusedGets, unfusedSets)
	if gets == 0 {
		t.Fatal("getElemLocal never executed: element fusion is not in effect")
	}
	if sets == 0 {
		t.Fatal("setElemLocal never executed: element fusion is not in effect")
	}
	if unfusedGets != 0 {
		t.Fatalf("unfused _getElem executed %d times; all reads in this program should fuse", unfusedGets)
	}
	// The middle loop's value is a binary expression (a[i] + 1): it stays
	// on the generic sequence because a binary value may run user code
	// (valueOf) that reassigns the index (see fusionSafeValue). Only the
	// first loop's identifier value fuses, so both counters must be 1000.
	if sets != 1000 {
		t.Fatalf("setElemLocal = %d, want 1000 (identifier-value loop only)", sets)
	}
	if unfusedSets != 1000 {
		t.Fatalf("generic _setElem* = %d, want 1000 (binary-value loop only)", unfusedSets)
	}
}
