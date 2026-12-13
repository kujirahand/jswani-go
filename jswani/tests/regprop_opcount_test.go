//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestRegPropOpCounts proves the property reads with a register receiver
// (Issue #90 round 26) actually execute and take their fast path: after
// the first pass warms each inline cache, the unfused getProp/getPropNum
// that follow them must no longer run.
//
// Run with: go test -tags jswani_opcount -run TestRegPropOpCounts ./jswani/tests/
func TestRegPropOpCounts(t *testing.T) {
	r := jswani.New()
	jswani.ResetOpCounts()
	_, err := r.RunString(`
		function B(x, v) { this.x = x; this.vx = v; }
		B.prototype.e = function () { return this.vx * this.vx; };
		function run(bs, n) {
			var s = 0;
			for (var k = 0; k < n; k++) {
				for (var i = 0; i < bs.length; i++) {
					var b = bs[i];
					b.x += 0.01 * b.vx;  // regGetPropDup, regGetPropNum
					var dx = b.x - b.vx;  // regGetPropNum x2
					s += b.e() + dx;
				}
			}
			return s;
		}
		run([new B(0, 1), new B(1, 2), new B(2, 3)], 1000);
	`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	c := jswani.OpCounts()
	unfused := c["jswani.getProp"] + c["jswani.getPropNum"]
	t.Logf("regGetProp=%d regGetPropDup=%d regGetPropNum=%d getProp=%d getPropNum=%d",
		c["jswani.regGetProp"], c["jswani.regGetPropDup"], c["jswani.regGetPropNum"], c["jswani.getProp"], c["jswani.getPropNum"])
	// Per inner iteration: b.x (dup); b.x and b.vx in dx (num); bs.length,
	// b.vx in the update and this.vx twice in e (plain).
	if c["jswani.regGetPropDup"] < 3000 || c["jswani.regGetPropNum"] < 6000 || c["jswani.regGetProp"] < 12000 {
		t.Fatal("the fused property reads did not run on every iteration")
	}
	// Only the cold first reads (and B.prototype) fall back.
	if unfused > 20 {
		t.Fatalf("unfused getProp/getPropNum ran %d times; the fused reads are not taking their fast path", unfused)
	}
}
