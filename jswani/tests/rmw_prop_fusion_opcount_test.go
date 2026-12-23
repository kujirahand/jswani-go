//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestRegArithSetPropOpCount proves the Issue #215 fusion actually runs
// `o.n op= rhs` statements on its fast path (equivalence tests alone do
// not show the new path is taken): once the caches are warm, a batch of
// two statements executes once per loop iteration and neither the
// original head (regGetPropDup) nor the original tail (arithSetProp)
// runs. A Proxy receiver must take the original sequence.
//
// Run with: go test -tags jswani_opcount -run TestRegArithSetPropOpCount ./jswani/tests/
func TestRegArithSetPropOpCount(t *testing.T) {
	r := jswani.New()
	prg, err := jswani.Compile("rmw-opcount.js", `
		function step(bodies) {
			for (var i = 0; i < bodies.length; i++) {
				var b = bodies[i];
				b.x += b.vx * 2;
				b.y -= b.vy * 2;
			}
		}
		var bodies = [{ x: 0, y: 0, vx: 1, vy: 2 }, { x: 0, y: 0, vx: 3, vy: 4 }];
		for (var k = 0; k < 50; k++) { step(bodies); }
		bodies[0].x + '|' + bodies[1].y;
	`, false)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	// Warm up: the first executions fill the inline caches through the
	// original sequence.
	if _, err := r.RunProgram(prg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	jswani.ResetOpCounts()
	v, err := r.RunProgram(prg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := v.String(); got != "100|-400" {
		t.Fatalf("result = %q, want %q", got, "100|-400")
	}
	counts := jswani.OpCounts()
	if n := counts["jswani.regArithSetPropBatch"]; n != 100 {
		t.Fatalf("regArithSetPropBatch executed %d times, want 100", n)
	}
	for _, name := range []string{"jswani.regArithSetProp", "jswani.regGetPropDup", "jswani.arithSetProp"} {
		if n := counts[name]; n != 0 {
			t.Fatalf("%s executed %d times on the warm fast path, want 0", name, n)
		}
	}

	// A Proxy receiver declines to the original sequence, which runs
	// the traps.
	v, err = r.RunString(`
		var log = [];
		var px = new Proxy({ x: 0, y: 0, vx: 1, vy: 1 }, {
			get: function (t, k) { log.push(String(k)); return t[k]; }
		});
		step([px]);
		log.join(',') + '|' + px.x + '|' + px.y;
	`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// log.join runs before the trailing px.x / px.y reads are logged.
	if got, want := v.String(), "x,vx,y,vy|2|-2"; got != want {
		t.Fatalf("proxy result = %q, want %q", got, want)
	}
}
