//go:build jswani_opcount

package tests

import (
	"testing"

	"github.com/kujirahand/jswani-go/jswani"
)

// TestRegexpSplitStreamOpCount proves the streaming match-pair path
// in RegExp.prototype[Symbol.split] (Issue #168) actually executes
// for patterns without capture groups, and that grouped patterns
// still take the collected path — equivalence tests alone cannot
// show which path ran (the Issue #34/#165 lesson).
//
// Run with: go test -tags jswani_opcount -run TestRegexpSplitStreamOpCount ./jswani/tests/
func TestRegexpSplitStreamOpCount(t *testing.T) {
	r := jswani.New()
	jswani.ResetOpCounts()

	v, err := r.RunString(`
		var a = "a1b22c333d".split(/\d+/).join(",");
		var b = "==a==b==".split(/=+/).join("|");
		var c = "abc".split(/x*/).join(",");
		a + "/" + b + "/" + c;
	`)
	if err != nil {
		t.Fatalf("RunString() failed: %v", err)
	}
	if got, want := v.String(), "a,b,c,d/|a|b|/a,b,c"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if n := jswani.SplitStreamCount(); n != 3 {
		t.Fatalf("SplitStreamCount() = %d, want 3 (all three splits streamed)", n)
	}

	// A grouped pattern must fall back to the collected path.
	v, err = r.RunString(`"a1b2c".split(/(\d)/).join(",")`)
	if err != nil {
		t.Fatalf("RunString() failed: %v", err)
	}
	if got, want := v.String(), "a,1,b,2,c"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if n := jswani.SplitStreamCount(); n != 3 {
		t.Fatalf("SplitStreamCount() = %d, want 3 (grouped split must not stream)", n)
	}
}
