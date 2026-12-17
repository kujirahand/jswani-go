//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestMathCallOpCount proves the stackMathCall fusion actually
// evaluates Math calls directly (equivalence tests alone do not show
// the new path is taken), and that tampered setups never take it.
//
// Run with: go test -tags jswani_opcount -run TestMathCallOpCount ./jswani/tests/
func TestMathCallOpCount(t *testing.T) {
	r := jswani.New()
	prg, err := jswani.Compile("math-call-opcount.js", `
		var s = 0;
		for (var i = 1; i <= 100; i++) { s += Math.sqrt(i) + Math.floor(i); }
		s;
	`, false)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	// Warm up: the first execution of each call site still has a cold
	// global load cache and a cold property IC, so it takes the
	// generic path and records them.
	if _, err := r.RunProgram(prg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	jswani.ResetOpCounts()
	_, err = r.RunProgram(prg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n := jswani.MathCallCount(); n != 200 {
		t.Fatalf("MathCallCount = %d, want 200 (100 sqrt + 100 floor)", n)
	}
	counts := jswani.OpCounts()
	if n := counts["jswani.stackMathCall"]; n != 200 {
		t.Fatalf("stackMathCall executed %d times, want 200", n)
	}

	// A replaced method must not be evaluated directly, even at a
	// call site whose caches were warmed with the standard method:
	// re-running a warmed sqrt-only program after the replacement
	// must take the generic path throughout (and return the
	// replacement's results).
	sqrtPrg, err := jswani.Compile("math-call-opcount-sqrt.js", `
		var s = 0;
		for (var i = 1; i <= 100; i++) { s += Math.sqrt(i); }
		s;
	`, false)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if _, err := r.RunProgram(sqrtPrg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := r.RunString(`Math.sqrt = function (x) { return 1; };`); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	jswani.ResetOpCounts()
	v, err := r.RunProgram(sqrtPrg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n := jswani.MathCallCount(); n != 0 {
		t.Fatalf("MathCallCount = %d after replacing Math.sqrt, want 0", n)
	}
	if got := v.String(); got != "100" {
		t.Fatalf("result after replacing Math.sqrt = %q, want %q", got, "100")
	}
}
