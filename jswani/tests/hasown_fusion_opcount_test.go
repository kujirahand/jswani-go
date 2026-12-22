//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestHasOwnCallOpCount proves the stackHasOwnCall fusion actually
// evaluates hasOwnProperty calls directly (equivalence tests alone do
// not show the new path is taken), and that a replaced method never
// takes it.
//
// Run with: go test -tags jswani_opcount -run TestHasOwnCallOpCount ./jswani/tests/
func TestHasOwnCallOpCount(t *testing.T) {
	r := jswani.New()
	prg, err := jswani.Compile("hasown-call-opcount.js", `
		function f(o, k) { return o.hasOwnProperty(k); }
		var o = { a: 1 };
		var n = 0;
		for (var i = 0; i < 100; i++) {
			if (f(o, 'a')) { n++; }
			if (f(o, 'b')) { n++; }
		}
		n;
	`, false)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	// Warm up: the first execution of the call site materialises
	// Object.prototype.hasOwnProperty through the generic path.
	if _, err := r.RunProgram(prg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	jswani.ResetOpCounts()
	v, err := r.RunProgram(prg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := v.String(); got != "100" {
		t.Fatalf("result = %q, want %q", got, "100")
	}
	if n := jswani.HasOwnCallCount(); n != 200 {
		t.Fatalf("HasOwnCallCount = %d, want 200", n)
	}
	counts := jswani.OpCounts()
	if n := counts["jswani.stackHasOwnCall"]; n != 200 {
		t.Fatalf("stackHasOwnCall executed %d times, want 200", n)
	}

	// A replaced method must not be evaluated directly, even at a call
	// site whose caches were warmed with the builtin: re-running the
	// warmed program after the replacement must take the generic path
	// throughout (and return the replacement's results).
	if _, err := r.RunString(`
		var savedHasOwn = Object.prototype.hasOwnProperty;
		Object.prototype.hasOwnProperty = function (k) { return k === 'b'; };
	`); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	jswani.ResetOpCounts()
	v, err = r.RunProgram(prg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n := jswani.HasOwnCallCount(); n != 0 {
		t.Fatalf("HasOwnCallCount = %d after replacing hasOwnProperty, want 0", n)
	}
	if got := v.String(); got != "100" {
		t.Fatalf("result after replacing hasOwnProperty = %q, want %q", got, "100")
	}

	// Restoring the builtin re-enables the fused path.
	if _, err := r.RunString(`Object.prototype.hasOwnProperty = savedHasOwn;`); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	jswani.ResetOpCounts()
	if _, err := r.RunProgram(prg); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n := jswani.HasOwnCallCount(); n != 200 {
		t.Fatalf("HasOwnCallCount = %d after restoring hasOwnProperty, want 200", n)
	}
}
