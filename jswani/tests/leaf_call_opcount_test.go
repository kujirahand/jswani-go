//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestLeafCallOpCount proves the leafCall fusion (Issue #206) actually
// evaluates eligible leaf calls inline (equivalence tests alone do not
// show the new path is taken), and that a reassigned binding never
// takes it.
//
// Run with: go test -tags jswani_opcount -run TestLeafCallOpCount ./jswani/tests/
func TestLeafCallOpCount(t *testing.T) {
	r := jswani.New()
	jswani.ResetOpCounts()
	v, err := r.RunString(`
(function () {
	function A(i, j) { return 1 / (((i + j) * (i + j + 1)) / 2 + i + 1); }
	var s = 0;
	for (var i = 0; i < 10; i++) {
		for (var j = 0; j < 10; j++) {
			s += A(i, j) * 2;
		}
	}
	return s;
})()`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v.ToFloat() <= 0 {
		t.Fatalf("unexpected result %v", v)
	}
	if n := jswani.LeafCallCount(); n != 100 {
		t.Fatalf("LeafCallCount = %d, want 100", n)
	}

	// Reassigned to a different function: the identity guard declines
	// from then on; restoring the original function re-enables it.
	jswani.ResetOpCounts()
	v, err = r.RunString(`
(function () {
	function A(i, j) { return i * j + 1; }
	var orig = A;
	var s = 0;
	for (var k = 0; k < 15; k++) {
		if (k === 5) { A = function (i, j) { return i * j + 1; }; }
		if (k === 10) { A = orig; }
		s += A(k, 2) * 1;
	}
	return s;
})()`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := v.String(); got != "225" {
		t.Fatalf("result = %s, want 225", got)
	}
	if n := jswani.LeafCallCount(); n != 10 {
		t.Fatalf("LeafCallCount = %d, want 10 (5 before the reassignment, 5 after restoring)", n)
	}

	// Calls outside numeric context and calls with non-number
	// arguments stay generic.
	jswani.ResetOpCounts()
	v, err = r.RunString(`
(function () {
	function A(i, j) { return i + j; }
	var s = 0, out = [];
	for (var k = 0; k < 5; k++) {
		out.push(A(k, 1));
		s += A('1', k) * 1;
	}
	return out.join(',') + '|' + s;
})()`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := v.String(); got != "1,2,3,4,5|60" {
		t.Fatalf("result = %s, want 1,2,3,4,5|60", got)
	}
	if n := jswani.LeafCallCount(); n != 0 {
		t.Fatalf("LeafCallCount = %d, want 0", n)
	}
}
