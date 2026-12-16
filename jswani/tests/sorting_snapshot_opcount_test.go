//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestSortingSnapshotOpCount proves the snapshot fast path in
// Array.prototype.sort (Issue #171) actually executes for standard
// dense arrays, and that receivers which must keep the generic path
// (sparse arrays, array-like objects, arrays with holes) do not take
// it — equivalence tests alone cannot show which path ran (the
// Issue #34/#165 lesson).
//
// Run with: go test -tags jswani_opcount -run TestSortingSnapshotOpCount ./jswani/tests/
func TestSortingSnapshotOpCount(t *testing.T) {
	r := jswani.New()
	jswani.ResetOpCounts()

	// Two sorts on standard dense arrays: one with a comparator, one
	// with the default comparison.
	v, err := r.RunString(`
		var a = [3, 1, 2];
		a.sort(function (x, y) { return x - y; });
		var b = [10, 9, 80];
		b.sort();
		a.join(",") + "/" + b.join(",");
	`)
	if err != nil {
		t.Fatalf("RunString() failed: %v", err)
	}
	if got, want := v.String(), "1,2,3/10,80,9"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if n := jswani.SortSnapshotCount(); n != 2 {
		t.Fatalf("SortSnapshotCount() = %d, want 2 (both dense-array sorts snapshotted)", n)
	}

	// A sparse array, an array with a hole and an array-like object
	// must stay on the generic path.
	v, err = r.RunString(`
		var s = [3, , 1];
		s.sort(function (x, y) { return x - y; });
		var o = { 0: 2, 1: 1, length: 2 };
		Array.prototype.sort.call(o, function (x, y) { return x - y; });
		s[0] + "," + s[1] + "/" + o[0] + "," + o[1];
	`)
	if err != nil {
		t.Fatalf("RunString() failed: %v", err)
	}
	if got, want := v.String(), "1,3/1,2"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if n := jswani.SortSnapshotCount(); n != 2 {
		t.Fatalf("SortSnapshotCount() = %d, want 2 (generic-path sorts must not snapshot)", n)
	}
}
