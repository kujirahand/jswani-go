//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestElemCopyFusionOpCounts proves the elemCopy fusion executes for the
// three copy shapes (src[i] via getElemLocal, src[i + 1] and src[k - i] via
// regGetElem). The fill loops store identifiers/literals, which compile to
// setElemLocal, so every setElemP-family execution in the program would
// have to come from a copy statement. k is a parameter so that the
// k - i index stays on the generic register path (a local k = n - 1
// would be numeric-slotted and the source read would not form a
// regGetElem at all).
//
// Run with: go test -tags jswani_opcount -run TestElemCopyFusionOpCounts ./jswani/tests/
func TestElemCopyFusionOpCounts(t *testing.T) {
	const n = 1000
	r := jswani.New()
	jswani.ResetOpCounts()
	_, err := r.RunString(`
		function work(n, k) {
			var a = [], b = [], i;
			for (i = 0; i < n; i++) { a[i] = i; }
			for (i = 0; i < n; i++) { b[i] = 0; }
			for (i = 0; i < n; i++) { b[i] = a[i]; }
			for (i = 0; i < n - 1; i++) { b[i] = a[i + 1]; }
			for (i = 0; i < n; i++) { b[i] = a[k - i]; }
			return b[0];
		}
		work(1000, 999);
	`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	counts := jswani.OpCounts()
	copies := counts["jswani.elemCopy"]
	setsP := counts["jswani._setElemP"] + counts["jswani._setElemStrictP"]
	gets := counts["jswani.getElemLocal"]
	regGets := counts["jswani.regGetElem"]
	t.Logf("elemCopy=%d _setElem*P=%d getElemLocal=%d regGetElem=%d", copies, setsP, gets, regGets)
	// n copies + (n-1) copies + n copies.
	if want := int64(3*n - 1); int64(copies) != want {
		t.Fatalf("elemCopy = %d, want %d", copies, want)
	}
	if setsP != 0 {
		t.Fatalf("_setElemP/_setElemStrictP executed %d times; every copy should fuse", setsP)
	}
	if gets != 0 {
		t.Fatalf("getElemLocal=%d executed; fused copies must not run the source instructions", gets)
	}
	// The only regGetElem execution is `return b[0]` (a constant-index
	// read); the copies' source reads are absorbed by elemCopy.
	if regGets != 1 {
		t.Fatalf("regGetElem=%d executed, want 1 (the return statement only)", regGets)
	}
}
