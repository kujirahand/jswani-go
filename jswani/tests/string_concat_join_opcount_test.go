//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestStringConcatJoinPreallocOpCount proves the Issue #173 join
// preallocation pass actually executes for a dense array of plain
// strings, and does not execute when an element is not a plain string
// (the builder then grows through the writes as before).
func TestStringConcatJoinPreallocOpCount(t *testing.T) {
	r := jswani.New()
	jswani.ResetOpCounts()

	// All elements are plain strings (plus null/undefined, which
	// contribute nothing): the preallocation pass must fire once.
	if _, err := r.RunString(`
var a = ['aa', 'bb', null, undefined, 'cc'];
a.join('--');`); err != nil {
		t.Fatal(err)
	}
	if n := jswani.JoinPreallocCount(); n != 1 {
		t.Fatalf("JoinPreallocCount() = %d, want 1 (all-string dense join preallocates)", n)
	}

	// A numeric element disqualifies the pass: no user code may run
	// during preallocation, and a number's string length is only known
	// after conversion, so the join must fall back to growing writes.
	if _, err := r.RunString(`
var b = ['aa', 42, 'cc'];
b.join('--');`); err != nil {
		t.Fatal(err)
	}
	if n := jswani.JoinPreallocCount(); n != 1 {
		t.Fatalf("JoinPreallocCount() = %d, want 1 (mixed-type join must not preallocate)", n)
	}
}
